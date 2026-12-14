<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/banner-dark.png">
  <img alt="gozar: your own gateway to the APIs your code can't reach" src="docs/assets/banner-light.png" width="100%">
</picture>

# gozar: your own gateway to the APIs your code can't reach

[![CI](https://github.com/mtnaskari/gozar/actions/workflows/ci.yml/badge.svg)](https://github.com/mtnaskari/gozar/actions/workflows/ci.yml)

gozar is a small reverse proxy that you run on your own server abroad. Your code keeps calling Telegram, GitHub or any other HTTP API exactly as before. You only change its base URL. No VPN, no extra library and no third party in the middle.

[فارسی](README.fa.md)

## Why gozar exists

Developers in Iran, and in other places with filtering or sanctions, hit the same wall every day:

- **Blocked from inside.** `api.telegram.org` is filtered, so a Telegram bot can't run on a server in Iran.
- **Blocked from outside.** Some providers refuse requests from Iranian IP addresses with `403` errors.
- **A VPN is the wrong tool for a server.** It routes the whole machine, breaks local services, drops connections, and doesn't belong in production.

Hosted proxy services exist to fix this, but they solve it by putting a stranger in the middle:

- **Everything passes through someone else.** Your bot tokens, API keys and data go through a server you don't control, run by an operator you can't verify.
- **Shared, fragile accounts.** Access is often resold on one shared upstream account, so one ban or one blocked IP takes everyone down.
- **Opaque.** There is no source to read, no privacy policy, and sign-up happens by messaging an admin.

**The need**: a proxy that anyone can run on their own server, set up with one command, that is safe by default, and simple enough that using it means changing one URL. It has to be open source, so you can see what it does with your tokens.

gozar is that tool. You own the server, the keys and the logs, which are off by default.

## What it does

```text
your code ──▶ https://tg.example.com/<key>/bot123:ABC/getMe
                   │  your server abroad, running gozar
                   ▼
              https://api.telegram.org/bot123:ABC/getMe
```

- **One URL change.** Each proxy has a base URL. Every SDK that lets you set a base URL works, with no extra library.
- **A web panel, in English and Persian.** Add proxies from a catalog (Telegram, GitHub, OpenAI, Anthropic, Gemini and more) or any HTTP API, simple enough to use without technical knowledge.
- **Domains and HTTPS from the panel,** like Dokploy. Give the panel and each proxy a domain, and gozar checks DNS, checks the domain reaches the server, and gets a Let's Encrypt certificate, with a tick or a cross for each step.
- **Tunnels, when your server itself is filtered.** Send a proxy's requests through VLESS, VMess, Trojan, Shadowsocks, Reality, WireGuard, SOCKS or HTTP servers, in the order you choose, with automatic fallback, health checks every few minutes, and subscription links that update on their own. Built in with Xray-core: no other program, and WireGuard needs no kernel module.
- **Keys per person or app.** Each proxy can have many keys. The panel shows how many times each was used, and revokes one at once without touching the others.
- **People and access.** The first person to sign up, with a setup code from the server, is the super admin. They invite others and choose, per proxy, whether each person can only see it or also manage its keys.
- **A dashboard.** Requests per proxy, success rate, an hourly chart, and a log of failures with the reason, such as *timed out* or *connection reset*.
- **Encrypted at rest.** Everything gozar stores is sealed with a master key that only root can read. Keys, sessions and passwords are kept only as hashes. A copy of the data without the key reveals nothing.
- **Private by default.** Every request needs a key, and without one gozar answers `404` as if nothing were there. It never logs paths, query strings or bodies, and it strips your IP address headers before forwarding.
- **Works with everything HTTP.** Streaming responses (AI chat streams, server-sent events), WebSockets, large uploads and redirects all pass through.
- **One binary.** A static Go binary with few dependencies: the Go standard library, `golang.org/x/crypto`, a YAML parser, and Xray-core for tunnels.

## See it

The dashboard: every proxy's requests, success rate and failures, by the hour.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/dashboard-dark.webp">
  <img alt="The gozar dashboard: requests, success rate, failures and a chart of requests per hour" src="docs/assets/screenshots/dashboard.webp" width="1280" height="900" loading="lazy">
</picture>

**One tunnel for every service, or one for each.** Set a default route on the Tunnels page, and every proxy follows it. Give a single proxy a route of its own, so Telegram goes through one tunnel and GitHub through another.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/tunnels-dark.webp">
  <img alt="The Tunnels page: the default route for all proxies, subscriptions and tunnels with their health" src="docs/assets/screenshots/tunnels.webp" width="1280" height="1000" loading="lazy">
</picture>

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/route-own-dark.webp">
  <img alt="A proxy with a route of its own: a tunnel first, then a backup tunnel" src="docs/assets/screenshots/route-own.webp" width="1280" height="820" loading="lazy">
</picture>

**Keys per person or app,** each with its own counter, revoked in one click.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/proxy-keys-dark.webp">
  <img alt="A proxy's keys, with how many times each was used" src="docs/assets/screenshots/proxy-keys.webp" width="1280" height="860" loading="lazy">
</picture>

**On a phone, and in Persian.** The panel works on any screen, in English or Persian, light or dark.

<p>
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/phone-dashboard-dark.webp">
  <img alt="The dashboard on a phone, in Persian" src="docs/assets/screenshots/phone-dashboard.webp" width="32%" loading="lazy">
</picture>
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/phone-tunnels-dark.webp">
  <img alt="The Tunnels page on a phone, in Persian" src="docs/assets/screenshots/phone-tunnels.webp" width="32%" loading="lazy">
</picture>
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/phone-route-dark.webp">
  <img alt="A proxy's route on a phone, in Persian" src="docs/assets/screenshots/phone-route.webp" width="32%" loading="lazy">
</picture>
</p>

More in the [panel tour](docs/panel.md) and [tunnels](docs/tunnels.md).

## Install

On a fresh Linux server outside the filtered network (Ubuntu, Debian or similar; 512 MB of RAM is plenty), run the installer as root. A server inside it works too, once you add a [tunnel](docs/tunnels.md):

```bash
curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
```

It prints the panel's address and a one-time setup code:

```text
Open the panel:  https://203.0.113.5/
Setup code:      7K3M-QX9P-2WRT-HV4C
```

Open the address, check the temporary certificate's fingerprint the installer printed, and sign up with the code. Then add a proxy, make a key, and give the proxy or the panel a domain.

Prefer to read before you run? Download [`install.sh`](install.sh) first, or follow the [manual install](docs/getting-started.md#install-by-hand). To use Docker, see [Docker](docs/docker.md).

> [!NOTE]
> Coming from gozar 0.1? Its configuration and keys aren't imported. The installer moves the old file to `/etc/gozar/gozar.yaml.0.1.bak`; set your proxies up again in the panel. See [the changelog](CHANGELOG.md).

## Use it

Change the base URL in your code. For a Telegram bot:

```python
from telegram.ext import Application

app = (
    Application.builder()
    .token(BOT_TOKEN)
    .base_url("https://tg.example.com/<key>/bot")
    .base_file_url("https://tg.example.com/<key>/file/bot")
    .build()
)
```

For anything else, swap the host and add your key:

```bash
curl https://gh-api.example.com/<key>/repos/golang/go
```

Each proxy's page in the panel shows its base URL and code samples. [Use it from your code](docs/usage.md) has examples for Telegram, GitHub, OpenAI-compatible SDKs, Python, Node.js, Go and PHP.

## Commands

The panel does the daily work. The command line starts gozar and recovers it:

| Command | What it does |
|---|---|
| `gozar init` | Write a configuration and a new master key |
| `gozar run` | Start gozar and its panel |
| `gozar setup-code` | Print the code for the first sign-up |
| `gozar reset-admin` | Let the super admin choose a new password (with gozar stopped) |
| `gozar version` | Print the version |

See the [command reference](docs/cli-reference.md).

## Documentation

The [documentation site](https://mtnaskari.github.io/gozar/) covers [getting started](docs/getting-started.md), [the panel](docs/panel.md), [domains and HTTPS](docs/domains.md), [tunnels](docs/tunnels.md), [using it from your code](docs/usage.md), [services](docs/services.md), [configuration](docs/configuration.md), [Docker](docs/docker.md), the [security model](docs/security.md) and [troubleshooting](docs/troubleshooting.md).

## Be responsible

gozar relays requests. It does not change who you are to the service you reach. You are responsible for following the terms of each service you connect to, and the laws that apply to you and to your server. Some AI providers do not offer service in every country and may close accounts that reach them from unsupported regions.

## The name

*Gozar* (گذر) is Persian for a passage, or a way through.

## Author

gozar is written and maintained by [Matin Askari](https://www.askari.pro) ([@mtnaskari](https://github.com/mtnaskari)).

## License

Copyright 2026 Matin Askari. Licensed under [Apache-2.0](LICENSE).

The panel bundles the [Estedad](https://github.com/aminabedi68/Estedad) font (copyright The Estedad Project Authors), licensed under the [SIL Open Font License 1.1](internal/panel/web/assets/fonts/OFL.txt). Tunnels use [Xray-core](https://github.com/XTLS/Xray-core), unmodified, under the Mozilla Public License 2.0; see [NOTICE](NOTICE).
