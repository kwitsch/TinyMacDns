# Repository instructions

## Language

Keep this repository entirely in English: all text, code, identifiers, comments, log messages, documentation, commit messages, branch names, pull request titles and descriptions, issues, and review comments. This applies even when the conversation with the user is in another language.

## Project

A small DNS server in Go that answers A and PTR queries for hosts identified by their MAC address. The addresses come from Redis, where [ArpRedisCollector](https://github.com/kwitsch/ArpRedisCollector) writes them. It is shipped only as the container image `ghcr.io/kwitsch/tinymacdns`. `README.md` describes the behavior and every setting.

| Path                | Content                                                                  |
| ------------------- | ------------------------------------------------------------------------ |
| `cmd/tinymacdns/`   | the server: wiring, signal handling, refresh loop, exit codes            |
| `internal/config/`  | reads the `TMD_*` environment variables and Docker secrets               |
| `internal/store/`   | connection to Redis and the format of the shared ARP table               |
| `internal/hosts/`   | current addresses of the hosts as an immutable table that is swapped     |
| `internal/server/`  | DNS server on UDP and TCP                                                |
| `.github/scripts/`  | smoke test of the container image, used by CI                            |

Data flow: every interval `hosts.Directory.Refresh` looks up all configured hosts in `store` and publishes a new table; `server` reads the current table for each query.

## Commands

```bash
go test ./...                                # unit tests
go test -race ./...                          # as in CI
golangci-lint run                            # linters and format check
golangci-lint fmt                            # format
go mod tidy -diff                            # go.mod and go.sum are tidy
shellcheck .github/scripts/*.sh
actionlint                                   # workflows
hadolint Dockerfile
docker build -t tinymacdns . && .github/scripts/smoke-test.sh tinymacdns
```

The race detector needs a 48-bit address space on arm64. On a Raspberry Pi it fails with `unsupported VMA range`; run the tests without `-race` there and leave the race check to CI.

## Go

- The binary is static (`CGO_ENABLED=0`) and runs in a `scratch` image: no shell and no other files.
- Prefer the standard library; a new dependency needs a reason.
- Fix a linter finding instead of silencing it. A `//nolint` names its linter and gives the reason.
- Log with `log/slog`. Never log the Redis password.

## Behavior to preserve

- The Redis format is shared with ArpRedisCollector: key `1a:2b:3c:4d:2a:4b` (lower case, colons, no prefix), value `192.168.0.10`. `TestFormatOfArpRedisCollector` pins it, and ArpRedisCollector has the matching test. Change it only in both repositories together.
- A failed lookup is not a missing host: while Redis fails, the last known addresses are served. Only a key that is really absent removes an address.
- A refresh never exposes a half-filled table to queries.
- Names of environment variables (including the misspelled `TMD_REDIS_INTERVALL`), secrets in `/run/secrets`, port 53, exit codes and the path `/tinymacdns` in the image are the public interface. Do not change them without need, and name a change in the pull request.
- A new or changed setting is documented in the table in `README.md` in the same change.

## Tests

- Write the test before the logic wherever possible. A bug fix starts with a regression test that fails without the fix.
- Unit tests do not depend on an external network: `miniredis` for Redis, free ports on `127.0.0.1` for DNS, `testing/synctest` for long timeouts.
- What only shows in the container (user, port 53, signals) belongs in the smoke test.

## CI and releases

- `ci.yml` runs on every pull request: linters, tests with the race detector, smoke test of the image, build for all platforms. It needs no secrets.
- `publish.yml` runs the same checks and then pushes to `ghcr.io`: the branch `development` becomes `edge`, a tag such as `v1.2` becomes `v1.2` and `latest`. A push to `main` publishes nothing.
- Actions are pinned to a commit with the version as a comment; Dependabot updates them. The versions of `golangci-lint`, `actionlint` and `hadolint` in `ci.yml` are raised by hand.

## Commits and pull requests

- Do not commit to `main`. Work on a branch and open a pull request.
- Before the pull request, run the server the way a user does and state in the description what was tried and what it showed.
- Do not add a `Co-authored-by:` trailer or a `Generated with` footer.
