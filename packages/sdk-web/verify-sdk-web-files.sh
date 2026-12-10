#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REQUIRED=(
  src/index.ts
  src/audio/audio-frame-codec.ts
  src/audio/audio-format.ts
  src/audio/browser-microphone-capture.ts
  src/audio/libopus-encoder.ts
  src/audio/audio-publisher.ts
  src/contracts/control-message-codec.ts
  src/transport/errors.ts
  src/transport/websocket-control-transport.ts
  src/transport/websocket-types.ts
  test/audio-publisher.test.ts
  test/browser-microphone-capture.test.ts
  test/libopus-encoder.test.ts
  test/client.integration.test.ts
  test/fake-websocket.ts
  test/websocket-audio-transport.test.ts
  test/websocket-control-transport.test.ts
  scripts/live-server-smoke.ts
  scripts/live-server-audio-smoke.ts
)

missing=0
for file in "${REQUIRED[@]}"; do
  if [[ ! -f "$SCRIPT_DIR/$file" ]]; then
    printf 'Missing: %s\n' "$SCRIPT_DIR/$file" >&2
    missing=1
  fi
done

if [[ "$missing" -ne 0 ]]; then
  printf '\nSome SDK Web files are missing. Run restore-missing-base-files.sh from the monorepo root.\n' >&2
  exit 1
fi

printf 'SDK Web file check: PASS (%d files found).\n' "${#REQUIRED[@]}"
