---
title: Get started with gozar
description: Point a domain at a server abroad, install gozar with one command, and send your first request through it.
---

# Get started

This guide takes you from a fresh server to your first request through gozar in about ten minutes.

## What you need

- **A Linux server outside the filtered network**, with a public IP address. Ubuntu 22.04 or later, or Debian 12 or later, on amd64 or arm64. The smallest plan any provider sells is enough.
- **A domain name** whose DNS you can edit. A subdomain of a domain you already have works well, like `gozar.example.com`.
- **Ports 80 and 443 open** on the server. Some providers also have a firewall in their web panel.

> [!TIP]
> Choose a server location that both your users and the services you need can reach. A provider in Germany, the Netherlands or Finland usually works for Telegram, GitHub and most APIs.

## 1. Point your domain at the server

Add two DNS records at your DNS provider:

| Type | Name | Value |
|---|---|---|
| A | `gozar.example.com` | your server's IPv4 address |
| A | `*.gozar.example.com` | your server's IPv4 address |

gozar serves each service on its own subdomain, like `telegram.gozar.example.com`, so the second (wildcard) record matters. If your server has IPv6, add matching `AAAA` records too.

> [!IMPORTANT]
> If you use Cloudflare, set both records to **DNS only** (grey cloud) for now. gozar gets its own certificates. To put it behind Cloudflare's proxy instead, see [Behind Cloudflare](#behind-cloudflare-or-another-tls-proxy).

## 2. Install

Connect to the server with SSH and run:

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
```

The installer asks three things:

1. **Domain**: `gozar.example.com`.
2. **Services**: press Enter for the defaults (Telegram and GitHub), or list your own, like `telegram,github,openai`. `gozar services` lists them all.
3. **Email**: optional, for certificate expiry notices.

Then it does the following:

- Downloads the gozar binary for your CPU from the latest GitHub release, and checks it against the release's `SHA256SUMS`.
- Installs it to `/usr/local/bin/gozar`, and creates a system user `gozar` with no login shell.
- Writes `/etc/gozar/gozar.yaml` with your services and a new random access key.
- Starts a systemd service that runs as that user, with a hardened sandbox.
- Prints your base URLs.

Within a few seconds, gozar asks Let's Encrypt for a certificate for each name. Watch it happen with:

```bash
journalctl -u gozar -f
```

Each name logs `certificate ready`. If one logs `no certificate yet`, its DNS record isn't pointing at this server yet, or port 80 or 443 is closed. gozar tries again on the first request to that name.

## 3. Check it

```bash
gozar check
```

It checks the configuration, that every name resolves, and that this server can reach each upstream service:

```text
Configuration: ok (5 services, 1 keys, tls auto, listen :443)

DNS:
  ok    gozar.example.com → 203.0.113.5
  ok    telegram.gozar.example.com → 203.0.113.5
  ...

Upstreams, reached from this machine:
  ok    telegram         https://api.telegram.org: HTTP 302 in 41 ms
  ...
All checks passed.
```

Any HTTP status means the upstream answered. A `FAIL` means this server can't reach it.

## 4. Send your first request

Print your URLs:

```bash
gozar urls
```

```text
SERVICE    INSTEAD OF                 USE
telegram   https://api.telegram.org   https://telegram.gozar.example.com/gz_4k2m…
github     https://github.com         https://github.gozar.example.com/gz_4k2m…
```

Then, from your own computer or your server in Iran, call the Telegram API through gozar with your bot's token:

```bash
curl https://telegram.gozar.example.com/<key>/bot<TOKEN>/getMe
```

You get the same answer as from `api.telegram.org`. Now [use it from your code](usage.md).

> [!TIP]
> Open `https://gozar.example.com/<key>/` in a browser. It lists every base URL with code samples you can copy, for that key only.

## Upgrade

Run the installer again. It replaces the binary, keeps your configuration and keys, and restarts the service.

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
```

To install a specific version, set `GOZAR_VERSION=v0.1.0` before `bash`.

## Uninstall

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash -s -- --uninstall
```

This keeps `/etc/gozar` and `/var/lib/gozar`. Add `--purge` to delete your configuration, keys and certificates too.

## Install by hand

If you'd rather not pipe a script into a shell, do the same steps yourself:

```bash
# Download the binary for your CPU (amd64 or arm64) and its checksums.
curl -fsSLO https://github.com/mtnaskari/gozar/releases/latest/download/gozar_linux_amd64
curl -fsSLO https://github.com/mtnaskari/gozar/releases/latest/download/SHA256SUMS
grep ' gozar_linux_amd64$' SHA256SUMS | sha256sum -c
sudo install -m 0755 gozar_linux_amd64 /usr/local/bin/gozar

# A user and folders for it.
sudo useradd --system --home-dir /var/lib/gozar --no-create-home --shell /usr/sbin/nologin gozar
sudo install -d -m 0750 -o root -g gozar /etc/gozar
sudo install -d -m 0700 -o gozar -g gozar /var/lib/gozar

# The configuration, owned by gozar and readable only by it.
sudo gozar init --domain gozar.example.com
sudo chown gozar:gozar /etc/gozar/gozar.yaml
```

Each release also carries a [build provenance attestation](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations). Verify it with `gh attestation verify gozar_linux_amd64 --repo mtnaskari/gozar`.

Then save this as `/etc/systemd/system/gozar.service`, which is what the installer writes:

```ini
[Unit]
Description=gozar reverse proxy
Documentation=https://mtnaskari.github.io/gozar/
After=network-online.target
Wants=network-online.target

[Service]
User=gozar
Group=gozar
ExecStart=/usr/local/bin/gozar run --config /etc/gozar/gozar.yaml
ExecReload=/bin/kill -HUP $MAINPID
Restart=on-failure
RestartSec=2
LimitNOFILE=65536
AmbientCapabilities=CAP_NET_BIND_SERVICE
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=/var/lib/gozar
ProtectHome=true
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX
RestrictNamespaces=true
RestrictRealtime=true
RestrictSUIDSGID=true
LockPersonality=true
MemoryDenyWriteExecute=true
SystemCallArchitectures=native

[Install]
WantedBy=multi-user.target
```

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now gozar
```

To build from source instead, you need Go 1.26.12 or later: `go install github.com/mtnaskari/gozar/cmd/gozar@latest`.

## Without a domain

Leave the domain empty when the installer asks. gozar then serves plain HTTP on port 8080, and every service is a path on one address:

```text
http://203.0.113.5:8080/<key>/telegram/bot<TOKEN>/getMe
```

Use `gozar urls --origin http://203.0.113.5:8080` to print URLs with your server's address. This is fine for trying gozar out, but your access key and API tokens then cross the internet unencrypted. Use a domain for anything real.

## Behind Cloudflare or another TLS proxy

If a proxy in front of gozar handles HTTPS, run gozar with `tls: off` and let the proxy reach it on port 8080:

```yaml
domain: gozar.example.com
tls: "off"
listen: ":8080"
```

gozar strips `CF-Connecting-IP`, `X-Forwarded-For` and similar headers, so the upstream service never sees your users' addresses. It reads `X-Forwarded-Proto` only to write `https://` into redirects and the usage page.

Cloudflare's free certificate covers only one level of subdomain. With `domain: gozar.example.com`, names like `telegram.gozar.example.com` are two levels deep and need Cloudflare's Advanced Certificate Manager. To stay on the free plan, use a domain of its own, like `domain: example.net`, so services are one level deep.

Note that a proxy such as Cloudflare then sees every request in plain text, including access keys and API tokens.
