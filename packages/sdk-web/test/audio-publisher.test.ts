import { expect, test } from "bun:test";
import type {
  AudioTransmissionSnapshot,
  OpusAudioFrame,
  Unsubscribe,
} from "@linkptt/sdk";
import {
  OPUS_AUDIO_FLAG_TALKSPURT_END,
  OPUS_AUDIO_FLAG_TALKSPURT_START,
} from "@linkptt/sdk";
import {
  AudioPublisher,
  AudioPublisherNotAuthorizedError,
  type AudioPublisherEvents,
} from "../src/index.js";
import type {
  BrowserMicrophoneCaptureEvents,
  MicrophoneCapture,
} from "../src/audio/browser-microphone-capture.js";
import type { PcmOpusEncoder } from "../src/audio/libopus-encoder.js";

class FakeCapture implements MicrophoneCapture {
  private currentState: MicrophoneCapture["state"] = {
    status: "idle",
    sampleRate: 48_000,
    frameSize: 960,
  };
  private readonly listeners = new Map<
    keyof BrowserMicrophoneCaptureEvents,
    Set<(value: never) => void>
  >();
  startCalls = 0;
  stopCalls = 0;
  disposeCalls = 0;

  get state() {
    return this.currentState;
  }

  on<TKey extends keyof BrowserMicrophoneCaptureEvents>(
    event: TKey,
    listener: (payload: BrowserMicrophoneCaptureEvents[TKey]) => void,
  ): Unsubscribe {
    let listeners = this.listeners.get(event);
    if (!listeners) {
      listeners = new Set();
      this.listeners.set(event, listeners);
    }
    listeners.add(listener as (value: never) => void);
    return () => listeners?.delete(listener as (value: never) => void);
  }

  async start(signal?: AbortSignal): Promise<void> {
    if (signal?.aborted) throw signal.reason;
    this.startCalls += 1;
    this.currentState = { ...this.currentState, status: "capturing" };
  }

  async stop(): Promise<void> {
    this.stopCalls += 1;
    this.currentState = { ...this.currentState, status: "stopped" };
  }

  async dispose(): Promise<void> {
    this.disposeCalls += 1;
    await this.stop();
    this.currentState = { ...this.currentState, status: "disposed" };
  }

  frame(samples = new Float32Array(960)): void {
    const listeners = this.listeners.get("frame");
    for (const listener of [...(listeners ?? [])]) {
      (listener as (value: BrowserMicrophoneCaptureEvents["frame"]) => void)({
        samples,
      });
    }
  }

  private _emit<TKey extends keyof BrowserMicrophoneCaptureEvents>(
    event: TKey,
    payload: BrowserMicrophoneCaptureEvents[TKey],
  ): void {
    for (const listener of [...(this.listeners.get(event) ?? [])]) {
      (listener as (value: BrowserMicrophoneCaptureEvents[TKey]) => void)(
        payload,
      );
    }
  }
}

class FakeEncoder implements PcmOpusEncoder {
  readonly sampleRate = 48_000;
  readonly channels = 1;
  readonly frameSize = 960;
  readonly packets: Uint8Array[] = [];
  resetCalls = 0;
  disposeCalls = 0;

  encodeFrame(): Uint8Array {
    return this.packets.shift() ?? new Uint8Array([0x41]);
  }
  reset(): void {
    this.resetCalls += 1;
  }
  dispose(): void {
    this.disposeCalls += 1;
  }
}

class FakeTransmission {
  private snapshot: AudioTransmissionSnapshot = {
    canTransmit: true,
    roomId: "room-1",
    leaseExpiresAt: "2026-12-10T20:00:00.000Z",
    disposed: false,
  };
  private readonly stateListeners = new Set<
    (snapshot: AudioTransmissionSnapshot) => void
  >();
  readonly sent: OpusAudioFrame[] = [];

  get state() {
    return this.snapshot;
  }

  on(
    event: "state",
    listener: (snapshot: AudioTransmissionSnapshot) => void,
  ): Unsubscribe {
    this.stateListeners.add(listener);
    return () => this.stateListeners.delete(listener);
  }

  async sendFrame(frame: OpusAudioFrame): Promise<void> {
    if (!this.snapshot.canTransmit || this.snapshot.roomId !== frame.roomId) {
      throw new Error("not authorized");
    }
    this.sent.push({ ...frame, payload: frame.payload.slice() });
  }

  setAuthorization(canTransmit: boolean, roomId?: string): void {
    this.snapshot = {
      canTransmit,
      ...(canTransmit && roomId ? { roomId } : {}),
      disposed: false,
    };
    for (const listener of [...this.stateListeners]) listener(this.snapshot);
  }
}

async function flushMicrotasks(): Promise<void> {
  await Promise.resolve();
  await Promise.resolve();
}

