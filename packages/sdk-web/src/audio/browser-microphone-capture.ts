import type { Unsubscribe } from "@linkptt/sdk";
import {
  DEFAULT_AUDIO_FRAME_SIZE,
  DEFAULT_AUDIO_SAMPLE_RATE,
} from "./audio-format.js";

export const DEFAULT_MICROPHONE_SAMPLE_RATE = DEFAULT_AUDIO_SAMPLE_RATE;
export const DEFAULT_MICROPHONE_FRAME_SIZE = DEFAULT_AUDIO_FRAME_SIZE;
export const MICROPHONE_WORKLET_PROCESSOR_NAME = "linkptt-microphone-capture";

export type MicrophoneCaptureStatus =
  | "idle"
  | "starting"
  | "capturing"
  | "stopping"
  | "stopped"
  | "failed"
  | "disposed";

export interface MicrophoneCaptureSnapshot {
  readonly status: MicrophoneCaptureStatus;
  readonly sampleRate: number;
  readonly frameSize: number;
}

export interface CapturedPcmFrameEvent {
  /** One mono PCM frame, normalized to [-1, 1]. */
  readonly samples: Float32Array;
}

export interface MicrophoneCaptureErrorEvent {
  readonly error: unknown;
}

export interface BrowserMicrophoneCaptureEvents {
  state: MicrophoneCaptureSnapshot;
  frame: CapturedPcmFrameEvent;
  error: MicrophoneCaptureErrorEvent;
}

export interface MicrophoneCapture {
  readonly state: MicrophoneCaptureSnapshot;
  start(signal?: AbortSignal): Promise<void>;
  stop(): Promise<void>;
  dispose(): Promise<void>;
  on<TKey extends keyof BrowserMicrophoneCaptureEvents>(
    event: TKey,
    listener: (payload: BrowserMicrophoneCaptureEvents[TKey]) => void,
  ): Unsubscribe;
}

interface AudioNodeLike {
  connect(destination: unknown): unknown;
  disconnect(): void;
}

interface GainNodeLike extends AudioNodeLike {
  readonly gain: { value: number };
}

interface WorkletPortLike {
  onmessage: ((event: { readonly data: unknown }) => void) | null;
  onmessageerror: ((event: unknown) => void) | null;
}

interface AudioWorkletNodeLike extends AudioNodeLike {
  readonly port: WorkletPortLike;
}

interface AudioContextLike {
  readonly sampleRate: number;
  readonly state: string;
  readonly destination: unknown;
  readonly audioWorklet: { addModule(moduleUrl: string): Promise<void> };
  createMediaStreamSource(stream: MediaStream): AudioNodeLike;
  createGain(): GainNodeLike;
  resume(): Promise<void>;
  close(): Promise<void>;
}

/** Injectable browser boundary, primarily useful for deterministic tests. */
export interface BrowserMicrophoneCaptureRuntime {
  getUserMedia(constraints: MediaStreamConstraints): Promise<MediaStream>;
  createAudioContext(options: AudioContextOptions): AudioContextLike;
  createAudioWorkletNode(
    context: AudioContextLike,
    processorName: string,
    options: AudioWorkletNodeOptions,
  ): AudioWorkletNodeLike;
  createObjectURL(blob: Blob): string;
  revokeObjectURL(url: string): void;
}

export interface BrowserMicrophoneCaptureOptions {
  readonly sampleRate?: number;
  readonly frameSize?: number;
  readonly runtime?: BrowserMicrophoneCaptureRuntime;
  readonly onListenerError?: (error: unknown) => void;
}

export class MicrophoneCaptureError extends Error {
  readonly code = "MICROPHONE_CAPTURE_FAILED";

  constructor(message: string, options?: ErrorOptions) {
    super(message, options);
    this.name = "MicrophoneCaptureError";
  }
}

export class MicrophoneCaptureUnsupportedError extends MicrophoneCaptureError {
  constructor(feature: string) {
    super(`${feature} is not available in this browser.`);
    this.name = "MicrophoneCaptureUnsupportedError";
  }
}

export class MicrophoneCaptureDisposedError extends MicrophoneCaptureError {
  constructor() {
    super("The microphone capture has been disposed.");
    this.name = "MicrophoneCaptureDisposedError";
  }
}

