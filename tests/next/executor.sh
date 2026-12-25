#!/usr/bin/env bash
# Tries the executor on a machine of its own, with a real Docker inside. Its jobs
# run a script in place of GitHub's runner: the image "trial" takes the ticket
# for one. Run by .github/workflows/next-trial.yaml.
set -uo pipefail
bad=0
ok() { printf 'ok    %s\n' "$1"; }
no() { printf 'WRONG %s\n' "$1"; bad=1; }
is() { if [ "$2" = "$3" ]; then ok "$1"; else no "$1: $2, want $3"; fi; }
t() { docker exec executor /trial "$@"; }
# of NAME FIELD: a field of a runner, "" when there is none.
of() { t state | jq -r --arg n "$1" ".runners[]? | select(.name==\$n) | .$2 // \"\""; }
# until SECONDS WHAT COMMAND: waits for the command to succeed.
until_() { local s="$1" what="$2"; shift 2; for _ in $(seq "$s"); do "$@" >/dev/null 2>&1 && { ok "$what"; return; }; sleep 1; done; no "$what: not within $s s"; }
ended() { [ "$(of "$1" phase)" = ended ]; }
running() { [ "$(of "$1" phase)" = running ]; }
proven() { [ "$(t state | jq -r .wall.proven)" = true ]; }

work=$(mktemp -d)
CGO_ENABLED=0 go build -o "$work/trial" ./internal/executor/trial || exit 1
printf '#!/bin/bash\nexec bash -c "$ACTIONS_RUNNER_INPUT_JITCONFIG"\n' >"$work/run.sh"; chmod 755 "$work/run.sh"
printf 'FROM ghcr.io/cplieger/manade-runner:base-dev\nCOPY run.sh /home/runner/run.sh\n' >"$work/Dockerfile"
docker build -q -t trial:local "$work" >/dev/null || exit 1
printf 'FROM docker:29-dind\nRUN apk add --no-cache nftables && apk del --no-cache iptables-legacy\nCOPY trial /trial\nENTRYPOINT ["docker-init","--","/trial"]\n' >"$work/Dockerfile.x"
docker build -q -t executor:local -f "$work/Dockerfile.x" "$work" >/dev/null || exit 1
docker network create --subnet 192.168.77.0/24 home >/dev/null
docker run -d --name executor --privileged --network home -v executor:/var/lib/docker --stop-timeout 90 executor:local >/dev/null

until_ 180 'the wall is proven after the start' proven
docker save trial:local | docker exec -i executor docker -H unix:///run/manade-docker.sock load -q >/dev/null; t fetch

echo '--- how a job ends'
t start well true 'curl -fsS https://pypi.org/simple/pip/ >/dev/null && echo fetched' >/dev/null
t start badly true 'echo oh; exit 3' >/dev/null
until_ 40 'a job runs and ends' ended well; is 'it ended well' "$(of well ending)" finished
until_ 20 'a job that fails ends' ended badly; is 'its number is kept' "$(of badly ending) $(of badly exit)" 'failed 3'
is 'the end of its log is kept' "$(t log badly)" oh
t start memory true 'tail /dev/zero' >/dev/null
until_ 60 'a job that takes too much memory ends' ended memory; is 'and it says so' "$(of memory ending)" out_of_memory
t start shut false 'curl -fsS https://api.github.com/zen >/dev/null && ! curl -fsS --max-time 8 https://pypi.org/simple/pip/ && ! curl -fsS --max-time 8 --noproxy "*" https://api.github.com/zen && git ls-remote https://github.com/cplieger/manade HEAD >/dev/null' >/dev/null
until_ 60 'a job without internet ends' ended shut; is 'it reaches GitHub and nothing else, without knowing how' "$(of shut ending)" finished
[ "$(of shut ending)" = finished ] || t log shut
t start twice true 'sleep 5' >/dev/null; t start twice true 'sleep 5' >/dev/null
is 'the same order twice is one job' "$(docker exec executor docker -H unix:///run/manade-docker.sock ps -q --filter name=twice | wc -l)" 1
is 'a job is nobody with no rights' "$(t start who true 'id -u; grep CapEff /proc/self/status | cut -f2; ls /var/run/docker.sock 2>&1 | grep -c "No such"' >/dev/null; for _ in $(seq 20); do ended who && break; sleep 1; done; t log who | tr '\n' ' ')" '1001 0000000000000000 1 '

echo '--- the wall goes while a job runs'
t start victim true 'sleep 120' >/dev/null; until_ 20 'a job runs' running victim
docker exec executor nft delete table inet manade
until_ 8 'the job is stopped within seconds' ended victim; is 'because of the wall' "$(of victim ending)" wall_open
docker exec executor nft list table inet manade >/dev/null && ok 'the wall was built again'
until_ 90 'and is proven again' proven
t start after true true >/dev/null; until_ 30 'jobs run again' ended after
docker exec executor nft add rule inet manade forward accept 2>/dev/null
until_ 8 'a rule somebody adds is noticed' sh -c "! docker exec executor nft list table inet manade | grep -q '^\s*accept$'"
until_ 90 'and the wall is proven again' proven

echo '--- the executor is stopped'
t start last true 'sleep 12; echo finished well' >/dev/null; until_ 20 'a job runs' running last
begin=$(date +%s); docker stop executor >/dev/null; took=$(($(date +%s) - begin))
if docker logs executor 2>&1 | grep -q 'A runner ended.*runner=last.*ending=finished'; then ok "it waited for the job ($took s)"; else no "it did not wait for the job ($took s)"; fi
is 'and ended by itself' "$(docker inspect -f '{{.State.ExitCode}}' executor)" 0

echo '--- the executor is killed'
docker start executor >/dev/null; until_ 120 'it starts again on the same data' proven
t start cut true 'sleep 100' >/dev/null; until_ 20 'a job runs' running cut
docker kill executor >/dev/null; docker start executor >/dev/null
until_ 120 'it starts again' proven
is 'and says what it interrupted' "$(of cut ending)" interrupted
is 'no network is left over but those in use' "$(docker exec executor docker -H unix:///run/manade-docker.sock network ls -q --filter label=manade.managed | wc -l)" 0

[ "$bad" = 0 ] || { echo '--- log'; docker logs executor 2>&1 | grep -v 'level=info msg="' | tail -60; t state; }
exit "$bad"
