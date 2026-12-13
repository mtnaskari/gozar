---
title: Get started with gozar
description: Install gozar on a server abroad with one command, sign up in its web panel with the setup code, add a proxy and send your first request.
---

# Get started

This guide takes you from a fresh server to your first request through gozar in about ten minutes.

## What you need

- **A Linux server outside the filtered network**, with a public IP address. Ubuntu 22.04 or later, or Debian 12 or later, on amd64 or arm64. The smallest plan any provider sells is enough.
- **Ports 80 and 443 open** on the server. Some providers also have a firewall in their web panel.
- **A domain name, later.** You can start with the server's IP address and add domains in the panel when you're ready. See [Domains and HTTPS](domains.md).

> [!TIP]
> Choose a server location that both your users and the services you need can reach. A provider in Germany, the Netherlands or Finland usually works for Telegram, GitHub and most APIs.

## 1. Install

Connect to the server with SSH and run:

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
```

It asks nothing. It:

- Downloads the gozar binary for your CPU from the latest GitHub release, and checks it against the release's `SHA256SUMS`.
- Installs it to `/usr/local/bin/gozar`, and creates a system user `gozar` with no login shell.
- Writes `/etc/gozar/gozar.yaml` and a new random **master key** at `/etc/gozar/master.key`. Everything gozar stores is encrypted with this key.
- Starts a systemd service that runs as the `gozar` user, in a hardened sandbox. systemd hands it the master key at start, so the `gozar` user can't read the key file itself.
- Prints the panel's address, a one-time **setup code**, and the fingerprint of a temporary certificate:

```text
Open the panel:  https://203.0.113.5/
Setup code:      7K3M-QX9P-2WRT-HV4C
                 The first person to sign up with it becomes the super admin.

Until the panel has a domain, the browser warns about a temporary certificate.
It is safe to continue if it shows this SHA-256 fingerprint:
  D3:F0:5F:A6:…
```

> [!IMPORTANT]
> Back up `/etc/gozar/master.key` somewhere safe, apart from the server's data. Without it, the data in `/var/lib/gozar` can't be read, by you or anyone else.

## 2. Sign up

Open the address in a browser. Until the panel has a domain, gozar uses a self-signed certificate, so the browser warns. Compare the fingerprint the browser shows (click the warning, then the certificate) with the one the installer printed, then continue.

Enter the setup code, a username and a password. You are now the **super admin**. The code stops working as soon as it's used. To see it again before that:

```bash
sudo gozar setup-code
```

Next, turn on two-step sign-in under **My account**.

## 3. Add a proxy and a key

1. Open **Proxies**, then **Add a proxy**, and pick a service, like *Telegram Bot API*. Or choose *Another service* and give a name and the API's address.
2. On the proxy's page, press **New key**, and name it after who or what uses it, like `sales bot`.
3. Copy the key now. gozar keeps only a fingerprint of it and can never show it again.

The page also shows the base URL to use, with `{KEY}` where your key goes.

## 4. Send your first request

Call the Telegram API through gozar with your bot's token:

```bash
curl https://203.0.113.5/<key>/bot<TOKEN>/getMe -k
```

You get the same answer as from `api.telegram.org`. The `-k` is only needed while the server has no domain. Most programs refuse the temporary certificate, so give the panel or the proxy a domain before real use: see [Domains and HTTPS](domains.md).

Then [use it from your code](usage.md).

## Upgrade

Run the installer again. It replaces the binary, keeps your data and master key, and restarts the service.

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
```

To install a specific version, set `GOZAR_VERSION=v0.2.0` before `bash`.

### From gozar 0.1

gozar 0.2 keeps proxies, keys and people in an encrypted store managed by the panel, not in `gozar.yaml`. The 0.1 configuration is not imported: the installer moves it to `/etc/gozar/gozar.yaml.0.1.bak`, and the old keys stop working. Set your proxies up again in the panel, give each one a domain if you used subdomains, and hand out new keys.

## Uninstall

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash -s -- --uninstall
```

This keeps the data and the master key. Add `--purge` to delete them too.

## Install by hand

Download the binary for your CPU and `SHA256SUMS` from the [latest release](https://github.com/mtnaskari/gozar/releases/latest), and check it:

```bash
sha256sum -c --ignore-missing SHA256SUMS
sudo install -m 0755 gozar_linux_amd64 /usr/local/bin/gozar
```

Each release also carries a [build provenance attestation](https://docs.github.com/en/actions/security-for-github-actions/using-artifact-attestations). Verify it with `gh attestation verify gozar_linux_amd64 --repo mtnaskari/gozar`.

Create the user, the directories, the configuration and the master key:

```bash
sudo useradd --system --home-dir /var/lib/gozar --no-create-home --shell /usr/sbin/nologin gozar
sudo install -d -m 0750 -o root -g gozar /etc/gozar
sudo install -d -m 0700 -o gozar -g gozar /var/lib/gozar
sudo gozar init
sudo chown root:gozar /etc/gozar/gozar.yaml && sudo chmod 0640 /etc/gozar/gozar.yaml
```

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
LoadCredential=master.key:/etc/gozar/master.key
Restart=on-failure
RestartSec=2
LimitNOFILE=65536
UMask=0077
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
sudo gozar setup-code
```

`LoadCredential` needs systemd 247 or later. On older systems, or where credentials don't work (some containers), leave that line out and let the `gozar` group read the key: `sudo chgrp gozar /etc/gozar/master.key && sudo chmod 0640 /etc/gozar/master.key`. The installer does this by itself when it has to.

To build from source instead, you need Go 1.26.12 or later: `go install github.com/mtnaskari/gozar/cmd/gozar@latest`.

## Behind Cloudflare or another TLS proxy

If a proxy in front of gozar handles HTTPS, install with `GOZAR_TLS=off`. gozar then serves plain HTTP on port 8080 and gets no certificates:

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo GOZAR_TLS=off bash
```

Point the proxy at `http://<server>:8080`. gozar strips `CF-Connecting-IP`, `X-Forwarded-For` and similar headers, so the upstream service never sees your users' addresses. It reads `X-Forwarded-Proto` to know the browser used HTTPS, for the panel's cookies and redirects.

Add the proxy's addresses to [`trusted_proxies`](configuration.md#behind-another-proxy) in `/etc/gozar/gozar.yaml`, then restart gozar, so the panel's sign-in limits see your users' addresses rather than the proxy's.

Note that a proxy such as Cloudflare then sees every request in plain text, including access keys and API tokens.