const WORKLET_SOURCE = `
class LinkPTTMicrophoneCaptureProcessor extends AudioWorkletProcessor {
  constructor(options) {
    super();
    const frameSize = options.processorOptions.frameSize;
    if (!Number.isInteger(frameSize) || frameSize <= 0) {
      throw new RangeError('Invalid LinkPTT microphone frame size.');
    }
    this.frameSize = frameSize;
    this.frame = new Float32Array(frameSize);
    this.offset = 0;
  }

  process(inputs, outputs) {
    const output = outputs[0];
    if (output) {
      for (let channel = 0; channel < output.length; channel += 1) {
        output[channel].fill(0);
      }
    }

    const input = inputs[0];
    if (!input || input.length === 0 || !input[0]) return true;

    const sampleCount = input[0].length;
    for (let index = 0; index < sampleCount; index += 1) {
      let sample = 0;
      for (let channel = 0; channel < input.length; channel += 1) {
        sample += input[channel][index] || 0;
      }
      sample /= input.length;
      this.frame[this.offset] = Math.max(-1, Math.min(1, sample));
      this.offset += 1;

      if (this.offset === this.frameSize) {
        const completed = this.frame;
        this.frame = new Float32Array(this.frameSize);
        this.offset = 0;
        this.port.postMessage(completed.buffer, [completed.buffer]);
      }
    }

    return true;
  }
}

registerProcessor('${MICROPHONE_WORKLET_PROCESSOR_NAME}', LinkPTTMicrophoneCaptureProcessor);
`;

/**
 * Captures mono microphone PCM in fixed-size frames using AudioWorklet.
 * The AudioContext resamples the device stream to 48 kHz before the worklet.
 */
export class BrowserMicrophoneCapture implements MicrophoneCapture {
  private readonly sampleRate: number;
  private readonly frameSize: number;
  private readonly runtime: BrowserMicrophoneCaptureRuntime;
  private readonly onListenerError: (error: unknown) => void;
  private readonly listeners = new Map<
    keyof BrowserMicrophoneCaptureEvents,
    Set<(payload: never) => void>
  >();

  private status: MicrophoneCaptureStatus = "idle";
  private stream: MediaStream | undefined;
  private context: AudioContextLike | undefined;
  private source: AudioNodeLike | undefined;
  private worklet: AudioWorkletNodeLike | undefined;
  private muteGain: GainNodeLike | undefined;
  private startPromise: Promise<void> | undefined;
  private lifecycleController: AbortController | undefined;
  private disposed = false;

  constructor(options: BrowserMicrophoneCaptureOptions = {}) {
    this.sampleRate = options.sampleRate ?? DEFAULT_MICROPHONE_SAMPLE_RATE;
    this.frameSize = options.frameSize ?? DEFAULT_MICROPHONE_FRAME_SIZE;
    if (!Number.isInteger(this.sampleRate) || this.sampleRate <= 0) {
      throw new RangeError("sampleRate must be a positive integer.");
    }
    if (!Number.isInteger(this.frameSize) || this.frameSize <= 0) {
      throw new RangeError("frameSize must be a positive integer.");
    }
    this.runtime = options.runtime ?? createBrowserRuntime();
    this.onListenerError = options.onListenerError ?? (() => undefined);
  }

  get state(): MicrophoneCaptureSnapshot {
    return Object.freeze({
      status: this.status,
      sampleRate: this.sampleRate,
      frameSize: this.frameSize,
    });
  }

  on<TKey extends keyof BrowserMicrophoneCaptureEvents>(
    event: TKey,
    listener: (payload: BrowserMicrophoneCaptureEvents[TKey]) => void,
  ): Unsubscribe {
    const listeners = this.getListeners(event);
    listeners.add(listener as (payload: never) => void);
    return () => listeners.delete(listener as (payload: never) => void);
  }

