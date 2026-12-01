# Contributing

## Before changing code

1. Read `ARCHITECTURE.md` and the relevant package boundaries.
2. Keep domain rules independent from transports, devices, codecs and external libraries.
3. Add or update tests whenever behavior, protocol or concurrency changes.
4. Do not add unbounded queues or perform network I/O inside audio callbacks.

## Branches

Use short-lived branches from `main`:

- `feat/<scope>` — new functionality
- `fix/<scope>` — bug fix
- `refactor/<scope>` — internal restructuring without behavior change
- `docs/<scope>` — documentation
- `chore/<scope>` — tooling and repository maintenance

There is no long-lived `develop` branch. Keep `main` releasable.

## Commits

Use Conventional Commits:

```text
<type>(<scope>): <imperative summary>
```

Examples:

- `chore(repo): bootstrap monorepo structure`
- `feat(protocol): add versioned audio frame envelope`
- `feat(server): implement in-memory floor coordinator`
- `test(server): cover concurrent floor requests`
- `docs(architecture): record websocket transport decision`

Recommended scopes: `repo`, `protocol`, `server`, `terminal`, `dashboard`, `docs`, `ci`.

## Pull requests

- Keep each PR focused on one architectural or functional change.
- Explain the behavior and architectural impact.
- Include test evidence and any manual hardware validation.
- Update contracts and documentation when externally observable behavior changes.
- Record material architectural changes as ADRs in `docs/architecture/`.

## Local checks

```bash
make check
make build
```
