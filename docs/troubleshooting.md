---
title: Troubleshooting
description: What to check when a gozar request returns 404 or 502, a domain check fails, certificates don't arrive, or you can't sign in to the panel.
---

# Troubleshooting

Start with the panel's **Activity → Failures**, and the log:

```bash
journalctl -u gozar -n 50
```

## Every request returns 404

gozar answers `404 page not found` for anything without a valid key, on purpose. Check:

- **The key** is in the URL right after the host: `https://tg.example.com/<key>/bot…`, or in the `X-Gozar-Key` header.
- **The key isn't revoked.** Revoked keys are greyed out on the proxy's page.
- **The key belongs to this proxy.** At a proxy's own domain, only that proxy's keys work. Use the right domain, or the panel's address.

## 502: could not reach the upstream service

The gozar server itself can't reach the upstream. The failure log says why:

| Reason | Usually |
|---|---|
| timed out | The service, or the path to it, is blocked or overloaded from your server's location. |
| DNS lookup failed | The service's name doesn't resolve from the server. Check the address in the proxy's settings. |
| connection refused | Nothing listens at that address, or a firewall rejects it. |
| connection reset (often filtering on the way) | Something between the server and the service cut the connection. |

If the service also blocks your server's country or provider, try a server in another location, or send the proxy through a [tunnel](tunnels.md).

| Reason, with a tunnel | Usually |
|---|---|
| the tunnel closed the connection | The tunnel server refused it: a wrong password or UUID, an expired account, or a link for another transport. Check the link with your provider. |
| the connection closed early (a tunnel that doesn't work, or filtering on the way) | The tunnel server is down, or the way to it is filtered. Try another tunnel, or add one as a fallback. |
| no working route: every tunnel of this proxy was deleted | Choose a new route in the proxy's settings. |

On the **Tunnels** page, **Check all** shows which tunnels work right now.

## 503: this proxy is turned off

Turn it back on in the proxy's settings.

## A domain check fails

The wizard says which step failed:

1. **The domain points at a server.** No DNS record yet. Add the `A` record, wait a few minutes, and check again. `dig +short <domain>` shows what the world sees.
2. **The domain reaches this server.** The record points somewhere else, or port 80 is closed. Check `ufw status` and your provider's firewall. With Cloudflare, the record must be **DNS only**.
3. **HTTPS certificate.** See below.

## Certificates don't arrive

1. The first two checks must pass.
2. **Ports 80 and 443** are open in the server's firewall and in your provider's panel.
3. **Rate limits:** Let's Encrypt limits failed attempts per hour. After fixing DNS, wait an hour if the error mentions a rate limit.

While a domain has no certificate yet, gozar serves the temporary one there, so the panel still opens with a warning.

## I can't sign in

- **Too many tries.** After a few wrong passwords, gozar makes you wait. The panel says how long.
- **Everyone has to wait after one person's mistakes.** gozar is behind another proxy, and counts every sign-in as coming from that proxy. Set [`trusted_proxies`](configuration.md#behind-another-proxy).
- **"Too many sign-ins at once."** gozar checks only a few passwords at a time. Try again in a moment.
- **The code from the authenticator app is refused.** Check the phone's clock. Each code works once: wait for the next one.
- **The super admin's password is lost.** See [forgotten super admin password](panel.md#forgotten-super-admin-password). A member asks the super admin for a new password link.
- **The panel shows 404.** It was hidden at the IP address. Open it at its domain.

## My code still can't connect

- **From inside a filtered network, your domain may be blocked or slow.** Use a domain that isn't widely known, and try another server location if needed.
- **The program refuses the certificate.** It's the temporary one: give the panel or the proxy a [domain](domains.md).
- **The library ignores your base URL.** Some Telegram libraries need both a bot URL and a file URL. See [Telegram bots](usage.md#telegram-bots).
- **A redirect leads outside gozar.** Only redirects to the upstream and the proxy's [extra hosts](services.md#redirects) come back through gozar.
- **Upload refused with 413.** Raise [`max_body_mb`](configuration.md).

## gozar won't start

```bash
journalctl -u gozar -n 30 --no-pager
```

| Message | Fix |
|---|---|
| `invalid configuration: …` | The message names the setting. Fix the file, then `sudo systemctl restart gozar`. |
| `this is a gozar 0.1 configuration…` | Run the installer again, or `sudo gozar init --force`, then set your proxies up in the panel. |
| `read master key: … permission denied` | The service can't read the key. Run the installer again, or see [install by hand](getting-started.md#install-by-hand). |
| `the master key file is not a gozar master key` | The file was changed. Restore it from your backup. |
| `cannot decrypt: wrong master key or damaged data` | The data was encrypted with another master key, or a file is damaged. Restore the matching key. |
| `another gozar is using /var/lib/gozar` | A second gozar, or `gozar reset-admin`, is running. Stop it first. |
| `listen on :443: … address already in use` | Another web server (nginx, Apache, Caddy) uses the port. Stop it, or put gozar behind it with `tls: off`. |
| `listen on :443: … permission denied` | Run gozar from the systemd unit, which grants it the right to use ports below 1024, or as root. |

## Still stuck?

Open an [issue](https://github.com/mtnaskari/gozar/issues) with the output of `gozar version` and the log lines. Remove your keys, setup code and domains from anything you paste.
