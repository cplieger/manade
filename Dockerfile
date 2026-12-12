# check=error=true
FROM golang:1.27-alpine@sha256:116c17d8c68fa18fe4d06e6701246279c4640780f2b45d91282fa33b3bc8e3b1 AS builder
ENV GOTOOLCHAIN=auto

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
COPY cmd/ cmd/
COPY internal/ internal/
# The release passes its tag; a stable tag makes the pool run the stable
# runner images, any other value their dev tags.
ARG BUILD_VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${BUILD_VERSION}" -o /manade ./cmd/manade
RUN mkdir -p /out/data /out/run/manade /out/run/manade-admin
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.md ./
COPY scripts/collect-licenses.sh scripts/
RUN --mount=type=cache,target=/go/pkg/mod \
    sh scripts/collect-licenses.sh --name manade ./cmd/manade

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

COPY --chmod=755 --from=builder /manade /manade
# The control plane's store and its hosts socket's directory, owned by its
# uid: Docker gives an empty named volume mounted here this owner, which the
# hosts sharing the socket's volume never change, since they write nothing.
COPY --chown=65532:65532 --from=builder /out/data /data
COPY --chown=65532:65532 --from=builder /out/run/manade /run/manade
# The admin socket's private directory: ownersock binds only in a directory
# of mode 0700 its uid owns, and only root can create one in /run. COPY makes
# a copied directory 0755 whatever its source's mode, so --chmod sets it.
COPY --chown=65532:65532 --chmod=0700 --from=builder /out/run/manade-admin /run/manade-admin
COPY --from=builder /out/usr/share/licenses /usr/share/licenses
# The pool reaches the Docker socket through the socket's group, which the
# deployment adds; it never needs root.
USER 65532:65532
# Boot pulls the runner images and can wait out a crashed predecessor's
# session claim, so the start period is ManadeBootStalled's 30-minute bound.
# A passing check ends it early, so a booted pool is judged at once
# (https://docs.docker.com/reference/dockerfile/#healthcheck).
HEALTHCHECK --interval=30s --timeout=5s --retries=3 --start-period=30m \
    CMD ["/manade", "health"]
ENTRYPOINT ["/manade"]
