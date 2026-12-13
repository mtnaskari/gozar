---
title: Configuration
description: The few settings in gozar.yaml, where gozar keeps its encrypted data and master key, and how to send gozar's own traffic through another proxy.
---

# Configuration

Proxies, keys, domains and people are set in the [panel](panel.md). `gozar.yaml` holds only what gozar needs before the panel is up: where to listen, whether to handle TLS, and where the data and the master key are.

gozar reads `/etc/gozar/gozar.yaml` by default. Use `--config PATH`, or the `GOZAR_CONFIG` environment variable, to choose another. `gozar init` writes it.

## An example

```yaml
tls: auto
listen: :443
http_listen: :80
data_dir: /var/lib/gozar
master_key: /etc/gozar/master.key
```

An empty file means the same: every setting has a default.

## Settings

| Setting | Default | Meaning |
|---|---|---|
| `tls` | `auto` | `auto`: gozar gets certificates from Let's Encrypt for the domains set in the panel, and uses a temporary certificate for the IP address. `off`: plain HTTP, behind another proxy that handles HTTPS, or on your own machine. |
| `listen` | `:443`, or `:8080` with `tls: off` | Address for the main listener. |
| `http_listen` | `:80` with `tls: auto` | Address for the plain HTTP listener. It answers certificate challenges and the [domain check](domains.md#the-three-steps), and redirects `GET` and `HEAD` requests to HTTPS. Other methods get `400`, so a request body isn't sent in the clear twice. Not used with `tls: off`. |
| `data_dir` | `/var/lib/gozar` | Where gozar keeps its encrypted state, counters and certificates. |
| `master_key` | `/etc/gozar/master.key` | The master key file. It must be outside `data_dir`, so a copy of the data alone is useless. |
| `max_body_mb` | `100` | Largest request body, in MiB. Use `-1` for no limit. Telegram bots can upload files up to 50 MB. |
| `log_requests` | `false` | Log one line per request: proxy, method, status, time and key name. Never the path or query, which can contain tokens. |
| `trusted_proxies` | none | Addresses or CIDR ranges of proxies in front of gozar, such as nginx or Cloudflare. See [below](#behind-another-proxy). |

`data_dir` and `master_key` must be absolute paths. gozar refuses a file with an unknown setting, so a typo can't be silently ignored. A gozar 0.1 file, with `keys` or `services`, is refused with a note on how to move to 0.2.

Changes to this file apply after a restart: `sudo systemctl restart gozar`. Changes in the panel apply at once.

## Behind another proxy

When gozar runs with `tls: off` behind nginx, Caddy or Cloudflare, every request seems to come from that proxy's address. The panel's sign-in limits would then count all your users as one client. List the proxy's addresses in `trusted_proxies`, so gozar believes the `X-Forwarded-For` header they send:

```yaml
tls: off
listen: 127.0.0.1:8080
trusted_proxies:
  - 127.0.0.1
  - 10.0.0.0/8
```

gozar reads `X-Forwarded-For` from the right, skipping trusted addresses, and takes the first address that isn't trusted. It uses that address only for sign-in rate limits. It doesn't log it, store it, or forward it.

Without `trusted_proxies`, gozar ignores `X-Forwarded-For`, so a client can't forge its address. List only proxies you control or trust: a listed proxy can name any address. With Cloudflare, list [Cloudflare's published ranges](https://www.cloudflare.com/ips/).

## The data directory

| File | Holds |
|---|---|
| `state.gzr` | People, sessions, invites, proxies, key hashes, settings and the activity log. |
| `stats.gzr` | Counters and the failure log. |
| `certs/*.gzr` | Let's Encrypt certificates and the ACME account key. The file names are keyed hashes, so they don't show the domains. |
| `temp-cert.gzr` | The temporary certificate for the IP address. |
| `setup-code` | The one-time setup code, until the super admin signs up. |
| `lock` | Keeps a second gozar from using the same data. |

Every `.gzr` file is encrypted with the master key. See the [security model](security.md).

## The master key

`gozar init` makes a random 32-byte master key and writes it, base64-encoded, to `master_key` with mode `0600`. It never replaces an existing key, since that would make all the data unreadable.

When systemd starts gozar with `LoadCredential=master.key:…`, gozar reads the key from `$CREDENTIALS_DIRECTORY` instead. That lets the file stay readable by root alone.

> [!IMPORTANT]
> Back the master key up somewhere safe, apart from the data. Losing it means losing the data: proxies, keys and people would have to be set up again. A backup of the data without the key reveals nothing.

## gozar's own outbound proxy

gozar connects to upstream services directly. To send that traffic through another proxy, set the standard environment variables for the service:

```bash
sudo systemctl edit gozar
```

```ini
[Service]
Environment=HTTPS_PROXY=http://proxy.internal:3128
Environment=NO_PROXY=localhost,127.0.0.1
```

## Logs

gozar logs to standard error, which systemd collects:

```bash
journalctl -u gozar -f
```

It logs startup, the temporary certificate's fingerprint, certificates, and upstream connection errors, without request paths. Set `GOZAR_LOG=debug` for more detail, including TLS handshake errors.
