import {
  OPUS_AUDIO_FLAG_TALKSPURT_END,
  OPUS_AUDIO_FLAG_TALKSPURT_START,
  type AudioTransmissionSnapshot,
  type OpusAudioFrame,
  type Unsubscribe,
} from "@linkptt/sdk";
import type {
  BrowserMicrophoneCaptureEvents,
  CapturedPcmFrameEvent,
  MicrophoneCapture,
  MicrophoneCaptureErrorEvent,
} from "./browser-microphone-capture.js";
import type { PcmOpusEncoder } from "./libopus-encoder.js";

export type AudioPublisherStatus =
  | "idle"
  | "starting"
  | "publishing"
  | "stopping"
  | "stopped"
  | "failed"
  | "disposed";

export interface AudioPublisherSnapshot {
  readonly status: AudioPublisherStatus;
  readonly roomId?: string;
  readonly sequence: number;
  readonly timestamp: number;
  readonly capturedFrames: number;
  readonly encodedFrames: number;
  readonly sentPackets: number;
  readonly suppressedFrames: number;
}

export interface AudioPublisherErrorEvent {
  readonly direction: "capture" | "encode" | "send";
  readonly roomId: string;
  readonly error: unknown;
}

export interface AudioPublisherEvents {
  state: AudioPublisherSnapshot;
  error: AudioPublisherErrorEvent;
}

export interface AudioTransmissionPublisherPort {
  readonly state: AudioTransmissionSnapshot;
  sendFrame(frame: OpusAudioFrame, signal?: AbortSignal): Promise<void>;
  on(
    event: "state",
    listener: (snapshot: AudioTransmissionSnapshot) => void,
  ): Unsubscribe;
}

export interface AudioPublisherOptions {
  /** Audio capture is owned by this publisher and stopped/disposed with it. */
  readonly capture: MicrophoneCapture;
  /** Encoder is owned by this publisher and freed with it. */
  readonly encoder: PcmOpusEncoder;
  readonly transmission: AudioTransmissionPublisherPort;
  readonly initialSequence?: number;
  readonly initialTimestamp?: number;
  readonly onListenerError?: (error: unknown) => void;
}

export interface AudioPublisherStopOptions {
  /** Send the final pending Opus packet with TALKSPURT_END when still authorized. */
  readonly flush?: boolean;
}

export class AudioPublisherError extends Error {
  readonly code = "AUDIO_PUBLISHER_ERROR";

  constructor(message: string) {
    super(message);
    this.name = "AudioPublisherError";
  }
}

export class AudioPublisherNotAuthorizedError extends AudioPublisherError {
  constructor(roomId: string) {
    super(
      `A valid PTT floor lease for room "${roomId}" is required before microphone capture can start.`,
    );
    this.name = "AudioPublisherNotAuthorizedError";
  }
}

export class AudioPublisherDisposedError extends AudioPublisherError {
  constructor() {
    super("The audio publisher has been disposed.");
    this.name = "AudioPublisherDisposedError";
  }
}

interface PendingOpusPacket {
  readonly payload: Uint8Array;
  readonly timestamp: number;
}

/**
 * Connects browser microphone PCM to the SDK's lease-guarded Opus transport.
 * It mirrors the Go transmitter's one-packet look-behind so talkspurt start
 * and end flags remain correct, including when DTX suppresses silent frames.
 */
export class AudioPublisher {
  private readonly capture: MicrophoneCapture;
  private readonly encoder: PcmOpusEncoder;
  private readonly transmission: AudioTransmissionPublisherPort;
  private readonly initialSequence: number;
  private readonly initialTimestamp: number;
  private readonly onListenerError: (error: unknown) => void;
  private readonly listeners = new Map<
    keyof AudioPublisherEvents,
    Set<(payload: never) => void>
  >();
  private readonly unsubscribeTransmission: Unsubscribe;

  private status: AudioPublisherStatus = "idle";
  private roomId?: string;
  private sequence: number;
  private timestamp: number;
  private capturedFrames = 0;
  private encodedFrames = 0;
  private sentPackets = 0;
  private suppressedFrames = 0;
  private pending: PendingOpusPacket | undefined;
  private talkspurtOpen = false;
  private captureFrameUnsubscribe: Unsubscribe | undefined;
  private captureErrorUnsubscribe: Unsubscribe | undefined;
  private captureStartController: AbortController | undefined;
  private stopPromise: Promise<void> | undefined;
  private readonly inFlightSends = new Set<Promise<void>>();
  private disposed = false;

