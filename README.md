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
your code ──▶ https://telegram.gozar.example.com/<key>/bot123:ABC/getMe
                   │  your server abroad, running gozar
                   ▼
              https://api.telegram.org/bot123:ABC/getMe
```

- **One URL change.** Each service gets its own subdomain, or a path on a single domain. Every SDK that lets you set a base URL works, with no extra library.
- **One-command install.** `install.sh` installs a single binary, gets HTTPS certificates from Let's Encrypt, and starts a systemd service. Docker works too.
- **Private by default.** Every request needs an access key, and without one, gozar answers `404` as if nothing were there. It never logs paths, query strings or bodies, and it strips your IP address headers before forwarding.
- **Works with everything HTTP.** Streaming responses (AI chat streams, server-sent events), WebSockets, large file uploads and redirects all pass through.
- **Built-in usage page.** Open `https://gozar.example.com/<key>/` for your URLs and copy-ready code for each service.
- **Keys per person or app.** Give each teammate or project its own key, and revoke one without touching the others. Changes apply without a restart.
- **Small and boring.** One static Go binary, with the Go standard library plus `golang.org/x/crypto` (for Let's Encrypt) and a YAML parser.

## Install

On a fresh Linux server outside the filtered network (Ubuntu, Debian or similar, 512 MB of RAM is plenty):

1. Point a domain and a wildcard record at the server:

   | Type | Name | Value |
   |---|---|---|
   | A | `gozar.example.com` | your server's IP |
   | A | `*.gozar.example.com` | your server's IP |

2. Run the installer as root:

   ```bash
   curl -fsSL https://raw.githubusercontent.com/mtnaskari/gozar/main/install.sh | sudo bash
   ```

   It asks for your domain and the services you want, then prints your URLs.

Prefer to read before you run? Download [`install.sh`](install.sh) first, or follow the [manual install](docs/getting-started.md#install-by-hand). To use Docker, see [Docker](docs/docker.md).

## Use it

Change the base URL in your code. For a Telegram bot:

```python
from telegram.ext import Application

app = (
    Application.builder()
    .token(BOT_TOKEN)
    .base_url("https://telegram.gozar.example.com/<key>/bot")
    .base_file_url("https://telegram.gozar.example.com/<key>/file/bot")
    .build()
)
```

For anything else, swap the host and add your key:

```bash
curl https://github-api.gozar.example.com/<key>/repos/golang/go
```

`gozar urls` prints the base URL of every service you enabled. [Use it from your code](docs/usage.md) has examples for Telegram, GitHub, OpenAI-compatible SDKs, Python, Node.js, Go and PHP.

## Commands

| Command | What it does |
|---|---|
| `gozar init` | Write a new configuration with a fresh access key |
| `gozar run` | Start the proxy |
| `gozar urls` | Print your base URLs |
| `gozar services` | List the built-in services |
| `gozar add <service>` / `gozar remove <service>` | Enable or disable a service, or add your own upstream |
| `gozar key add <name>` / `key list` / `key remove <name>` | Manage access keys |
| `gozar check` | Check the configuration, DNS and that each upstream is reachable |

A running gozar picks up configuration changes within two seconds. See the [command reference](docs/cli-reference.md).

## Documentation

The [documentation site](https://mtnaskari.github.io/gozar/) covers [getting started](docs/getting-started.md), [using it from your code](docs/usage.md), [services](docs/services.md), [configuration](docs/configuration.md), [Docker](docs/docker.md), the [security model](docs/security.md) and [troubleshooting](docs/troubleshooting.md).

## Be responsible

gozar relays requests. It does not change who you are to the service you reach. You are responsible for following the terms of each service you connect to, and the laws that apply to you and to your server. Some AI providers do not offer service in every country and may close accounts that reach them from unsupported regions.

## The name

*Gozar* (گذر) is Persian for a passage, or a way through.

## Author

gozar is written and maintained by [Matin Askari](https://www.askari.pro) ([@mtnaskari](https://github.com/mtnaskari)).

## License

Copyright 2026 Matin Askari. Licensed under [Apache-2.0](LICENSE).
