# PTT — Push-to-Talk

Monorepo for a real-time, half-duplex Push-to-Talk system.

## Applications

- `cmd/ptt-server`: Go server entry point.
- `cmd/ptt-terminal`: Go terminal entry point, intended for desktop and Raspberry Pi.
- `apps/dashboard`: administrative dashboard (TanStack Start; scaffold to be added in the dashboard phase).

## Architecture

Read [ARCHITECTURE.md](./ARCHITECTURE.md) before implementing features. It is the main architectural reference for this repository.

Key decisions:

- Opus is encoded/decoded by terminals; the server forwards encoded frames without transcoding.
- WebSocket binary messages carry audio; JSON messages carry control events.
- The server is authoritative for room membership and floor control.
- Domain and application logic must not depend on concrete infrastructure adapters.
- Queues must be bounded; real-time audio must not accumulate unbounded latency.

## Initial setup

Requirements: Git, Go, Node.js and pnpm. The dashboard workspace is intentionally only a placeholder at this stage.

```bash
go test ./...
go vet ./...
make build
```

The Go module currently uses `example.com/ptt` as a placeholder. Replace it with the repository's canonical import path before adding cross-package imports or publishing code:

```bash
go mod edit -module=github.com/<organization-or-user>/ptt
go mod tidy
```

## Repository status

This is the repository foundation, not a working audio application yet. Implementation should follow the phases in section 14 of `ARCHITECTURE.md`.
