# syntax=docker/dockerfile:1

# Hub-only image. Nodes are not containerized: they need the host's tmux,
# Claude Code CLI, and $HOME, so run the `neu` binary on each node machine.

FROM node:22-alpine AS web
WORKDIR /src
COPY package.json package-lock.json ./
RUN npm ci
COPY web ./web
COPY scripts ./scripts
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
# go.mod requires a specific 1.26.x patch; let the toolchain directive fetch it
# if the image ships an older patch release.
ENV GOTOOLCHAIN=auto
COPY go.mod go.sum ./
RUN go mod download
COPY . .
# The Go stage needs internal/web/dist for go:embed; use the fresh build.
COPY --from=web /src/internal/web/dist ./internal/web/dist
ARG VERSION=dev
ARG COMMIT=
RUN CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X github.com/kanson1996/neutrino/internal/protocol.Version=${VERSION} -X github.com/kanson1996/neutrino/internal/protocol.Commit=${COMMIT}" \
    -o /out/neu ./cmd/neu

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -S -g 10001 neutrino \
    && adduser -S -D -H -u 10001 -G neutrino -h /data neutrino \
    && mkdir -p /data \
    && chown neutrino:neutrino /data
COPY --from=build /out/neu /usr/local/bin/neu
COPY docker/entrypoint.sh /usr/local/bin/docker-entrypoint
RUN chmod +x /usr/local/bin/docker-entrypoint

ENV NEUTRINO_LISTEN=0.0.0.0:8787 \
    NEUTRINO_CONFIG_DIR=/data/config \
    NEUTRINO_DATA_DIR=/data

VOLUME ["/data"]
EXPOSE 8787
USER neutrino

ENTRYPOINT ["/usr/local/bin/docker-entrypoint"]