  constructor(options: AudioPublisherOptions) {
    if (!options?.capture)
      throw new TypeError("A microphone capture implementation is required.");
    if (!options.encoder)
      throw new TypeError("A PCM-to-Opus encoder is required.");
    if (!options.transmission)
      throw new TypeError("An AudioTransmissionService is required.");

    this.capture = options.capture;
    this.encoder = options.encoder;
    this.transmission = options.transmission;
    this.initialSequence = options.initialSequence ?? 0;
    this.initialTimestamp = options.initialTimestamp ?? 0;
    this.sequence = this.initialSequence;
    this.timestamp = this.initialTimestamp;
    this.onListenerError = options.onListenerError ?? (() => undefined);

    validateUint32(this.initialSequence, "initialSequence");
    validateUint32(this.initialTimestamp, "initialTimestamp");
    if (
      this.encoder.sampleRate !== 48_000 ||
      this.encoder.channels !== 1 ||
      this.encoder.frameSize !== 960
    ) {
      throw new RangeError(
        "The LinkPTT publisher requires a 48 kHz mono Opus encoder with 960-sample frames.",
      );
    }
    if (
      this.capture.state.sampleRate !== this.encoder.sampleRate ||
      this.capture.state.frameSize !== this.encoder.frameSize
    ) {
      throw new RangeError(
        "Microphone capture and Opus encoder audio parameters must match.",
      );
    }

    this.unsubscribeTransmission = this.transmission.on("state", (snapshot) => {
      if (
        (this.status === "starting" || this.status === "publishing") &&
        (!snapshot.canTransmit || snapshot.roomId !== this.roomId)
      ) {
        void this.stop({ flush: false });
      }
    });
  }

  get state(): AudioPublisherSnapshot {
    return Object.freeze({
      status: this.status,
      ...(this.roomId ? { roomId: this.roomId } : {}),
      sequence: this.sequence,
      timestamp: this.timestamp,
      capturedFrames: this.capturedFrames,
      encodedFrames: this.encodedFrames,
      sentPackets: this.sentPackets,
      suppressedFrames: this.suppressedFrames,
    });
  }

  on<TKey extends keyof AudioPublisherEvents>(
    event: TKey,
    listener: (payload: AudioPublisherEvents[TKey]) => void,
  ): Unsubscribe {
    let listeners = this.listeners.get(event);
    if (!listeners) {
      listeners = new Set();
      this.listeners.set(event, listeners);
    }
    listeners.add(listener as (payload: never) => void);
    return () => listeners?.delete(listener as (payload: never) => void);
  }