  start(signal?: AbortSignal): Promise<void> {
    if (this.disposed)
      return Promise.reject(new MicrophoneCaptureDisposedError());
    if (this.status === "capturing") return Promise.resolve();
    if (this.startPromise) return this.startPromise;
    if (signal?.aborted) return Promise.reject(abortReason(signal));

    this.setStatus("starting");
    const controller = new AbortController();
    this.lifecycleController = controller;
    const abortFromCaller = () => controller.abort(abortReason(signal!));
    signal?.addEventListener("abort", abortFromCaller, { once: true });

    const starting = this.startInternal(controller.signal)
      .then(() => {
        if (this.disposed) throw new MicrophoneCaptureDisposedError();
        if (controller.signal.aborted) throw abortReason(controller.signal);
        this.setStatus("capturing");
      })
      .catch(async (error: unknown) => {
        await this.releaseResources();
        if (!this.disposed) {
          const wasCancelled = controller.signal.aborted;
          this.setStatus(wasCancelled ? "stopped" : "failed");
          if (!wasCancelled) this.emit("error", { error });
        }
        throw error;
      })
      .finally(() => {
        signal?.removeEventListener("abort", abortFromCaller);
        if (this.lifecycleController === controller)
          this.lifecycleController = undefined;
        if (this.startPromise === starting) this.startPromise = undefined;
      });

    this.startPromise = starting;
    return starting;
  }

  async stop(): Promise<void> {
    if (this.disposed) return;
    this.lifecycleController?.abort(
      new DOMException("Microphone capture stopped.", "AbortError"),
    );
    if (
      this.status === "stopped" ||
      this.status === "idle" ||
      this.status === "failed"
    ) {
      await this.releaseResources();
      if (!this.disposed) this.setStatus("stopped");
      return;
    }

    this.setStatus("stopping");
    await this.releaseResources();
    if (!this.disposed) this.setStatus("stopped");
  }

  async dispose(): Promise<void> {
    if (this.disposed) return;
    await this.stop();
    this.disposed = true;
    this.setStatus("disposed");
    this.listeners.clear();
  }

  private async startInternal(signal?: AbortSignal): Promise<void> {
    assertNotAborted(signal);

    const stream = await this.runtime.getUserMedia({
      audio: {
        channelCount: { ideal: 1 },
        echoCancellation: true,
        noiseSuppression: true,
        autoGainControl: true,
      },
      video: false,
    });
    this.stream = stream;
    assertNotAborted(signal);

    const context = this.runtime.createAudioContext({
      sampleRate: this.sampleRate,
      latencyHint: "interactive",
    });
    this.context = context;
    if (context.sampleRate !== this.sampleRate) {
      throw new MicrophoneCaptureError(
        `The browser created an AudioContext at ${context.sampleRate} Hz; ${this.sampleRate} Hz is required.`,
      );
    }
    if (
      !context.audioWorklet ||
      typeof context.audioWorklet.addModule !== "function"
    ) {
      throw new MicrophoneCaptureUnsupportedError("AudioWorklet");
    }

    const moduleUrl = this.runtime.createObjectURL(
      new Blob([WORKLET_SOURCE], { type: "text/javascript" }),
    );
    try {
      await context.audioWorklet.addModule(moduleUrl);
    } finally {
      this.runtime.revokeObjectURL(moduleUrl);
    }
    assertNotAborted(signal);

    const worklet = this.runtime.createAudioWorkletNode(
      context,
      MICROPHONE_WORKLET_PROCESSOR_NAME,
      {
        numberOfInputs: 1,
        numberOfOutputs: 1,
        outputChannelCount: [1],
        channelCount: 1,
        channelCountMode: "explicit",
        processorOptions: { frameSize: this.frameSize },
      },
    );
    this.worklet = worklet;
    worklet.port.onmessage = (event) => this.handleWorkletMessage(event.data);
    worklet.port.onmessageerror = (error) => {
      const wrapped = new MicrophoneCaptureError(
        "The microphone worklet returned an unreadable PCM frame.",
        { cause: error },
      );
      this.emit("error", { error: wrapped });
      void this.stop();
    };

    const source = context.createMediaStreamSource(stream);
    this.source = source;
    const muteGain = context.createGain();
    this.muteGain = muteGain;
    muteGain.gain.value = 0;

    source.connect(worklet);
    worklet.connect(muteGain);
    muteGain.connect(context.destination);

    if (context.state === "suspended") await context.resume();
    assertNotAborted(signal);
  }

