# @linkptt/sdk-web

Browser platform adapters for the framework-independent `@linkptt/sdk`.

## Responsibilities

- Browser WebSocket control messages and binary Opus frames.
- Microphone capture through `getUserMedia` and `AudioWorklet`.
- Mono PCM framing at 48 kHz, 20 ms / 960 samples.
- Raw Opus encoding through `libopus-wasm` (WASM).
- `AudioPublisher`, which gates microphone publishing with the current SDK floor lease and emits LinkPTT V2 audio frames.

The package intentionally does not contain UI components or depend on React/TanStack.

## Install and validate

The monorepo root must include `packages/*` in Bun workspaces.

```bash
bun install
bun --filter @linkptt/sdk-web typecheck
bun --filter @linkptt/sdk-web test
bun --filter @linkptt/sdk-web build
```

`libopus-wasm` is loaded dynamically only when `createLibOpusEncoder()` is called, so control-only clients do not initialize the WASM module.

The encoder is recreated between independent PTT transmissions because the published `OpusEncoderHandle` in `libopus-wasm@0.4.1` does not expose a `reset()` method. The adapter preserves the LinkPTT mono/48 kHz settings when it creates the replacement handle.

## Microphone publishing

Create the SDK control, floor and audio services using the WebSocket adapter, then compose the browser microphone and Opus encoder after the user has granted the floor:

```ts
import { AudioPublisher, BrowserMicrophoneCapture, createLibOpusEncoder } from '@linkptt/sdk-web'

// `audio` is the AudioTransmissionService from @linkptt/sdk.
const encoder = await createLibOpusEncoder({
  sampleRate: 48_000,
  channels: 1,
  frameSize: 960,
  bitrate: 32_000,
  dtx: true,
})

const publisher = new AudioPublisher({
  capture: new BrowserMicrophoneCapture(),
  encoder,
  transmission: audio,
})

// Call from a user gesture, and only after floor.requestFloor(roomId) is granted.
await publisher.start(roomId)

// On PTT release, finalize the last talkspurt packet while the lease is valid.
await publisher.stop()

// On application teardown, release browser and WASM resources.
await publisher.dispose()
```

`AudioPublisher.start()` refuses to open the microphone unless the current `AudioTransmissionService` state has a valid lease for that exact room. If the lease is lost or the WebSocket reconnects, it stops capture and discards pending media immediately. It never retries or queues old audio.

The publisher uses a one-packet look-behind, matching the Go terminal transmitter: it sets `TALKSPURT_START` on the first packet and `TALKSPURT_END` on the last. Sequence numbers advance only for emitted packets; the 48 kHz RTP-style timestamp advances by 960 for every captured PCM frame, including DTX-suppressed silence. Empty Opus output is treated as DTX, not sent as an invalid LinkPTT packet.

`AudioPublisher` owns the supplied capture and encoder instances. Dispose the publisher to stop microphone tracks, close its `AudioContext`, release the Opus WASM encoder and remove subscriptions.

### Browser requirements

- `getUserMedia`, Web Audio, `AudioWorklet`, and WebAssembly must be available.
- Microphone capture requires a secure context (HTTPS or localhost) and user permission.
- The browser `AudioContext` must run at 48 kHz. The context resamples the microphone input to that rate; the worklet then downmixes it to mono.
- The worklet module is created from a Blob URL. A restrictive Content Security Policy must allow Blob-backed worklet scripts (`blob:` in the relevant script/worklet policy).
- Start capture from a user interaction so browsers can resume a suspended `AudioContext`.

## Audio parameters

The defaults mirror `internal/terminal/adapters/audio/opus` in Go:

| Parameter | Value |
|---|---:|
| Sample rate | 48,000 Hz |
| Channels | 1 (mono) |
| Frame duration | 20 ms |
| Samples per frame | 960 |
| Opus application | VoIP |
| Bitrate | 32 kbit/s |
| DTX | enabled |

The `libopus-wasm` encoder produces raw Opus packets. `createAudioFrameCodec()` from this package still delegates the LinkPTT V1/V2 binary envelope to `@linkptt/protocol`; the publisher always supplies a room ID, therefore outbound media uses V2.

## WebSocket and live Go server smoke tests

The browser adapter sends control as WebSocket text frames and Opus media as binary frames on the same connection. Browser JavaScript cannot originate WebSocket protocol Ping frames; protocol Ping/Pong remains handled by the browser and server runtime.

The existing live tests remain opt-in:

```bash
LINKPTT_TEST_API_BASE_URL=https://linkptt.example.com \
LINKPTT_TEST_WS_URL=wss://linkptt.example.com/ws \
  bun --filter @linkptt/sdk-web test:live

LINKPTT_TEST_API_BASE_URL=https://linkptt.example.com \
LINKPTT_TEST_WS_URL=wss://linkptt.example.com/ws \
  bun --filter @linkptt/sdk-web test:live:audio
```

The live audio smoke test creates a temporary room and a recording in the target environment. The microphone publisher unit tests do not access a real device or server. A separate browser manual test is still required to validate browser permission UX and actual microphone hardware.
