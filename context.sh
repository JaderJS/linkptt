
#!/usr/bin/env bash

set -Eeuo pipefail

OUTPUT="${1:-context.txt}"
MAX_FILE_SIZE=$((1024 * 1024)) # 1 MB por arquivo

# Diretórios ignorados
EXCLUDED_DIRS=(
  .git
  .hg
  .svn
  node_modules
  vendor
  .cache
  .turbo
  .next
  .output
  .tanstack
  dist
  build
  coverage
  tmp
  temp
  data
  debug
  artifacts
  .idea
  .vscode
  __pycache__
)

# Arquivos ignorados
EXCLUDED_FILES=(
  "$OUTPUT"
  bun.lock
  bun.lockb
  package-lock.json
  pnpm-lock.yaml
  yarn.lock
  go.sum
  uv.lock
  "*.min.js"
  "*.min.css"
  "*.map"
  "*.log"
  "*.tsbuildinfo"
  "*.pb.go"
  "*.generated.go"
)

# Extensões incluídas
INCLUDED_EXTENSIONS=(
  go
  mod
  sum
  work
  ts
  tsx
  js
  jsx
  mjs
  cjs
  mts
  cts
  json
  jsonc
  yaml
  yml
  toml
  sql
  sh
  bash
  css
  scss
  html
  proto
  graphql
  gql
  prisma
  xml
  svg
  cfg
  conf
  example
)

# Arquivos especiais incluídos
INCLUDED_FILES=(
  Dockerfile
  Makefile
  Justfile
  Taskfile
  go.work
  go.mod
  package.json
  tsconfig.json
  biome.json
  biome.jsonc
  .gitignore
  .dockerignore
  .npmrc
  .editorconfig
  .env.example
  .env.sample
  .env.template
  .golangci.yml
  .golangci.yaml
  air.toml
  Procfile
)

# Cria expressão find para diretórios ignorados
PRUNE_ARGS=()
for dir in "${EXCLUDED_DIRS[@]}"; do
  PRUNE_ARGS+=( -name "$dir" -o )
done
unset 'PRUNE_ARGS[${#PRUNE_ARGS[@]}-1]'

# Cria expressão find para extensões
EXT_ARGS=()
for ext in "${INCLUDED_EXTENSIONS[@]}"; do
  EXT_ARGS+=( -o -name "*.${ext}" )
done
unset 'EXT_ARGS[0]'

# Cria expressão find para arquivos especiais
SPECIAL_ARGS=()
for name in "${INCLUDED_FILES[@]}"; do
  SPECIAL_ARGS+=( -o -name "$name" )
done
unset 'SPECIAL_ARGS[0]'

# Cria expressão find para arquivos excluídos
EXCLUDE_ARGS=()
for name in "${EXCLUDED_FILES[@]}"; do
  EXCLUDE_ARGS+=( -o -name "$name" )
done
unset 'EXCLUDE_ARGS[0]'

# Limpa/cria arquivo de saída
: > "$OUTPUT"

COUNT=0
TOTAL_SIZE=0

while IFS= read -r -d '' file; do

  # Ignora links simbólicos e arquivos que não sejam regulares
  [[ -f "$file" && ! -L "$file" ]] || continue

  # Ignora arquivos maiores que o limite
  FILE_SIZE=$(stat -c '%s' "$file" 2>/dev/null || echo 0)
  (( FILE_SIZE <= MAX_FILE_SIZE )) || continue

  # Ignora arquivos binários
  MIME_ENCODING=$(file -b --mime-encoding "$file" 2>/dev/null || true)
  [[ "$MIME_ENCODING" != "binary" ]] || continue

  # Evita incluir conteúdo de arquivos sensíveis
  case "$(basename "$file")" in
    .env|.env.*)
      case "$(basename "$file")" in
        .env.example|.env.sample|.env.template) ;;
        *) continue ;;
      esac
      ;;
  esac

  {
    printf '\n\n===== %s =====\n\n' "$file"
    cat "$file"
  } >> "$OUTPUT"

  ((COUNT+=1))
  ((TOTAL_SIZE+=FILE_SIZE))

done < <(
  find . \
    \( -type d \( "${PRUNE_ARGS[@]}" \) -prune \) -o \
    \( -type f \
      \( "${EXT_ARGS[@]}" -o "${SPECIAL_ARGS[@]}" \) \
      ! \( "${EXCLUDE_ARGS[@]}" \) \
      -print0 \
    \) |
  sort -z
)

echo "Contexto gerado: $OUTPUT"
echo "Arquivos incluídos: $COUNT"
echo "Tamanho original: $(numfmt --to=iec "$TOTAL_SIZE")"
echo "Tamanho final: $(du -h "$OUTPUT" | cut -f1)"
