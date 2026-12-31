#!/usr/bin/env bash
# The app image's own test: the binary in the shipped base refuses to start without its
# data folder, starts with one, passes the image's healthcheck, answers its API over
# HTTPS from outside, stops cleanly, and carries its licence tree. GitHub and a machine
# come with the tests of internal/hostit.
# Usage: tests/image-test.sh [IMAGE] (default: manade:smoke)
set -euo pipefail
cd "$(dirname "$0")/.."

IMAGE="${1:-manade:smoke}"
C_EMPTY="smoke-manade-empty-$$"
C_RUN="smoke-manade-run-$$"
C_HEALTH="smoke-manade-health-$$"
DATA="smoke-manade-data-$$"
TREE=""

fail() {
  printf 'FAIL: %s\n' "$*" >&2
  for c in "$C_EMPTY" "$C_RUN" "$C_HEALTH"; do
    if docker inspect "$c" >/dev/null 2>&1; then
      printf -- '--- %s logs (tail) ---\n' "$c" >&2
      docker logs "$c" 2>&1 | tail -40 >&2 || true
    fi
  done
  exit 1
}

# shellcheck disable=SC2317,SC2329 # invoked through the EXIT trap
cleanup() {
  docker rm -f "$C_EMPTY" "$C_RUN" "$C_HEALTH" >/dev/null 2>&1 || true
  docker volume rm "$DATA" >/dev/null 2>&1 || true
  if [ -n "$TREE" ]; then rm -rf "$TREE"; fi
}
trap cleanup EXIT

# run_to_exit NAME: starts the created container NAME attached, bounded, and
# sets rc to its exit status and out to what it wrote. The attached stream is
# read rather than docker logs, which can lag the exit.
run_to_exit() {
  rc=0
  out=$(timeout 60 docker start -a "$1" 2>&1) || rc=$?
  [ "$rc" -ne 124 ] || fail "$1 did not exit within 60 seconds"
}

command -v docker >/dev/null 2>&1 || fail "docker is required"
# The release job's image-test passes a registry digest it never pulls, and
# docker image inspect does not pull, so a missing image is pulled here.
if ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
  pulled=$(timeout 300 docker pull "$IMAGE" 2>&1) \
    || fail "image $IMAGE is neither local nor pullable (docker build -t manade:smoke . first): $pulled"
fi

user=$(docker image inspect -f '{{.Config.User}}' "$IMAGE")
[ "$user" = 65532:65532 ] || fail "the image runs as '$user', want 65532:65532"

docker create --name "$C_EMPTY" --network none "$IMAGE" >/dev/null
run_to_exit "$C_EMPTY"
[ "$rc" -eq 1 ] || fail "with no data folder manade exited $rc, want 1"
case "$out" in
  *'the data folder is not mounted'*) ;;
  *) fail "with no data folder manade did not say what is missing: $out" ;;
esac
printf 'manade image: no data folder is refused with exit 1\n'

# The image's own HEALTHCHECK command, run with no server beside it.
mapfile -t probe < <(docker image inspect -f '{{range .Config.Healthcheck.Test}}{{println .}}{{end}}' "$IMAGE" | sed '/^$/d')
if [ "${#probe[@]}" -lt 2 ] || [ "${probe[0]}" != CMD ]; then
  fail "the HEALTHCHECK is not in exec form: ${probe[*]:-none}"
fi
docker create --name "$C_HEALTH" --network none --entrypoint "${probe[1]}" "$IMAGE" "${probe[@]:2}" >/dev/null
run_to_exit "$C_HEALTH"
[ "$rc" -eq 1 ] || fail "the healthcheck with no server exited $rc, want 1: $out"

docker run -d --name "$C_RUN" -p 127.0.0.1::29260 -v "$DATA:/data" "$IMAGE" >/dev/null
# The healthcheck's start period is two minutes, and a check comes every 30 seconds.
for _ in $(seq 1 180); do
  state=$(docker inspect -f '{{.State.Status}} {{.State.Health.Status}}' "$C_RUN")
  [ "$state" = "running starting" ] || break
  sleep 1
done
[ "$state" = "running healthy" ] || fail "after a first start the container is $state, want running healthy"
version=$(docker exec "$C_RUN" /manade version)
token=$(docker exec "$C_RUN" /manade admin setup-token 2>/dev/null) || fail "manade admin setup-token failed"
[ -n "$token" ] || fail "manade admin setup-token printed nothing"
TREE=$(mktemp -d)
docker cp "$C_RUN:/data/tls-public/bundle.pem" "$TREE/" >/dev/null || fail "manade wrote no certificate for its users"
port=$(docker port "$C_RUN" 29260/tcp | sed 's/.*://')
answer=$(curl -sS --max-time 20 --cacert "$TREE/bundle.pem" -H 'Sec-Fetch-Site: same-origin' \
  --connect-to "127.0.0.1:29260:127.0.0.1:$port" https://127.0.0.1:29260/api/auth/state) \
  || fail "the API does not answer over HTTPS from outside: $answer"
case "$answer" in
  *'"setup_required":true'*) ;;
  *) fail "a first start does not offer the setup: $answer" ;;
esac
timeout 60 docker stop -t 50 "$C_RUN" >/dev/null || fail "manade did not stop within 50 seconds"
rc=$(docker inspect -f '{{.State.ExitCode}}' "$C_RUN")
[ "$rc" -eq 0 ] || fail "a stopped manade exited $rc, want 0"
printf 'manade image: %s starts, is healthy, answers over HTTPS and stops cleanly\n' "$version"

docker cp "$C_EMPTY:/usr/share/licenses" "$TREE/" >/dev/null || fail "the image has no readable /usr/share/licenses"
for f in manade/LICENSE manade/THIRD_PARTY_NOTICES.md go/LICENSE github.com/actions/scaleset/LICENSE; do
  [ -s "$TREE/licenses/$f" ] || fail "the licence tree lacks $f"
done
printf 'manade image: the licence tree holds manade, Go and scaleset\n'

printf 'manade image smoke: ok\n'