  async start(roomId: string, signal?: AbortSignal): Promise<void> {
    this.assertActive();
    const normalizedRoomId = roomId.trim();
    if (!normalizedRoomId || normalizedRoomId !== roomId) {
      throw new TypeError("roomId must be a non-empty trimmed string.");
    }
    if (this.status === "publishing") {
      if (this.roomId === roomId) return;
      throw new AudioPublisherError(
        "The publisher is already active in another room.",
      );
    }
    if (this.status === "starting") {
      throw new AudioPublisherError("The publisher is already starting.");
    }
    if (this.status === "stopping") {
      throw new AudioPublisherError("The publisher is still stopping.");
    }
    if (signal?.aborted)
      throw (
        signal.reason ??
        new DOMException("The operation was aborted.", "AbortError")
      );
    this.assertAuthorized(roomId);

    this.roomId = roomId;
    this.sequence = this.initialSequence;
    this.timestamp = this.initialTimestamp;
    this.capturedFrames = 0;
    this.encodedFrames = 0;
    this.sentPackets = 0;
    this.suppressedFrames = 0;
    this.pending = undefined;
    this.talkspurtOpen = false;
    this.setStatus("starting");

    try {
      await this.encoder.reset();
      if (signal?.aborted) {
        throw (
          signal.reason ??
          new DOMException("The operation was aborted.", "AbortError")
        );
      }
    } catch (error) {
      const wasCancelled = signal?.aborted === true;
      if (!wasCancelled)
        this.emit("error", { direction: "encode", roomId, error });
      this.setStatus(wasCancelled ? "stopped" : "failed");
      throw error;
    }

    this.captureFrameUnsubscribe = this.capture.on("frame", (event) =>
      this.handlePcmFrame(event),
    );
    this.captureErrorUnsubscribe = this.capture.on("error", (event) =>
      this.handleCaptureError(event),
    );
    const controller = new AbortController();
    this.captureStartController = controller;
    const abortCaptureStart = () => controller.abort(signal?.reason);
    signal?.addEventListener("abort", abortCaptureStart, { once: true });

    try {
      await this.capture.start(controller.signal);
      this.assertAuthorized(roomId);
      if (controller.signal.aborted) {
        throw (
          controller.signal.reason ??
          new DOMException("The operation was aborted.", "AbortError")
        );
      }
      this.setStatus("publishing");
    } catch (error) {
      const wasCancelled = controller.signal.aborted;
      controller.abort(error);
      this.unsubscribeCaptureListeners();
      await this.capture.stop().catch(() => undefined);
      this.pending = undefined;
      this.talkspurtOpen = false;
      if (!this.disposed) this.setStatus(wasCancelled ? "stopped" : "failed");
      throw error;
    } finally {
      signal?.removeEventListener("abort", abortCaptureStart);
      if (this.captureStartController === controller)
        this.captureStartController = undefined;
    }
  }

  async stop(options: AudioPublisherStopOptions = {}): Promise<void> {
    if (
      this.disposed ||
      this.status === "disposed" ||
      this.status === "idle" ||
      this.status === "stopped"
    )
      return;
    if (this.stopPromise) return this.stopPromise;

    const shouldFlush = options.flush ?? true;
    this.setStatus("stopping");
    this.captureStartController?.abort(
      new DOMException("Audio publishing stopped.", "AbortError"),
    );
    this.unsubscribeCaptureListeners();

    const stopping = (async () => {
      await this.capture.stop();
      if (shouldFlush && this.isAuthorizedForCurrentRoom()) {
        this.sendPending(true);
      } else {
        this.pending = undefined;
        this.talkspurtOpen = false;
      }
      await Promise.allSettled([...this.inFlightSends]);
      if (!this.disposed) this.setStatus("stopped");
    })().finally(() => {
      if (this.stopPromise === stopping) this.stopPromise = undefined;
    });
    this.stopPromise = stopping;
    return stopping;
  }

  async dispose(): Promise<void> {
    if (this.disposed) return;
    await this.stop({ flush: false });
    this.unsubscribeTransmission();
    this.encoder.dispose();
    await this.capture.dispose();
    this.disposed = true;
    this.setStatus("disposed");
    this.listeners.clear();
  }

  private handlePcmFrame(event: CapturedPcmFrameEvent): void {
    if (this.status !== "publishing" || !this.roomId) return;
    if (!this.isAuthorizedForCurrentRoom()) {
      void this.stop({ flush: false });
      return;
    }
    if (
      !(event.samples instanceof Float32Array) ||
      event.samples.length !== this.encoder.frameSize
    ) {
      this.fail(
        "encode",
        new RangeError(
          `Expected ${this.encoder.frameSize} mono PCM samples per frame.`,
        ),
      );
      return;
    }

    const frameTimestamp = this.timestamp;
    this.timestamp = (this.timestamp + this.encoder.frameSize) >>> 0;
    this.capturedFrames += 1;

    let payload: Uint8Array;
    try {
      payload = this.encoder.encodeFrame(event.samples);
    } catch (error) {
      this.fail("encode", error);
      return;
    }
    if (!(payload instanceof Uint8Array)) {
      this.fail(
        "encode",
        new TypeError("The Opus encoder must return a Uint8Array."),
      );
      return;
    }
    this.encodedFrames += 1;

    // An empty packet means DTX suppressed this 20 ms PCM frame. The media
    // clock still advances, and any open talkspurt is terminated immediately.
    if (payload.byteLength === 0) {
      this.suppressedFrames += 1;
      this.sendPending(true);
      this.publishState();
      return;
    }

    if (this.pending) this.sendPending(false);
    if (this.status !== "publishing") return;
    this.pending = { payload: payload.slice(), timestamp: frameTimestamp };
    this.publishState();
  }

