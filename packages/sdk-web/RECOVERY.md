# LinkPTT SDK Web 0.5.0 — complete corrective package

This archive includes every new/changed file introduced by SDK Web 0.5.0,
including `src/index.ts`, `audio-format.ts`, and `browser-microphone-capture.ts`.
It also carries the recovery helper for unchanged base files if any are absent.

After extracting the ZIP into `packages/`, run the file check from the monorepo
root:

```bash
bash packages/sdk-web/verify-sdk-web-files.sh
```

If it reports missing baseline files, restore those files from the current Git
checkout:

```bash
bash packages/sdk-web/restore-missing-base-files.sh
bash packages/sdk-web/verify-sdk-web-files.sh
```

Then validate:

```bash
bun install
bun --filter @linkptt/sdk-web typecheck
bun --filter @linkptt/sdk-web test
bun --filter @linkptt/sdk-web build
```

## Corrective details

- `libopus-wasm@0.4.1` declares `ChannelCount` as `1 | 2`; the LinkPTT adapter
  validates the requested channel count and then passes the literal `1` to
  `createEncoder()`.
- The same narrowing is applied to the 48 kHz sample rate. The values retained
  for encoder recreation use those literal types.
- The published `OpusEncoderHandle` contract has no `reset()` method. The
  adapter creates a fresh Opus handle on each reset and frees the previous one.
- `AudioPublisher.start()` awaits the handle recreation before opening the
  microphone.
