# syntax=docker/dockerfile:1.7

# Build
FROM --platform=$BUILDPLATFORM golang:1.27.4-bookworm AS builder

WORKDIR /src

ARG TARGETOS
ARG TARGETARCH

ENV GOTOOLCHAIN=local

# Dependências primeiro para aproveitar o cache.
COPY go.mod go.sum ./

RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .

# O servidor usa gopus, que não exige CGO.
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 \
    GOOS=${TARGETOS:-linux} \
    GOARCH=${TARGETARCH:-amd64} \
    go build \
      -trimpath \
      -buildvcs=false \
      -ldflags="-s -w" \
      -o /out/linkptt-server \
      ./cmd/server

# Prepara o diretório persistente com o UID do usuário nonroot.
RUN mkdir -p /out/recordings \
    && touch /out/recordings/.keep \
    && chown -R 65532:65532 /out/recordings

# Runtime
FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app

COPY --from=builder \
     --chown=65532:65532 \
     /out/linkptt-server \
     /app/linkptt-server

COPY --from=builder \
     --chown=65532:65532 \
     /out/recordings \
     /var/lib/linkptt/recordings

ENV LINKPTT_SERVER_ADDR=0.0.0.0:8080
ENV LINKPTT_RECORDINGS_DIR=/var/lib/linkptt/recordings

EXPOSE 8080

USER 65532:65532

ENTRYPOINT ["/app/linkptt-server"]