  private handleCaptureError(event: MicrophoneCaptureErrorEvent): void {
    if (this.status !== "starting" && this.status !== "publishing") return;
    this.fail("capture", event.error);
  }

  private sendPending(endTalkspurt: boolean): void {
    const pending = this.pending;
    const roomId = this.roomId;
    if (!pending || !roomId) return;
    if (!this.isAuthorizedForCurrentRoom()) {
      this.pending = undefined;
      this.talkspurtOpen = false;
      return;
    }

    let flags = 0;
    if (!this.talkspurtOpen) flags |= OPUS_AUDIO_FLAG_TALKSPURT_START;
    if (endTalkspurt) flags |= OPUS_AUDIO_FLAG_TALKSPURT_END;

    this.sequence = (this.sequence + 1) >>> 0;
    const frame: OpusAudioFrame = Object.freeze({
      roomId,
      flags,
      sequence: this.sequence,
      timestamp: pending.timestamp,
      payload: pending.payload.slice(),
    });
    this.pending = undefined;
    this.talkspurtOpen = !endTalkspurt;

    let operation: Promise<void>;
    try {
      operation = this.transmission.sendFrame(frame);
    } catch (error) {
      this.fail("send", error);
      return;
    }
    this.inFlightSends.add(operation);
    void operation
      .then(() => {
        this.sentPackets += 1;
        this.publishState();
      })
      .catch((error: unknown) => {
        this.fail("send", error);
      })
      .finally(() => {
        this.inFlightSends.delete(operation);
      });
  }

  private fail(
    direction: AudioPublisherErrorEvent["direction"],
    error: unknown,
  ): void {
    if (
      this.status === "failed" ||
      this.status === "stopped" ||
      this.status === "disposed"
    )
      return;
    const roomId = this.roomId ?? "";
    this.emit("error", { direction, roomId, error });
    void this.stop({ flush: false })
      .catch((stopError: unknown) => this.reportListenerError(stopError))
      .finally(() => {
        if (!this.disposed) this.setStatus("failed");
      });
  }

  private assertAuthorized(roomId: string): void {
    const snapshot = this.transmission.state;
    if (
      snapshot.disposed ||
      !snapshot.canTransmit ||
      snapshot.roomId !== roomId
    ) {
      throw new AudioPublisherNotAuthorizedError(roomId);
    }
  }

  private isAuthorizedForCurrentRoom(): boolean {
    if (!this.roomId) return false;
    const snapshot = this.transmission.state;
    return (
      !snapshot.disposed &&
      snapshot.canTransmit &&
      snapshot.roomId === this.roomId
    );
  }

  private unsubscribeCaptureListeners(): void {
    this.captureFrameUnsubscribe?.();
    this.captureFrameUnsubscribe = undefined;
    this.captureErrorUnsubscribe?.();
    this.captureErrorUnsubscribe = undefined;
  }

  private assertActive(): void {
    if (this.disposed) throw new AudioPublisherDisposedError();
  }

  private setStatus(status: AudioPublisherStatus): void {
    this.status = status;
    this.publishState();
  }

  private publishState(): void {
    this.emit("state", this.state);
  }

  private emit<TKey extends keyof AudioPublisherEvents>(
    event: TKey,
    payload: AudioPublisherEvents[TKey],
  ): void {
    const listeners = this.listeners.get(event);
    if (!listeners) return;
    for (const listener of [...listeners]) {
      try {
        (listener as (value: AudioPublisherEvents[TKey]) => void)(payload);
      } catch (error) {
        this.reportListenerError(error);
      }
    }
  }

  private reportListenerError(error: unknown): void {
    try {
      this.onListenerError(error);
    } catch {
      /* listener reporting is isolated */
    }
  }
}

function validateUint32(value: number, field: string): void {
  if (!Number.isInteger(value) || value < 0 || value > 0xffff_ffff) {
    throw new RangeError(`${field} must be an unsigned 32-bit integer.`);
  }
}