function createPublisher() {
  const capture = new FakeCapture();
  const encoder = new FakeEncoder();
  const transmission = new FakeTransmission();
  const publisher = new AudioPublisher({ capture, encoder, transmission });
  return { capture, encoder, transmission, publisher };
}

test("requires a valid floor lease before opening the microphone", async () => {
  const capture = new FakeCapture();
  const encoder = new FakeEncoder();
  const transmission = new FakeTransmission();
  transmission.setAuthorization(false);
  const publisher = new AudioPublisher({ capture, encoder, transmission });

  await expect(publisher.start("room-1")).rejects.toBeInstanceOf(
    AudioPublisherNotAuthorizedError,
  );
  expect(capture.startCalls).toBe(0);
  expect(publisher.state.status).toBe("idle");
  await publisher.dispose();
});

test("reports microphone permission failures without leaving the publisher active", async () => {
  const capture = new FakeCapture();
  capture.start = async () => {
    capture.startCalls += 1;
    throw new Error("microphone permission denied");
  };
  const encoder = new FakeEncoder();
  const transmission = new FakeTransmission();
  const publisher = new AudioPublisher({ capture, encoder, transmission });

  await expect(publisher.start("room-1")).rejects.toThrow(
    "microphone permission denied",
  );
  expect(publisher.state.status).toBe("failed");
  expect(capture.stopCalls).toBeGreaterThan(0);
  await publisher.dispose();
});

test("marks a one-frame talkspurt with both start and end flags on stop", async () => {
  const { capture, encoder, transmission, publisher } = createPublisher();
  await publisher.start("room-1");
  expect(capture.startCalls).toBe(1);
  expect(encoder.resetCalls).toBe(1);

  capture.frame();
  expect(transmission.sent).toHaveLength(0);
  await publisher.stop();
  await flushMicrotasks();

  expect(transmission.sent).toHaveLength(1);
  expect(transmission.sent[0]).toMatchObject({
    roomId: "room-1",
    flags: OPUS_AUDIO_FLAG_TALKSPURT_START | OPUS_AUDIO_FLAG_TALKSPURT_END,
    sequence: 1,
    timestamp: 0,
  });
  expect(publisher.state.timestamp).toBe(960);
  expect(publisher.state.sentPackets).toBe(1);
  expect(publisher.state.status).toBe("stopped");
  await publisher.dispose();
});

test("keeps packet sequence and media timestamps consistent across DTX silence", async () => {
  const { capture, encoder, transmission, publisher } = createPublisher();
  encoder.packets.push(
    new Uint8Array([0x11]),
    new Uint8Array([0x22]),
    new Uint8Array(),
  );
  await publisher.start("room-1");

  capture.frame();
  capture.frame();
  capture.frame();
  await flushMicrotasks();

  expect(transmission.sent).toHaveLength(2);
  expect(transmission.sent[0]).toMatchObject({
    flags: OPUS_AUDIO_FLAG_TALKSPURT_START,
    sequence: 1,
    timestamp: 0,
    payload: new Uint8Array([0x11]),
  });
  expect(transmission.sent[1]).toMatchObject({
    flags: OPUS_AUDIO_FLAG_TALKSPURT_END,
    sequence: 2,
    timestamp: 960,
    payload: new Uint8Array([0x22]),
  });
  expect(publisher.state).toMatchObject({
    capturedFrames: 3,
    encodedFrames: 3,
    sentPackets: 2,
    suppressedFrames: 1,
    timestamp: 2_880,
  });

  await publisher.stop();
  await publisher.dispose();
});

test("stops capture and discards pending media immediately when the lease is lost", async () => {
  const { capture, transmission, publisher } = createPublisher();
  await publisher.start("room-1");
  capture.frame();

  transmission.setAuthorization(false);
  await flushMicrotasks();
  await flushMicrotasks();

  expect(capture.stopCalls).toBeGreaterThan(0);
  expect(transmission.sent).toHaveLength(0);
  expect(publisher.state.status).toBe("stopped");
  await publisher.dispose();
});

test("reports encoding failures and closes the capture instead of retrying old PCM", async () => {
  const { capture, encoder, publisher } = createPublisher();
  encoder.packets.push(new Uint8Array([0x01]));
  const errors: AudioPublisherEvents["error"][] = [];
  publisher.on("error", (event) => errors.push(event));
  await publisher.start("room-1");

  // Corrupt the encoder after construction to simulate a codec failure.
  encoder.encodeFrame = () => {
    throw new Error("codec failure");
  };
  capture.frame();
  await flushMicrotasks();
  await flushMicrotasks();

  expect(errors).toHaveLength(1);
  expect(errors[0]?.direction).toBe("encode");
  expect(capture.stopCalls).toBeGreaterThan(0);
  expect(publisher.state.status).toBe("failed");
  await publisher.dispose();
});
