# @linkptt/sdk

Framework-independent TypeScript client core for LinkPTT.

## Current capabilities

- Typed control-message client with `request_id` correlation.
- Exponential reconnect supervisor with jitter and injectable scheduling.
- Desired room membership with restoration and new `participant_id` after reconnect.
- Floor control for the Go WebSocket contract: request, renew, release, denial, expiry and remote floor events.
- Automatic floor renewal using the server-provided `expires_at` timestamp.
- Fail-closed behavior: when the connection is lost, the current lease is discarded and never restored.

## Floor control

`FloorControlService` coordinates the floor lease for the currently joined room. The current Go server permits one active PTT lease per WebSocket connection, so the SDK enforces the same rule across all rooms.

```ts
const floor = new FloorControlService({
  supervisor,
  sessions,
  renewalLeadTimeMs: 10_000,
})

const state = await floor.requestFloor('room-id')
if (state.status === 'granted') {
  // Begin sending audio only after this state is granted.
}

await floor.releaseFloor('room-id')

// On application shutdown, best-effort releases an active lease.
await floor.dispose()
```

The default renewal lead time is 10 seconds. With the server's current 30-second lease, the SDK attempts renewal approximately 20 seconds after grant. It recalculates the next renewal from each `expires_at` value returned by the server. `renewalLeadTimeMs`, `now`, and `scheduler` are injectable for platform portability and deterministic tests.

Use `floor.canTransmit` as the transmission gate. It remains true during `renewing` while the existing lease is still valid; renewing does not interrupt an authorized talkspurt. It becomes false immediately when release starts, the lease expires, renewal fails, or the connection is lost. Never transmit merely because a request is in progress or because the last state was `granted`. `AudioTransmissionService` combines this authorization with the currently active client media transport; audio capture and Opus encoding remain platform-adapter responsibilities.

An `AbortSignal` passed to `requestFloor` is treated as a release intent if the request has already been sent. It deliberately does not cancel the WebSocket request: the server might already have granted a lease, and abandoning the response could orphan that lease. If the signal aborts before `requestFloor` is called, the request is rejected immediately.

When release is requested while a grant or renewal is in flight, the service latches that intent and releases the lease as soon as the server returns it. If release cannot be confirmed, the local client fails closed and stops renewing; the server-side lease TTL remains the final cleanup mechanism.

Unsolicited `ptt.granted`, `ptt.renewed`, `ptt.released`, and `ptt.expired` messages (without `request_id`) are exposed as `floor.remote.*` events. The Go server currently does not send the full existing-participant roster in `room.joined`; that limitation remains outside this SDK service.

## Public events

- `state`
- `floor.granted`
- `floor.denied`
- `floor.renewed`
- `floor.released`
- `floor.expired`
- `floor.lost`
- `floor.remote.granted`
- `floor.remote.renewed`
- `floor.remote.released`
- `floor.remote.expired`
- `floor.error`

## Development

```bash
bun --filter @linkptt/sdk typecheck
bun --filter @linkptt/sdk test
bun --filter @linkptt/sdk build
```

The package remains independent of React, TanStack, browser globals and any concrete WebSocket implementation. Platform adapters implement the `ControlTransport` port.

## Audio transmission

The core exposes the `AudioTransport` port and `AudioTransmissionService`. The
service follows `ConnectionSupervisor` to discover the current client transport,
then checks the active `FloorControlService` lease and `SessionManager` room
membership before allowing a frame to be sent. This matters because reconnects
create a new client and WebSocket transport. Outbound frames must include `roomId` (protocol V2). It does not queue or
retry audio: the platform adapter either writes the frame immediately or
rejects it, so stale audio cannot be flushed after a PTT release, network congestion or reconnect.

```ts
const audio = new AudioTransmissionService({
  supervisor,
  floorControl,
  sessions,
})

await audio.sendFrame({
  roomId: 'room-id',
  flags: 0,
  sequence: 1,
  timestamp: 0,
  payload: opusPacket,
})
```

Received V1 frames may have an empty `roomId`, because the legacy V1 wire
format does not identify a room. New transmissions use V2 and always include
the room ID.

The current `LinkPTTClient` exposes its active transport's audio capability via
`client.audioTransport`. This is optional: control-only adapters do not expose
it. `AudioTransmissionService` follows the supervisor and changes its inbound
subscription whenever a reconnect replaces the client.
