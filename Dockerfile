# syntax=docker/dockerfile:1

# Static binary, no cgo: SQLite and TagLib run as Wasm. The build runs on
# the host's platform and cross-compiles, so arm64 needs no emulation here.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/kontor ./cmd/kontor

FROM alpine:3.24 AS run
# The base image lags behind the security fixes of its packages.
RUN apk upgrade --no-cache && apk add --no-cache su-exec ca-certificates tzdata ffmpeg keyfinder-cli chromaprint rsync
COPY --from=build /out/kontor /usr/local/bin/kontor-bin
# GPL-3.0 wants its text to go along with the program.
COPY LICENSE /usr/share/licenses/kontor/LICENSE
# Starts as root to hand /config to PUID:PGID, then drops to them. Named
# "kontor", so "docker exec kontor kontor preview …" drops root as well.
COPY entrypoint.sh /usr/local/bin/kontor
ENV KONTOR_CONFIG=/config PUID=1000 PGID=1000
VOLUME ["/config"]
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s CMD ["kontor", "healthcheck"]
ENTRYPOINT ["kontor"]
CMD ["serve"]
