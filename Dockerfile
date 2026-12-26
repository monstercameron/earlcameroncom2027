# syntax=docker/dockerfile:1.7
#
# earlcameron.com: the Werks app and its Wasm client in one static binary,
# served by GoWebFrameWire over HTTP/1.1, HTTP/2 and HTTP/3.
#
#   docker build -t earlcameron .
#   docker run --rm -p 8080:8080 -p 8443:8443/tcp -p 8443:8443/udp \
#     -e TLS_SELF_SIGNED=1 earlcameron                  # local test, throwaway cert
#   docker run ... -v /etc/certs:/certs:ro \
#     -e TLS_CERT_FILE=/certs/fullchain.pem -e TLS_KEY_FILE=/certs/privkey.pem \
#     -e ALT_SVC_PORT=443 earlcameron                     # real cert, public port 443
#   docker run -d -p 80:8080 -p 443:8443/tcp -p 443:8443/udp -v acme:/acme \
#     -e ACME_DOMAINS=earlcameron.com,www.earlcameron.com earlcameron   # Let's Encrypt
#   docker run --rm -p 8080:8080 earlcameron              # behind a TLS proxy: h1 + h2c
#
# HTTP/3 runs over UDP: publish the TLS port for both tcp and udp, and set
# ALT_SVC_PORT to the port browsers reach from outside.

ARG GO_VERSION=1.28rc1
ARG FW_VERSION=v1.27.1
# Binaryen's wasm-opt (fw build runs it when found) is off by default: on this
# app -Oz cut the raw Wasm 8.49 -> 8.06 MB but grew the brotli download
# 1,540 -> 1,694 KB, and it emits a symbol map that /_fw/assets then serves
# publicly. Opt in with --build-arg BINARYEN_VERSION=version_134.a.
ARG BINARYEN_VERSION=

# The build stage runs on the builder's own platform and cross-compiles only
# the server, so a multi-arch build (buildx --platform linux/amd64,linux/arm64)
# needs no emulation: the Wasm client and the prerendered pages are the same
# for every platform.
FROM --platform=$BUILDPLATFORM docker.io/library/golang:${GO_VERSION}-bookworm AS build
ARG FW_VERSION
ARG BINARYEN_VERSION
ARG TARGETOS=linux
ARG TARGETARCH
# nodynamic keeps the WebP encoder on its built-in Wasm build: without it,
# purego links the binary dynamically to look for libwebp, and the
# distroless image has no loader.
ENV GOTOOLCHAIN=local CGO_ENABLED=0 GOFLAGS=-mod=mod
WORKDIR /src

RUN if [ -n "$BINARYEN_VERSION" ]; then \
      case "$(dpkg --print-architecture)" in \
        amd64) arch=x86_64 ;; arm64) arch=aarch64 ;; *) arch= ;; esac; \
      if [ -n "$arch" ]; then \
        f="binaryen-${BINARYEN_VERSION}-${arch}-linux.tar.gz"; \
        cd /tmp && curl -fsSLO "https://github.com/WebAssembly/binaryen/releases/download/${BINARYEN_VERSION}/$f" \
          && curl -fsSL "https://github.com/WebAssembly/binaryen/releases/download/${BINARYEN_VERSION}/$f.sha256" | sha256sum -c - \
          && tar -xzf "$f" -C /opt && ln -s /opt/binaryen-*/bin/wasm-opt /usr/local/bin/wasm-opt && wasm-opt --version && rm "$f"; \
      fi; \
    fi

RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go install github.com/monstercameron/GoWebFrameWerks/cmd/fw@${FW_VERSION}

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/root/go/pkg/mod go mod download

COPY . .
# The release client (hashed, SRI-pinned, precompressed br + gz) goes into
# dist. prebuild then renders every page into prerendered/ and writes brotli
# (q11) and gzip (-9) siblings for pages, public files and dist, so the server
# never renders or compresses per request; the build fails if it produced
# nothing. The server embeds all three trees. The production tag drops the
# Werks and Widgets development checks from the server as fw does for the
# client.
RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    fw build --profile release && fw --config fw.private.json build --profile release && fw --config fw.watch.json build --profile release \
 && go run -tags=production ./cmd/prebuild \
 && test -s prerendered/pages.json && test -s prerendered/index.html.br \
 && ls -l dist \
 && GOOS=$TARGETOS GOARCH=$TARGETARCH go build -tags=production,nodynamic -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && mkdir -p /out/acme /out/data

FROM gcr.io/distroless/static-debian12:nonroot
ARG VERSION=dev
ARG REVISION=unknown
LABEL org.opencontainers.image.title="earlcameron.com" \
      org.opencontainers.image.description="Earl Cameron's site: a GoWebFrameWerks app served by GoWebFrameWire over HTTP/1.1, HTTP/2 and HTTP/3" \
      org.opencontainers.image.url="https://earlcameron.com" \
      org.opencontainers.image.version=$VERSION \
      org.opencontainers.image.revision=$REVISION
COPY --from=build /out/server /server
# ACME_DOMAINS keeps the Let's Encrypt account and certificates here. A named
# volume mounted on it starts with this owner, so the nonroot user can write.
COPY --from=build --chown=65532:65532 /out/acme /acme
# The blog: SQLite database and uploaded pictures. Back it up by copying
# the volume (blog.db, blog.db-wal and images/).
COPY --from=build --chown=65532:65532 /out/data /data
ENV DATA_DIR=/data
VOLUME ["/acme", "/data"]
ENV ADDR=:8080 TLS_ADDR=:8443
EXPOSE 8080/tcp 8443/tcp 8443/udp
USER nonroot:nonroot
HEALTHCHECK --interval=15s --timeout=4s --start-period=5s --retries=3 CMD ["/server", "healthcheck"]
STOPSIGNAL SIGTERM
ENTRYPOINT ["/server"]
