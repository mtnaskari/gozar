---
title: Development
description: Build gozar from source, run its tests, try it on your own machine, and make a release.
---

# Development

gozar needs Go 1.26.11 or later.

## Build and run it locally

```bash
git clone https://github.com/mtnaskari/gozar.git
cd gozar
make build
./gozar init --config ./dev.yaml --listen 127.0.0.1:8080
./gozar run --config ./dev.yaml
```

Then, in another terminal:

```bash
./gozar urls --config ./dev.yaml
curl http://127.0.0.1:8080/<key>/github-api/zen
```

## Layout

| Path | What it holds |
|---|---|
| `cmd/gozar` | The command-line tool. |
| `internal/config` | Reading, checking and writing `gozar.yaml`, the built-in services and keys. |
| `internal/proxy` | The HTTP handler: key check, routing, header stripping, redirects and the usage page. |
| `internal/samples` | Code samples for the usage page. |
| `internal/server` | Listeners, TLS certificates and reloading. |
| `install.sh` | The installer. |
| `scripts/` | End-to-end tests for the installer and the Docker image. |
| `docs/`, `site/` | This documentation, and the script that builds the site. |

## Tests

```bash
make check
```

That runs `gofmt`, `go vet`, golangci-lint, govulncheck, and the tests with the race detector. The tests start real upstream and proxy servers on local ports, including TLS with HTTP/2, streams, WebSockets and reloading.

Two end-to-end scripts run in CI:

```bash
bash scripts/test-docker.sh                     # builds the image and sends traffic through it
sudo bash scripts/test-install.sh ./gozar       # installer, systemd, keys, upgrade, uninstall; Linux only
```

`make shellcheck` checks the shell scripts.

## Documentation

The pages are Markdown in `docs/`. The site is built from them by a small Node.js script, and deployed from `main`:

```bash
cd site && npm ci && npm run build   # writes _site/
```

A new page must be added to the navigation in `site/build.mjs`.

## Releases

Versions follow [Semantic Versioning](https://semver.org/):

1. List the changes since the last tag, and pick the bump from the largest one.
2. Move the `Unreleased` entries in `CHANGELOG.md` under the new version and date.
3. Commit as `chore(release): X.Y.Z`, and tag `vX.Y.Z`.
4. Push the tag. The release workflow tests, builds binaries for Linux and macOS, writes `SHA256SUMS`, attests the build, publishes the GitHub release, and pushes the image to `ghcr.io`.

A pushed tag is never moved or reused. A mistake is fixed by a new release.
