#!/usr/bin/env bash
# Runs an image as it is shipped and queries it: smoke-test.sh <image>
set -euo pipefail

image=$1
network=smoke-test

cleanup() {
  local rc=$?
  if [ "$rc" -ne 0 ]; then docker logs service || true; fi
  docker rm -f service redis > /dev/null 2>&1 || true
  docker network rm "$network" > /dev/null 2>&1 || true
  exit "$rc"
}
trap cleanup EXIT

fail() {
  echo "::error::$*"
  exit 1
}

query() {
  dig @127.0.0.1 -p 15353 +short +tries=1 +time=2 "$@" || true
}

# expect <answer> <dig arguments>: waits for the answer
expect() {
  local want=$1 got
  shift
  for _ in $(seq 30); do
    got=$(query "$@")
    if [ "$got" = "$want" ]; then return; fi
    sleep 1
  done
  fail "$*: got '$got', want '$want'"
}

# start [docker run options]
start() {
  docker rm -f service > /dev/null 2>&1 || true
  docker run -d --name service --network "$network" \
    -p 127.0.0.1:15353:53/udp -p 127.0.0.1:15353:53/tcp \
    -e TMD_REDIS_ADDRESS=redis:6379 -e TMD_REDIS_ATTEMPTS=30 -e TMD_REDIS_INTERVALL=1s \
    -e TMD_HOSTS_ExamplePC1_MAC_1=1a:2b:3c:4d:2a:4b "$@" "$image" > /dev/null
}

docker network create "$network" > /dev/null

echo "Start before Redis, then answer over UDP and TCP"
start -e TMD_VERBOSE=True
sleep 2
docker run -d --name redis --network "$network" redis:8-alpine > /dev/null
until [ "$(docker exec redis redis-cli set 1a:2b:3c:4d:2a:4b 192.168.0.10 2> /dev/null)" = OK ]; do sleep 1; done
expect 192.168.0.10 examplepc1 A
expect 192.168.0.10 +tcp examplepc1 A
expect examplepc1. -x 192.168.0.10

echo "Follow a change in Redis"
docker exec redis redis-cli set 1a:2b:3c:4d:2a:4b 192.168.0.11 > /dev/null
expect 192.168.0.11 examplepc1 A

echo "Stop on SIGTERM"
docker stop -t 10 service > /dev/null
code=$(docker inspect --format '{{.State.ExitCode}}' service)
[ "$code" = 0 ] || fail "exit code $code after SIGTERM"

echo "Bind port 53 as root where it is privileged, as on the host network"
start --user 0:0 --sysctl net.ipv4.ip_unprivileged_port_start=1024
expect 192.168.0.11 examplepc1 A
