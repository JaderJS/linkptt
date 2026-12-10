# syntax=docker/dockerfile:1.7

# Build
FROM oven/bun:1 AS builder

WORKDIR /workspace

# Manifestos do monorepo para resolver os workspaces.
COPY package.json bun.lock ./
COPY apps/dashboard/package.json apps/dashboard/package.json
COPY apps/terminal/package.json apps/terminal/package.json
COPY packages/protocol/package.json packages/protocol/package.json
COPY packages/sdk/package.json packages/sdk/package.json
COPY packages/sdk-web/package.json packages/sdk-web/package.json

RUN bun install --frozen-lockfile

# Código dos pacotes compartilhados e do terminal.
COPY packages/protocol ./packages/protocol
COPY packages/sdk ./packages/sdk
COPY packages/sdk-web ./packages/sdk-web
COPY apps/terminal ./apps/terminal

# Configuração incorporada ao bundle do navegador.
ARG VITE_LINKPTT_WS_URL=wss://linkptt.fieldlink.net.br/ws
ENV VITE_LINKPTT_WS_URL=${VITE_LINKPTT_WS_URL}

# Compila os pacotes na ordem de dependência.
RUN bun --filter @linkptt/protocol build \
    && bun --filter @linkptt/sdk build \
    && bun --filter @linkptt/sdk-web build \
    && bun --filter @linkptt/terminal build


# Runtime
FROM oven/bun:1 AS runner

WORKDIR /app

ENV NODE_ENV=production
ENV HOST=0.0.0.0
ENV PORT=3001

COPY --from=builder /workspace/apps/terminal/.output ./.output

EXPOSE 3001

CMD ["bun", ".output/server/index.mjs"]