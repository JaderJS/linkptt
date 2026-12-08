
# Build
FROM oven/bun:1 AS builder

WORKDIR /workspace

# Dependências do workspace Bun.
COPY package.json bun.lock ./
COPY apps/dashboard/package.json apps/dashboard/package.json

RUN bun install --frozen-lockfile

# Código do dashboard.
COPY apps/dashboard ./apps/dashboard

WORKDIR /workspace/apps/dashboard

# Gera o servidor Nitro e os assets do frontend.
RUN bun run build


# Runtime
FROM oven/bun:1 AS runner

WORKDIR /app

ENV NODE_ENV=production

COPY --from=builder /workspace/apps/dashboard/.output ./.output

EXPOSE 3000

CMD ["bun", ".output/server/index.mjs"]
