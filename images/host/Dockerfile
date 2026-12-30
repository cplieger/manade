# check=error=true
FROM golang:1.27-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS builder
ENV GOTOOLCHAIN=auto

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY docs/ docs/
# The release passes its tag; the host follows the job images' moving tags of
# that tag's major and channel, a CI or local build's those of major 1, dev.
ARG BUILD_VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${BUILD_VERSION}" -o /manade ./cmd/manade
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.md ./
COPY scripts/collect-licenses.sh scripts/
RUN --mount=type=cache,target=/go/pkg/mod \
    sh scripts/collect-licenses.sh --name manade ./cmd/manade

# A new Docker major here is a reviewed change, run end to end on the
# platform floor (cgroup v1) before it merges: Docker 29 warns that its
# cgroup v1 support ends by May 2029
# (https://github.com/moby/moby/issues/51111).
FROM docker:29-dind@sha256:2e5afaf0dca61bfd7da2939d4d446772b9fdcd2f9da0d18a4613d4a454dfb30c
ARG PKG_REFRESH=static
# The host runs on nf_tables alone: the base image's legacy iptables and its
# symlink farm go, so nothing on the host can load a legacy rule. The CLI
# plugins go too: jobs build and compose with their runner image's own CLI
# against this daemon, and nothing on the host calls them.
RUN echo "OS package refresh: ${PKG_REFRESH}" \
    && apk upgrade --no-cache \
    && apk add --no-cache nftables \
    && apk del --no-cache iptables-legacy \
    && rm -rf /usr/local/sbin/.iptables-legacy \
    && rm -f /usr/local/libexec/docker/cli-plugins/docker-buildx \
        /usr/local/libexec/docker/cli-plugins/docker-compose \
        /usr/local/lib/docker/cli-plugins/docker-buildx \
        /usr/local/lib/docker/cli-plugins/docker-compose \
    && ! docker buildx version >/dev/null 2>&1 \
    && ! docker compose version >/dev/null 2>&1
COPY --chmod=755 --from=builder /manade /manade
COPY --from=builder /out/usr/share/licenses /usr/share/licenses
LABEL manade.runner-image=host
# docker-init (tini) is PID 1: it forwards SIGTERM to the supervisor and
# reaps the orphans a Go process does not, such as a containerd shim whose
# parent has gone.
# The marker goes fresh once the host runs a section with its rules loaded
# and its daemon answering, which on a slow machine's first start takes over
# a minute; a host still waiting for its first section reads unhealthy.
HEALTHCHECK --interval=30s --timeout=5s --retries=3 --start-period=3m \
    CMD ["/manade", "host", "health"]
ENTRYPOINT ["docker-init", "--", "/manade", "host"]