  private handleWorkletMessage(data: unknown): void {
    if (this.status !== "capturing" && this.status !== "starting") return;

    let samples: Float32Array | undefined;
    if (data instanceof ArrayBuffer) {
      samples = new Float32Array(data);
    } else if (data instanceof Float32Array) {
      samples = data;
    }

    if (!samples || samples.length !== this.frameSize) {
      const error = new MicrophoneCaptureError(
        `The microphone worklet returned an invalid PCM frame; expected ${this.frameSize} samples.`,
      );
      this.emit("error", { error });
      void this.stop();
      return;
    }

    this.emit("frame", { samples: samples.slice() });
  }

  private async releaseResources(): Promise<void> {
    if (this.worklet) {
      this.worklet.port.onmessage = null;
      this.worklet.port.onmessageerror = null;
      try {
        this.worklet.disconnect();
      } catch {
        /* already disconnected */
      }
      this.worklet = undefined;
    }
    if (this.source) {
      try {
        this.source.disconnect();
      } catch {
        /* already disconnected */
      }
      this.source = undefined;
    }
    if (this.muteGain) {
      try {
        this.muteGain.disconnect();
      } catch {
        /* already disconnected */
      }
      this.muteGain = undefined;
    }
    if (this.stream) {
      for (const track of this.stream.getTracks()) track.stop();
      this.stream = undefined;
    }
    if (this.context) {
      const context = this.context;
      this.context = undefined;
      if (context.state !== "closed") {
        try {
          await context.close();
        } catch {
          /* release is best effort */
        }
      }
    }
  }

  private setStatus(status: MicrophoneCaptureStatus): void {
    this.status = status;
    this.emit("state", this.state);
  }

  private emit<TKey extends keyof BrowserMicrophoneCaptureEvents>(
    event: TKey,
    payload: BrowserMicrophoneCaptureEvents[TKey],
  ): void {
    const listeners = this.listeners.get(event);
    if (!listeners) return;
    for (const listener of [...listeners]) {
      try {
        (listener as (value: BrowserMicrophoneCaptureEvents[TKey]) => void)(
          payload,
        );
      } catch (error) {
        try {
          this.onListenerError(error);
        } catch {
          /* listener reporting is isolated */
        }
      }
    }
  }

  private getListeners<TKey extends keyof BrowserMicrophoneCaptureEvents>(
    event: TKey,
  ): Set<(payload: never) => void> {
    let listeners = this.listeners.get(event);
    if (!listeners) {
      listeners = new Set();
      this.listeners.set(event, listeners);
    }
    return listeners;
  }
}

function createBrowserRuntime(): BrowserMicrophoneCaptureRuntime {
  return {
    getUserMedia(constraints) {
      const mediaDevices = globalThis.navigator?.mediaDevices;
      if (!mediaDevices || typeof mediaDevices.getUserMedia !== "function") {
        throw new MicrophoneCaptureUnsupportedError("getUserMedia");
      }
      return mediaDevices.getUserMedia(constraints);
    },
    createAudioContext(options) {
      if (typeof globalThis.AudioContext !== "function") {
        throw new MicrophoneCaptureUnsupportedError("AudioContext");
      }
      return new globalThis.AudioContext(
        options,
      ) as unknown as AudioContextLike;
    },
    createAudioWorkletNode(context, processorName, options) {
      if (typeof globalThis.AudioWorkletNode !== "function") {
        throw new MicrophoneCaptureUnsupportedError("AudioWorkletNode");
      }
      return new globalThis.AudioWorkletNode(
        context as unknown as AudioContext,
        processorName,
        options,
      ) as unknown as AudioWorkletNodeLike;
    },
    createObjectURL(blob) {
      return URL.createObjectURL(blob);
    },
    revokeObjectURL(url) {
      URL.revokeObjectURL(url);
    },
  };
}

function assertNotAborted(signal?: AbortSignal): void {
  if (signal?.aborted) throw abortReason(signal);
}

function abortReason(signal: AbortSignal): unknown {
  return (
    signal.reason ??
    new DOMException("The operation was aborted.", "AbortError")
  );
}
