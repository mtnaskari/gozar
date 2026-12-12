---
title: Troubleshooting
description: What to check when a gozar request returns 404 or 502, certificates don't arrive, or your code still can't connect.
---

# Troubleshooting

Start with `gozar check` on the server, and the log:

```bash
sudo gozar check
journalctl -u gozar -n 50
```

## Every request returns 404

gozar answers `404 page not found` for anything without a valid key, on purpose. Check:

- **The key** is in the URL right after the host: `https://telegram.gozar.example.com/<key>/bot…`. Compare it with `sudo gozar urls`.
- **The service is enabled**: `sudo gozar services`. With the path form, `https://gozar.example.com/<key>/<service>/…`, the service name must match.
- **The key wasn't removed.** `sudo gozar key list`.
- **The file was reloaded.** After editing it by hand, the log shows `configuration reloaded` or an error.

## 502: could not reach the upstream service

The gozar server itself can't reach the upstream. `gozar check` shows which one and why. Common causes:

- The server's provider or country also blocks that service. Try a server in another location.
- The service refuses your server's IP address. `gozar check` notes a `403` from the upstream.
- A firewall on the server blocks outgoing connections.

## Certificates don't arrive

The log shows `no certificate yet` with a reason. Check, in this order:

1. **DNS:** `gozar check` lists each name and the address it resolves to. Every name needs the server's address. A new wildcard record can take a few minutes to appear.
2. **Ports 80 and 443** are open in the server's firewall (`ufw status`) and in your provider's panel.
3. **Cloudflare:** the records must be **DNS only**, or set gozar to [`tls: off` behind it](getting-started.md#behind-cloudflare-or-another-tls-proxy).
4. **Rate limits:** Let's Encrypt limits failed attempts per hour. After fixing DNS, wait an hour if the log mentions a rate limit.

gozar retries on the next request to a name, so there's no need to restart.

## My code still can't connect

- **From inside a filtered network, `gozar.example.com` itself may be blocked or slow.** Use a domain that isn't widely known, and try another server location if needed.
- **The library ignores your base URL.** Some Telegram libraries need both a bot URL and a file URL. See [Telegram bots](usage.md#telegram-bots).
- **A redirect leads outside gozar.** Enable the service it redirects to. See [redirects](services.md#redirects).
- **Upload refused with 413.** Raise [`max_body_mb`](configuration.md).

## gozar won't start

```bash
journalctl -u gozar -n 30 --no-pager
```

| Message | Fix |
|---|---|
| `invalid configuration: …` | The message names the setting. Fix the file, then `sudo systemctl restart gozar`. |
| `listen on :443: … address already in use` | Another web server (nginx, Apache, Caddy) uses the port. Stop it, or put gozar behind it with `tls: off`. |
| `listen on :443: … permission denied` | Run gozar from the systemd unit, which grants it the right to use ports below 1024, or as root. |
| `load certificate: …` | With `tls: files`, the certificate or key path is wrong, or not readable by the `gozar` user. |

## Still stuck?

Open an [issue](https://github.com/mtnaskari/gozar/issues) with the output of `gozar version` and `gozar check`, and the log lines. Remove your access keys and domain from anything you paste.
