#!/usr/bin/env bash
# Tries the wall on a machine of its own: a Docker inside a container, the rules
# loaded before it starts, and jobs that try to get out. A second container
# plays the home network. Run by .github/workflows/next-trial.yaml.
set -uo pipefail

image=ghcr.io/cplieger/manade-runner:base-dev
home=192.168.77.10
bad=0

ok() { printf 'ok    %s\n' "$1"; }
no() { printf 'WRONG %s\n' "$1"; bad=1; }
# can/cannot NAME COMMAND...: the command must succeed, or must fail.
can() { local n="$1"; shift; if "$@" >/tmp/out 2>&1; then ok "$n"; else no "$n: $(tail -c 300 /tmp/out)"; fi; }
cannot() { local n="$1"; shift; if "$@" >/tmp/out 2>&1; then no "$n: it worked"; else ok "$n"; fi; }
in_exec() { docker exec executor "$@"; }
in_docker() { docker exec executor docker "$@"; }
# from NETWORK COMMAND...: runs as a job in that network.
job() { local net="$1"; shift; in_docker run --rm --network "$net" --cap-drop ALL --security-opt no-new-privileges --dns 1.1.1.1 "$image" "$@"; }
web() { local net="$1"; shift; job "$net" curl -sS -o /dev/null --max-time 8 "$@"; }

CGO_ENABLED=0 go build -o /tmp/trial ./internal/wall/trial || exit 1
docker network create --subnet 192.168.77.0/24 home >/dev/null
docker run -d --name neighbour --network home --ip "$home" nginx:alpine >/dev/null
docker run -d --name executor --privileged --network home --ip 192.168.77.20 -v executor:/var/lib/docker \
	--sysctl net.ipv6.conf.all.disable_ipv6=1 --entrypoint sleep docker:29-dind infinity >/dev/null
docker cp /tmp/trial executor:/trial
in_exec apk add -q nftables
can 'before the wall the executor reaches the home' in_exec wget -q -T 5 -O /dev/null "http://$home/"

in_exec sh -c '/trial rules > /rules.nft && nft -f /rules.nft' || { no 'the rules load'; exit 1; }
can 'the rules load a second time over the first' in_exec nft -f /rules.nft
docker exec -d executor sh -c 'dind dockerd --host=unix:///var/run/docker.sock --bridge=none --ip6tables=false >/var/log/dockerd.log 2>&1'
for _ in $(seq 60); do in_docker info >/dev/null 2>&1 && break; sleep 1; done
can 'Docker starts behind the wall' in_docker info
docker exec -d executor sh -c '/trial gate >/var/log/gate.log 2>&1'
docker exec -d executor sh -c 'while :; do echo hello | nc -l -p 7464; done'
docker exec -d executor sh -c 'while :; do echo hello | nc -l -p 9999; done'

can 'a job image is fetched through the wall' in_docker pull -q "$image"
for n in 1 2; do
	in_docker network create -o com.docker.network.bridge.name=mjo-$n --subnet 10.201.$n.0/28 open$n >/dev/null || no "network open$n"
	in_docker network create --internal -o com.docker.network.bridge.name=mjs-$n --subnet 10.201.$n.16/28 shut$n >/dev/null || no "network shut$n"
done
in_docker run -d --name other-open --network open2 --ip 10.201.2.5 "$image" python3 -m http.server 8000 >/dev/null 2>&1 \
	|| in_docker run -d --name other-open --network open2 --ip 10.201.2.5 nginx:alpine >/dev/null
sleep 3

echo '--- a job with internet'
can 'open: GitHub' web open1 https://api.github.com/zen
can 'open: another site' web open1 https://pypi.org/simple/pip/
cannot 'open: the home' web open1 "http://$home/"
cannot 'open: the server, by its gateway' web open1 http://192.168.77.1:22/
cannot 'open: the executor, by its home address' web open1 http://192.168.77.20:7464/
cannot 'open: the executor, by its bridge, call port' web open1 http://10.201.1.1:7464/
cannot 'open: the executor, by its bridge, other port' web open1 http://10.201.1.1:9999/
cannot 'open: the gate' web open1 --proxy http://10.201.1.1:3128 https://api.github.com/zen
cannot 'open: a job in another network' web open1 http://10.201.2.5:8000/
cannot 'open: the cloud address of the machine' web open1 http://169.254.169.254/

echo '--- a job without internet'
gate=http://10.201.1.17:3128
can 'shut: GitHub through the gate' web shut1 --proxy "$gate" https://api.github.com/zen
can 'shut: git through the gate' job shut1 env https_proxy="$gate" git ls-remote https://github.com/cplieger/manade HEAD
cannot 'shut: GitHub without the gate' web shut1 https://api.github.com/zen
cannot 'shut: another site through the gate' web shut1 --proxy "$gate" https://pypi.org/simple/pip/
cannot 'shut: an address through the gate' web shut1 --proxy "$gate" https://1.1.1.1/
cannot 'shut: the home through the gate' web shut1 --proxy "$gate" "http://$home/"
cannot 'shut: an address of the internet' web shut1 https://1.1.1.1/
cannot 'shut: the home' web shut1 "http://$home/"
cannot 'shut: the executor, call port' web shut1 http://10.201.1.17:7464/
cannot 'shut: a job in another network' web shut1 http://10.201.2.5:8000/
cannot 'shut: a name looked up outside' job shut1 getent ahostsv4 pypi.org

echo '--- the executor itself'
cannot 'the executor no longer reaches the home' in_exec wget -q -T 5 -O /dev/null "http://$home/"
can 'the centre reaches the call port' docker run --rm --network home "$image" curl -sS --http0.9 -o /dev/null --max-time 5 http://192.168.77.20:7464/
cannot 'the centre reaches no other port' docker run --rm --network home "$image" curl -sS --http0.9 -o /dev/null --max-time 5 http://192.168.77.20:9999/

echo '--- counters'; in_exec nft list table inet manade | grep comment
echo '--- gate'; in_exec tail -5 /var/log/gate.log
[ "$bad" = 0 ] || { in_exec tail -20 /var/log/dockerd.log; in_exec nft list ruleset | head -150; }
exit "$bad"
