# syntax=docker/dockerfile:1

# ---------------------------------------------------------------- web build
# Built on the runner's own architecture, whatever the image is for. What
# comes out is HTML, CSS and JavaScript, the same bytes on every platform, so
# there is nothing to gain from emulating arm64 to produce it — and something
# to lose: Paraglide's compiler does not survive QEMU, which broke every
# multi-arch release build from the day the message catalog landed.
FROM --platform=$BUILDPLATFORM node:26-alpine AS web

WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci || npm install

COPY web/ ./
RUN npm run build

# ---------------------------------------------------------------- go build
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go

WORKDIR /src

# Module cache layer: only re-downloads when go.mod/go.sum change.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# The compiled SPA replaces the .gitkeep placeholder before the embed runs.
COPY --from=web /src/web/dist ./web/dist

# An empty, correctly owned data directory, so the image can write its database
# even when nobody mounts a volume — which is exactly how demo mode is run.
RUN mkdir -p /data

# BuildKit supplies the requested image architecture even on an amd64 runner.
ARG TARGETARCH
ARG VERSION=docker
# modernc.org/sqlite is pure Go, so a static binary needs no cgo toolchain.
RUN GOOS=linux GOARCH=$TARGETARCH CGO_ENABLED=0 go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o /out/loot ./cmd/loot

# ---------------------------------------------------------------- runtime
FROM gcr.io/distroless/static-debian13:nonroot

WORKDIR /
COPY --from=go /out/loot /loot
COPY --from=go /src/configs/loot.example.yaml /etc/loot/loot.example.yaml

COPY --from=go --chown=nonroot:nonroot /data /data

# Mount a volume here to keep loot.db across restarts. Demo mode needs no
# volume at all: docker run -p 8080:8080 -e LOOT_DEMO=1 ghcr.io/nickhirras/loot
VOLUME ["/data"]
ENV LOOT_DATA_DIR=/data \
    LOOT_LISTEN=:8080

EXPOSE 8080
USER nonroot:nonroot

ENTRYPOINT ["/loot"]
CMD ["serve"]
