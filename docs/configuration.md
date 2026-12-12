---
title: Configuration
description: Every setting in gozar.yaml, how changes are applied while gozar runs, and how to send gozar's own traffic through another proxy.
---

# Configuration

gozar reads one YAML file, `/etc/gozar/gozar.yaml` by default. Use `--config PATH`, or the `GOZAR_CONFIG` environment variable, to choose another.

`gozar init` writes it, and `gozar add`, `remove` and `key` edit it. You can also edit it by hand.

## An example

```yaml
domain: gozar.example.com
tls: auto
email: you@example.com
log_requests: true
keys:
  - name: admin
    key: gz_4k2mrx7…
  - name: ci
    key: gz_q3xn5w…
services:
  - name: telegram
  - name: github
  - name: openai
  - name: weather
    upstream: https://api.weather.example
```

## Settings

| Setting | Default | Meaning |
|---|---|---|
| `domain` | none | Base domain. Each service is served at `<service>.<domain>`. Write it without `https://` or a path. |
| `tls` | `auto` with a domain, otherwise `off` | How gozar gets HTTPS certificates: `auto`, `files` or `off`. See [TLS](#tls). |
| `email` | none | Sent to Let's Encrypt for expiry notices. Optional. |
| `listen` | `:443`, or `:8080` with `tls: off` | Address for the main listener. |
| `http_listen` | `:80` with `tls: auto` | Address for the HTTP listener that answers certificate challenges and redirects to HTTPS. |
| `cert_file`, `key_file` | none | Certificate and private key in PEM format, for `tls: files`. |
| `cache_dir` | `/var/lib/gozar/certs` | Where certificates from Let's Encrypt are stored. |
| `max_body_mb` | `100` | Largest request body, in MiB. Use `-1` for no limit. Telegram bots can upload files up to 50 MB. |
| `log_requests` | `false` | Log one line per request: service, method, status, time and key name. Never the path or query, which can contain tokens. |
| `keys` | required | Access keys, each with a `name` and a `key`. See [access keys](keys.md). |
| `services` | required | Services, each with a `name` and, for one that isn't [built in](services.md), an `upstream`. |

gozar refuses a file with an unknown setting, so a typo can't be silently ignored.

## TLS

**`auto`** gets a certificate from Let's Encrypt for the domain and each service subdomain, and renews it before it expires. It needs port 80 or 443 reachable from the internet, and DNS for each name pointing at the server. Certificates are stored in `cache_dir`, so a restart doesn't request new ones.

**`files`** uses a certificate you provide, for example a wildcard certificate from your own ACME client. gozar reloads the files when they change, so a renewal needs no restart. The certificate must cover the domain and `*.<domain>`.

**`off`** serves plain HTTP. Use it on your own machine, or behind another proxy that handles HTTPS, such as Cloudflare, Caddy or nginx. See [Behind Cloudflare](getting-started.md#behind-cloudflare-or-another-tls-proxy).

## Changes while running

gozar checks the file every two seconds, and reloads it at once on `SIGHUP` (`systemctl reload gozar`). New keys and services apply to the next request. Requests in progress finish with the old settings.

If the new file has an error, gozar logs it and keeps running with the previous configuration:

```text
level=ERROR msg="configuration not reloaded; still using the previous one" error="invalid configuration: tls must be auto, off or files, not \"of\""
```

`tls`, `listen`, `http_listen`, `cert_file`, `key_file` and `cache_dir` only apply after a restart: `sudo systemctl restart gozar`.

## File permissions

The file holds your access keys. The installer makes it owned by the `gozar` user with mode `600`. When `gozar add` or `gozar key` edit it as root, the file keeps its owner, so the service can still read it.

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

It logs startup, certificates, reloads and upstream connection errors, without request paths. Set `GOZAR_LOG=debug` for more detail, including TLS handshake errors.
