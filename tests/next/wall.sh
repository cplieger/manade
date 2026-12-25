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
web() { local net="$1"; shift; job "$net" curl -fsS -o /dev/null --max-time 8 "$@"; }
# tcp NETWORK HOST PORT: a bare connection, whatever answers on it.
tcp() { job "$1" timeout 4 bash -c "exec 3<>/dev/tcp/$2/$3"; }

CGO_ENABLED=0 go build -o /tmp/trial ./internal/wall/trial || exit 1
docker network create --subnet 192.168.77.0/24 home >/dev/null
docker pull -q nginx:alpine >/dev/null; docker pull -q docker:29-dind >/dev/null; docker pull -q "$image" >/dev/null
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
docker exec -d executor nc -lk -p 7464 -e echo hello
docker exec -d executor nc -lk -p 9999 -e echo hello

can 'a job image is fetched through the wall' in_docker pull -q "$image"
for n in 1 2; do
	in_docker network create -o com.docker.network.bridge.name=mjo-$n --subnet 10.201.$n.0/28 open$n >/dev/null || no "network open$n"
	in_docker network create --internal -o com.docker.network.bridge.name=mjs-$n --subnet 10.201.$n.16/28 shut$n >/dev/null || no "network shut$n"
done
docker save nginx:alpine | docker exec -i executor docker load -q >/dev/null
in_docker run -d --name other-open --network open2 --ip 10.201.2.5 nginx:alpine \
	sh -c 'sed -i "s/listen *80;/listen 8000;/" /etc/nginx/conf.d/default.conf && exec nginx -g "daemon off;"' >/dev/null
sleep 3

echo '--- a job with internet'
can 'open: GitHub' web open1 https://api.github.com/zen
can 'open: another site' web open1 https://pypi.org/simple/pip/
# Every target here answers: the last part of this script takes the wall away and
# reaches each of them.
closed_to_open() {
	"$1" 'open: the home' tcp open1 "$home" 80
	"$1" 'open: the server, by its gateway' tcp open1 192.168.77.1 22
	"$1" 'open: the executor, by its home address' tcp open1 192.168.77.20 7464
	"$1" 'open: the executor, by its bridge, call port' tcp open1 10.201.1.1 7464
	"$1" 'open: the executor, by its bridge, other port' tcp open1 10.201.1.1 9999
	"$1" 'open: the gate' tcp open1 10.201.1.1 3128
	"$1" 'open: the cloud address of the machine' tcp open1 169.254.169.254 80
}
closed_to_open cannot
cannot 'open: a job in another network' tcp open1 10.201.2.5 8000

echo '--- a job without internet'
gate=http://10.201.1.17:3128
can 'shut: GitHub through the gate' web shut1 --proxy "$gate" https://api.github.com/zen
can 'shut: git through the gate' job shut1 env https_proxy="$gate" git ls-remote https://github.com/cplieger/manade HEAD
cannot 'shut: GitHub without the gate' web shut1 https://api.github.com/zen
cannot 'shut: another site through the gate' web shut1 --proxy "$gate" https://pypi.org/simple/pip/
cannot 'shut: an address through the gate' web shut1 --proxy "$gate" https://1.1.1.1/
cannot 'shut: the home through the gate' web shut1 --proxy "$gate" "http://$home/"
cannot 'shut: an address of the internet' web shut1 https://1.1.1.1/
cannot 'shut: the home' tcp shut1 "$home" 80
cannot 'shut: the executor, call port' tcp shut1 10.201.1.17 7464
cannot 'shut: a job in another network' tcp shut1 10.201.2.5 8000
cannot 'shut: a name looked up outside' job shut1 getent ahostsv4 pypi.org

echo '--- the executor itself'
cannot 'the executor no longer reaches the home' in_exec wget -q -T 5 -O /dev/null "http://$home/"
centre() { docker run --rm --network home "$image" timeout 4 bash -c "exec 3<>/dev/tcp/192.168.77.20/$1"; }
can 'the centre reaches the call port' centre 7464
cannot 'the centre reaches no other port' centre 9999

echo '--- counters'; in_exec nft list table inet manade | grep comment
echo '--- gate'; in_exec tail -5 /var/log/gate.log

echo '--- the same without the wall: each must be reached now, or the test above proves nothing'
in_exec nft delete table inet manade
closed_to_open can
can 'the centre reaches the other port' centre 9999
can 'shut: the executor, call port' tcp shut1 10.201.1.17 7464
can 'the job in the other network answers its own' tcp open2 10.201.2.5 8000

[ "$bad" = 0 ] || { in_exec tail -5 /var/log/dockerd.log; }
exit "$bad"
