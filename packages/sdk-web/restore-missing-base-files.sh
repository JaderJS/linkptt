#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(git -C "$SCRIPT_DIR" rev-parse --show-toplevel)"

FILES=(
  packages/sdk-web/src/audio/audio-frame-codec.ts
  packages/sdk-web/src/contracts/control-message-codec.ts
  packages/sdk-web/src/transport/errors.ts
  packages/sdk-web/src/transport/websocket-control-transport.ts
  packages/sdk-web/src/transport/websocket-types.ts
  packages/sdk-web/test/client.integration.test.ts
  packages/sdk-web/test/fake-websocket.ts
  packages/sdk-web/test/websocket-audio-transport.test.ts
  packages/sdk-web/test/websocket-control-transport.test.ts
  packages/sdk-web/scripts/live-server-smoke.ts
  packages/sdk-web/scripts/live-server-audio-smoke.ts
)

restored=0
for file in "${FILES[@]}"; do
  if [[ -e "$REPO_ROOT/$file" ]]; then
    continue
  fi

  if git -C "$REPO_ROOT" cat-file -e "HEAD:$file" 2>/dev/null; then
    git -C "$REPO_ROOT" restore --source=HEAD --worktree -- "$file"
    printf 'Restored missing file: %s\n' "$file"
    restored=$((restored + 1))
  else
    printf 'Not found in HEAD; skipped: %s\n' "$file" >&2
  fi
done

printf 'Recovery complete. Restored %d missing file(s).\n' "$restored"
