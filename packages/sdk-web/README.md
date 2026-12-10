# @linkptt/sdk-web

Browser WebSocket adapter for the framework-independent `@linkptt/sdk`.

## Responsibilities

- Creates one browser WebSocket connection for each transport instance.
- Sends LinkPTT control messages as WebSocket **text** frames.
- Decodes inbound text frames through an injected codec backed by `@linkptt/protocol`.
- Supports typed Opus binary send/receive with an injected `AudioFrameCodec`; the raw `onBinary()` diagnostic hook remains available.
- Reports close code/reason to the SDK so `ConnectionSupervisor` can reconnect with a fresh client and transport.
- Supports connection cancellation, payload size limits and deterministic socket injection in tests.

This package intentionally does not implement application heartbeat, Opus encoding/decoding, microphone capture or audio playback. Browser JavaScript cannot originate WebSocket protocol Ping frames; application-level heartbeat requires a matching Go server protocol change before it can be enabled.

## Workspace setup

The monorepo root must include `packages/*` in Bun workspaces. Place this folder at `packages/sdk-web` next to `packages/sdk` and `packages/protocol`.

```bash
bun install
bun --filter @linkptt/sdk-web typecheck
bun --filter @linkptt/sdk-web test
bun --filter @linkptt/sdk-web build
```

## Connect to the Go server

```ts
import { LinkPTTClient, ConnectionSupervisor } from '@linkptt/sdk'
import { WebSocketControlTransport, createControlMessageCodec } from '@linkptt/sdk-web'
import {
  encodeControlMessage,
  decodeControlMessage,
  CURRENT_PROTOCOL_VERSION,
} from '@linkptt/protocol'

const codec = createControlMessageCodec({
  protocolVersion: CURRENT_PROTOCOL_VERSION,
  encodeControlMessage,
  decodeControlMessage,
})

const supervisor = new ConnectionSupervisor({
  createClient: () => new LinkPTTClient({
    transport: new WebSocketControlTransport({
      endpoint: 'wss://linkptt.example.com/ws',
      codec,
    }),
  }),
})

const running = supervisor.start()
```

The browser adapter always writes control envelopes as text frames. The Go server interprets binary frames as audio. The protocol package remains the single source of truth for encoding and validation.

## Live Go server smoke test

Version `0.2.0` adds an opt-in smoke test that exercises the real HTTP and WebSocket endpoints. It creates a disposable room, connects the SDK, joins, requests the floor, releases it, leaves and closes the room.

The test requires a running Go server with a working PostgreSQL database and applied migrations. It does not run as part of the ordinary unit-test command.

```bash
LINKPTT_TEST_API_BASE_URL=http://127.0.0.1:8080 \
LINKPTT_TEST_WS_URL=ws://127.0.0.1:8080/ws \
  bun --filter @linkptt/sdk-web test:live
```

For a deployed instance, use the HTTPS base URL and its matching WSS endpoint. Run this only against an environment where the test client is allowed to create and close rooms. The test does not send any audio frames.

## Binary frames

The Go server multiplexes control text frames and Opus binary frames on the same WebSocket. `WebSocketControlTransport` keeps text request/response correlation separate from binary media. When configured with `AudioFrameCodec`, it exposes decoded Opus frames through the `AudioTransport` port. `onBinary()` remains available for raw diagnostics.

## Lifecycle notes

- Create a fresh `WebSocketControlTransport` for each `LinkPTTClient` attempt.
- `connect(signal)` can be aborted while the socket is opening.
- `sendControl()` checks that the socket is open and sends text only.
- A malformed control frame closes the WebSocket with status 1002.
- The browser WebSocket API handles protocol Ping/Pong internally. This adapter does not pretend to send Ping frames from JavaScript.

## Binary Opus audio

`WebSocketControlTransport` also implements the SDK's `AudioTransport` port
when an `AudioFrameCodec` is provided. Control messages remain text frames;
Opus audio frames are binary messages on the same WebSocket connection.

Build the codec from the shared `@linkptt/protocol` package rather than
reimplementing the binary V1/V2 wire format:

```ts
import {
  decodeAudioFrame,
  encodeAudioFrame,
} from '@linkptt/protocol'
import {
  createAudioFrameCodec,
  createControlMessageCodec,
  WebSocketControlTransport,
} from '@linkptt/sdk-web'

const audioCodec = createAudioFrameCodec({
  encodeAudioFrame,
  decodeAudioFrame,
})

const transport = new WebSocketControlTransport({
  endpoint: 'wss://host.example/ws',
  codec: controlCodec,
  audioCodec,
})
```

The adapter enforces a maximum binary frame size and a `bufferedAmount`
watermark (2 KiB by default). When sending another frame would exceed that
watermark, it rejects the frame with `WebSocketAudioBackpressureError`; it
never queues stale audio. Incoming binary frames are decoded and exposed via
`onAudio()`. The lower-level `onBinary()` hook remains available for diagnostics.

`AudioTransmissionService` in `@linkptt/sdk` should be used to gate outbound
frames against the current floor lease and joined room. Audio capture, Opus
encoding/decoding and playback are deliberately not part of this increment.

## Live audio interoperability test

The package includes an opt-in end-to-end test against a running Go server:

```bash
LINKPTT_TEST_API_BASE_URL=http://127.0.0.1:8080 \
LINKPTT_TEST_WS_URL=ws://127.0.0.1:8080/ws \
bun --filter @linkptt/sdk-web test:live:audio
```

For a public TLS endpoint, use the matching HTTPS/WSS pair:

```bash
LINKPTT_TEST_API_BASE_URL=https://linkptt.example.com \
LINKPTT_TEST_WS_URL=wss://linkptt.example.com/ws \
bun --filter @linkptt/sdk-web test:live:audio
```

The test creates a temporary room, connects two independent SDK clients, joins both clients, requests the floor on the sender, sends one valid 20 ms / 48 kHz / mono Opus V2 frame, verifies that the receiver gets the same room ID, metadata and Opus payload, then releases the floor and leaves the room from both clients. It also checks that the server finalized the sender recording, reports decoded audio samples, and serves an Ogg file beginning with the `OggS` container signature.

This test creates and closes a room and a transmission recording. Run it only against an environment where the test account is allowed to create rooms and transmit audio. It does not capture a microphone or test browser audio devices.
