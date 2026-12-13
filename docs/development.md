---
title: Development
description: Build gozar from source, run its tests, try it on your own machine, and make a release.
---

# Development

gozar needs Go 1.26.12 or later.

## Build and run it locally

```bash
git clone https://github.com/mtnaskari/gozar.git
cd gozar
make build
./gozar init --config ./dev/gozar.yaml --tls off --listen 127.0.0.1:8080 \
  --data-dir "$PWD/dev/data" --master-key "$PWD/dev/keys/master.key"
./gozar run --config ./dev/gozar.yaml
```

Then open `http://127.0.0.1:8080/`, and sign up with the code from:

```bash
./gozar setup-code --config ./dev/gozar.yaml
```

The panel's files are embedded in the binary, so rebuild after changing them.

## Layout

| Path | What it holds |
|---|---|
| `cmd/gozar` | The command-line tool. |
| `internal/config` | Reading, checking and writing `gozar.yaml`. |
| `internal/vault` | The master key, subkeys, sealing and keyed hashes. |
| `internal/store` | The encrypted state: people, sessions, proxies, keys and settings, with validation. |
| `internal/auth` | Password hashing and rules, TOTP, and rate limits. |
| `internal/stats` | Counters and the failure log. |
| `internal/catalog` | The built-in services. |
| `internal/proxy` | The HTTP handler: key check, routing, header stripping and redirects. |
| `internal/panel` | The panel's JSON API, and its web files in `internal/panel/web`. |
| `internal/samples` | Code samples shown in the panel. |
| `internal/server` | Listeners, TLS certificates and start-up. |
| `install.sh` | The installer. |
| `scripts/` | End-to-end tests for the installer and the Docker image. |
| `docs/`, `site/` | This documentation, and the script that builds the site. |

The panel is plain JavaScript modules and CSS with no build step and no third-party code. Its text is in `internal/panel/web/assets/i18n.js`, in English and Persian: add every new string to both. It bundles the [Estedad](https://github.com/aminabedi68/Estedad) font, under the SIL Open Font License (`assets/fonts/OFL.txt`).

## Tests

```bash
make check
```

That runs `gofmt`, `go vet`, golangci-lint, govulncheck, and the tests with the race detector. The tests start real upstream and proxy servers on local ports, including TLS with HTTP/2, streams, WebSockets, the panel's API, and restarts on encrypted data.

Two end-to-end scripts run in CI:

```bash
bash scripts/test-docker.sh                     # builds the image, signs up and sends traffic through it
sudo bash scripts/test-install.sh ./gozar       # installer, systemd, sign-up, traffic, reset-admin, upgrade, uninstall; Linux only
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
