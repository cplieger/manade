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
# The release passes its tag; a stable tag makes the machines run the stable
# runner images, any other value their dev tags.
ARG BUILD_VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${BUILD_VERSION}" -o /manade ./cmd/manade
RUN mkdir -p /out/data /out/run/manade-hosts
COPY LICENSE NOTICE THIRD_PARTY_NOTICES.md ./
COPY scripts/collect-licenses.sh scripts/
RUN --mount=type=cache,target=/go/pkg/mod \
    sh scripts/collect-licenses.sh --name manade ./cmd/manade

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5

COPY --chmod=755 --from=builder /manade /manade
# An empty named volume takes over the mode of the directory it is mounted at. COPY makes a
# copied directory 0755 whatever its source's mode, so --chmod sets it. /data is as open as
# /tmp, as in the image of every app of ours: what manade keeps there lies in directories of
# its own, for its user alone. manade itself needs the user below, which a machine beside it
# looks for at the socket.
COPY --chmod=1777 --from=builder /out/data /data
# The hosts socket's directory is its uid's alone.
COPY --chown=65532:65532 --chmod=0700 --from=builder /out/run/manade-hosts /run/manade-hosts
COPY --from=builder /out/usr/share/licenses /usr/share/licenses
USER 65532:65532
# HTTPS, metrics and health, machines on other computers, and the plain port that leads to HTTPS.
EXPOSE 29260 29261 29262 29263
HEALTHCHECK --interval=30s --timeout=6s --retries=3 --start-period=2m \
    CMD ["/manade", "health"]
ENTRYPOINT ["/manade"]
