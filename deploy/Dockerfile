# halyard-server: one static binary (web app embedded when apps/web exists)
# on a distroless base. Build from the repository root:
#
#   docker build -f deploy/Dockerfile --build-arg VERSION=1.2.3 -t halyard-server .
#
# Configuration comes from HALYARD_SERVER_* variables or a TOML file given
# with HALYARD_SERVER_CONFIG; state (SQLite) lives in the /data volume.
#
# Multi-platform builds (--platform linux/amd64,linux/arm64) build the web
# app and docs once, on the build machine, and cross-compile the server:
# nothing runs under emulation.

FROM --platform=$BUILDPLATFORM oven/bun:1.5.0-debian AS bun

FROM --platform=$BUILDPLATFORM node:26-trixie-slim AS web
# The Nuxt build runs on Node (it needs Node-only APIs); Bun installs.
# Bun is one binary; Node, copied the other way, misses shared libraries.
COPY --from=bun /usr/local/bin/bun /usr/local/bin/bun
WORKDIR /src
# Manifests first, so source changes reuse the installed packages.
# --ignore-scripts: the root postinstall installs git hooks, which needs git.
COPY package.json bun.lock ./
COPY apps/web/package.json apps/web/
COPY apps/docs/package.json apps/docs/
COPY apps/desktop/frontend/package.json apps/desktop/frontend/
COPY packages/ui/package.json packages/ui/
COPY packages/types/package.json packages/types/
COPY packages/plugin-sdk/package.json packages/plugin-sdk/
RUN bun install --frozen-lockfile --ignore-scripts
COPY . .
ARG VERSION=0.0.0-dev
ENV HALYARD_VERSION=${VERSION}
RUN if [ -d apps/web ]; then \
      bun --filter @halyard/web generate \
      && bun run embed:web \
      && NUXT_APP_BASE_URL=/docs/ bun --filter @halyard/docs generate \
      && find server/internal/web/docs -mindepth 1 ! -name .gitkeep -delete \
      && cp -R apps/docs/.output/public/. server/internal/web/docs/; \
    fi

FROM --platform=$BUILDPLATFORM golang:1.27.5-trixie AS server
WORKDIR /src
# The server module reaches core through its replace directive; the
# repository's go.work also lists modules this image doesn't build.
ENV GOWORK=off
# Optional: a module proxy of your own (default: the Go default).
ARG GOPROXY
COPY core/go.mod core/go.sum core/
COPY server/go.mod server/go.sum server/
RUN go mod download -C server
COPY core/ core/
COPY server/ server/
COPY --from=web /src/server/internal/web/site/ server/internal/web/site/
COPY --from=web /src/server/internal/web/docs/ server/internal/web/docs/
ARG VERSION=0.0.0-dev
# Where releases are announced, for advisory_check (release images set it).
ARG UPDATE_MANIFEST=
ARG TARGETOS=linux
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH CGO_ENABLED=0 go build -C server -trimpath \
      -ldflags "-s -w -X github.com/AnoRebel/halyard/core/pkg/version.Version=${VERSION} -X main.updateManifest=${UPDATE_MANIFEST}" \
      -o /out/halyard-server ./cmd/halyard-server \
    && mkdir /out/data

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=server /out/halyard-server /usr/local/bin/halyard-server
COPY --from=server --chown=nonroot:nonroot /out/data /data
ENV HALYARD_SERVER_DATA_DIR=/data
VOLUME /data
EXPOSE 8080/tcp 3478/udp
ENTRYPOINT ["/usr/local/bin/halyard-server"]
