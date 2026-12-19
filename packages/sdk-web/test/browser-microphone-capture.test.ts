import { expect, test } from "bun:test";
import {
  BrowserMicrophoneCapture,
  MicrophoneCaptureUnsupportedError,
  type BrowserMicrophoneCaptureRuntime,
} from "../src/index.js";

type Port = {
  onmessage: ((event: { readonly data: unknown }) => void) | null;
  onmessageerror: ((event: unknown) => void) | null;
};

function createRuntime(overrides: Record<string, unknown> = {}) {
  const calls = {
    constraints: undefined as MediaStreamConstraints | undefined,
    moduleAdded: false,
    revokedUrl: undefined as string | undefined,
    sourceConnected: 0,
    workletConnected: 0,
    gainConnected: 0,
    gainValue: -1,
    trackStopped: 0,
    contextClosed: 0,
    sourceDisconnected: 0,
    workletDisconnected: 0,
    gainDisconnected: 0,
  };
  const port: Port = { onmessage: null, onmessageerror: null };
  const track = {
    stop: () => {
      calls.trackStopped += 1;
    },
  };
  const stream = { getTracks: () => [track] } as unknown as MediaStream;
  const context = {
    sampleRate: 48_000,
    state: "running",
    destination: {},
    audioWorklet: {
      addModule: async () => {
        calls.moduleAdded = true;
      },
    },
    createMediaStreamSource: () => ({
      connect: () => {
        calls.sourceConnected += 1;
      },
      disconnect: () => {
        calls.sourceDisconnected += 1;
      },
    }),
    createGain: () => ({
      gain: { value: -1 },
      connect: () => {
        calls.gainConnected += 1;
      },
      disconnect: () => {
        calls.gainDisconnected += 1;
      },
    }),
    resume: async () => undefined,
    close: async () => {
      calls.contextClosed += 1;
    },
  };
  const runtime: BrowserMicrophoneCaptureRuntime = {
    getUserMedia: async (constraints) => {
      calls.constraints = constraints;
      return stream;
    },
    createAudioContext: () => context as never,
    createAudioWorkletNode: () =>
      ({
        port,
        connect: () => {
          calls.workletConnected += 1;
        },
        disconnect: () => {
          calls.workletDisconnected += 1;
        },
      }) as never,
    createObjectURL: () => "blob:linkptt-worklet",
    revokeObjectURL: (url) => {
      calls.revokedUrl = url;
    },
    ...overrides,
  };
  return { runtime, calls, port };
}

test("captures fixed mono PCM frames and releases all browser resources on stop", async () => {
  const { runtime, calls, port } = createRuntime();
  const capture = new BrowserMicrophoneCapture({ runtime });
  const frames: Float32Array[] = [];
  capture.on("frame", ({ samples }) => frames.push(samples));

  await capture.start();

  expect(capture.state.status).toBe("capturing");
  expect(calls.constraints?.audio).toMatchObject({
    channelCount: { ideal: 1 },
    echoCancellation: true,
  });
  expect(calls.moduleAdded).toBe(true);
  expect(calls.revokedUrl).toBe("blob:linkptt-worklet");
  expect(calls.sourceConnected).toBe(1);
  expect(calls.workletConnected).toBe(1);
  expect(calls.gainConnected).toBe(1);

  const pcm = new Float32Array(960);
  pcm[0] = 0.5;
  port.onmessage?.({ data: pcm.buffer });
  expect(frames).toHaveLength(1);
  expect(frames[0]?.length).toBe(960);
  expect(frames[0]?.[0]).toBe(0.5);

  await capture.stop();
  expect(capture.state.status).toBe("stopped");
  expect(calls.trackStopped).toBe(1);
  expect(calls.contextClosed).toBe(1);
  expect(calls.sourceDisconnected).toBe(1);
  expect(calls.workletDisconnected).toBe(1);
  expect(calls.gainDisconnected).toBe(1);
});

test("rejects a browser AudioContext that cannot provide the required sample rate", async () => {
  const { runtime } = createRuntime({
    createAudioContext: () => ({
      sampleRate: 44_100,
      state: "running",
      destination: {},
      audioWorklet: { addModule: async () => undefined },
      createMediaStreamSource: () => ({
        connect: () => undefined,
        disconnect: () => undefined,
      }),
      createGain: () => ({
        gain: { value: 0 },
        connect: () => undefined,
        disconnect: () => undefined,
      }),
      resume: async () => undefined,
      close: async () => undefined,
    }),
  });
  const capture = new BrowserMicrophoneCapture({ runtime });

  await expect(capture.start()).rejects.toThrow("44100 Hz");
  expect(capture.state.status).toBe("failed");
  await capture.dispose();
});

test("requires AudioWorklet support", async () => {
  const { runtime } = createRuntime({
    createAudioContext: () => ({
      sampleRate: 48_000,
      state: "running",
      destination: {},
      audioWorklet: undefined,
      createMediaStreamSource: () => ({
        connect: () => undefined,
        disconnect: () => undefined,
      }),
      createGain: () => ({
        gain: { value: 0 },
        connect: () => undefined,
        disconnect: () => undefined,
      }),
      resume: async () => undefined,
      close: async () => undefined,
    }),
  });
  const capture = new BrowserMicrophoneCapture({ runtime });

  await expect(capture.start()).rejects.toBeInstanceOf(
    MicrophoneCaptureUnsupportedError,
  );
  await capture.dispose();
});
