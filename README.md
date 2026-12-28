# TinyMacDns

[![Publish](https://github.com/kwitsch/TinyMacDns/actions/workflows/publish.yml/badge.svg)](https://github.com/kwitsch/TinyMacDns/actions/workflows/publish.yml)

A small DNS and reverse DNS server for hosts that are identified by their MAC address. You configure names and MAC addresses; the current IPv4 addresses come from an ARP table in Redis, which [ArpRedisCollector](https://github.com/kwitsch/ArpRedisCollector) keeps up to date. So a host keeps its name when DHCP gives it a new address.

It ships as a small static container image for `amd64`, `arm64`, `arm/v7` and `arm/v6`.

## Quick start

```yaml
services:
  redis:
    image: redis:8-alpine
    restart: unless-stopped
    ports:
      - "127.0.0.1:6379:6379"

  collector:
    image: ghcr.io/kwitsch/arprediscollector
    restart: unless-stopped
    network_mode: host
    environment:
      ARC_REDIS_ADDRESS: 127.0.0.1:6379
      ARC_ARP_SUBNET_1: 192.168.0.0/24

  dns:
    image: ghcr.io/kwitsch/tinymacdns
    restart: unless-stopped
    ports:
      - "53:53/udp"
      - "53:53/tcp"
    environment:
      TMD_REDIS_ADDRESS: redis:6379
      TMD_HOSTS_ExamplePC1_MAC_1: 1a:2b:3c:4d:2a:4b
      TMD_HOSTS_ExampleLaptop_MAC_1: 3c:4d:2a:4b:1a:2b
      TMD_HOSTS_ExampleLaptop_MAC_2: 3c:4d:2a:4b:1a:2c
```

```bash
docker compose up -d
dig @127.0.0.1 +short examplepc1
dig @127.0.0.1 +short -x 192.168.0.10
```

## Image tags

| Tag         | Content                                                      |
| ----------- | ------------------------------------------------------------ |
| `edge`      | latest state of the branch `development`                     |
| `<version>` | release with the git tag of the same name, for example `v1.0` |
| `latest`    | most recent release                                          |

## Configuration

The server is configured with environment variables. An empty variable counts as unset. A value that cannot be read, such as a duration without a unit or an incomplete MAC address, stops the server at startup with an error message.

| Variable                       | Default          | Description                                                                           |
| ------------------------------ | ---------------- | ------------------------------------------------------------------------------------- |
| `TMD_HOSTS_<hostname>_MAC_<n>` |                  | MAC address of a host                                                                 |
| `TMD_REDIS_ADDRESS`            | `localhost:6379` | address of the Redis server as `host:port`                                            |
| `TMD_REDIS_USERNAME`           |                  | user name for Redis                                                                   |
| `TMD_REDIS_PASSWORD`           |                  | password for Redis                                                                    |
| `TMD_REDIS_DATABASE`           | `0`              | number of the Redis database                                                          |
| `TMD_REDIS_ATTEMPTS`           | `3`              | attempts to connect to Redis at startup; the server stops when all fail               |
| `TMD_REDIS_COOLDOWN`           | `1s`             | pause between two of these attempts                                                   |
| `TMD_REDIS_INTERVALL`          | `5m`             | time between two reads of the addresses from Redis; also the TTL of the DNS answers   |
| `TMD_VERBOSE`                  | `false`          | debug log with every query                                                            |

- `<hostname>` is case-insensitive. It may contain dots, but no underscore.
- `<n>` is a number. A host with several network adapters gets one variable for each. The lowest number that has an address in Redis wins.
- MAC addresses can be written with colons, hyphens or dots, in upper or lower case.
- Durations need a unit, for example `90s` or `5m`.
- Every setting can also be a Docker secret: a file in `/run/secrets` with the name of the variable. It takes precedence over the variable. The user of the container (`65534`) must be able to read it.

## Answers

| Query                    | Answer                                                        |
| ------------------------ | ------------------------------------------------------------- |
| `A`                      | current address of the host, otherwise `NXDOMAIN`             |
| `PTR` of an IPv4 address | configured name in lower case, otherwise `NXDOMAIN`           |
| any other type           | empty answer without error                                    |

The server does not forward queries. Point your main DNS server to it for these names and for the reverse zone of your network.

If several hosts have the same address, the first name in alphabetical order is the answer to the `PTR` query.

A host that is no longer in Redis loses its address with the next read. While Redis cannot be reached, the last known addresses stay in use.

## Redis format

| Key                                                                  | Value                                     |
| -------------------------------------------------------------------- | ----------------------------------------- |
| MAC address in lower case with colons, for example `1a:2b:3c:4d:2a:4b` | IPv4 address, for example `192.168.0.10` |

The server only reads. Anything that writes this format can replace ArpRedisCollector.

## Notes on operation

- The container runs as an unprivileged user (`65534`). Port 53 works with the default network settings of Docker. With `network_mode: host` the port is privileged: add `user: "0:0"` to the service.
- Exit codes: `1` invalid configuration, `2` Redis not reachable at startup, `3` DNS server failed, for example because port 53 is in use.

## Development

Requires the Go version from `go.mod`.

```bash
go test ./...
golangci-lint run
docker build -t tinymacdns .
.github/scripts/smoke-test.sh tinymacdns
```

[AGENTS.md](AGENTS.md) describes the structure and the rules of the repository.

## License

[Apache License 2.0](LICENSE)
