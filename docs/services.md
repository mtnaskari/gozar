---
title: Services
description: The services built into gozar, how to enable them, how to add any HTTP API of your own, and how gozar follows redirects between services.
---

# Services

A service is a name and an upstream base URL. The name becomes its subdomain, `<name>.gozar.example.com`, and its path, `gozar.example.com/<key>/<name>`.

## Built-in services

Enable these by name alone, with `gozar add <name>`:

| Name | Upstream | For |
|---|---|---|
| `telegram` | `https://api.telegram.org` | Telegram Bot API, including file downloads |
| `github` | `https://github.com` | `git clone`, `git pull` and archive downloads |
| `github-api` | `https://api.github.com` | GitHub REST and GraphQL API |
| `github-raw` | `https://raw.githubusercontent.com` | Raw files from repositories |
| `github-codeload` | `https://codeload.github.com` | Archive downloads (`.zip`, `.tar.gz`) |
| `github-assets` | `https://release-assets.githubusercontent.com` | Release downloads |
| `github-objects` | `https://objects.githubusercontent.com` | Release and LFS downloads (older host) |
| `openai` | `https://api.openai.com` | OpenAI API |
| `anthropic` | `https://api.anthropic.com` | Anthropic API |
| `gemini` | `https://generativelanguage.googleapis.com` | Google Gemini API |
| `groq` | `https://api.groq.com` | Groq API |
| `mistral` | `https://api.mistral.ai` | Mistral AI API |
| `openrouter` | `https://openrouter.ai` | OpenRouter API |
| `huggingface` | `https://huggingface.co` | Hugging Face Hub |
| `discord` | `https://discord.com` | Discord HTTP API and webhooks |
| `slack` | `https://slack.com` | Slack Web API and webhooks |
| `notion` | `https://api.notion.com` | Notion API |
| `stripe` | `https://api.stripe.com` | Stripe API |

`gozar services` prints this list and marks the ones you've enabled. `gozar init` enables `telegram`, `github`, `github-api`, `github-raw` and `github-codeload` unless you pass `--services`.

```bash
gozar add openai
gozar remove github-raw
```

A running gozar applies the change within two seconds. With automatic HTTPS, it gets a certificate for the new subdomain on its first request.

## Add your own

Any HTTP or HTTPS API works. Give it a name and its base URL:

```bash
gozar add weather --upstream https://api.weather.example
gozar add internal --upstream https://partner.example.com/api/v3
```

- **Name:** 1 to 32 lowercase letters, digits or dashes, because it becomes a DNS label.
- **Upstream:** a plain base URL with `https://` (or `http://`), a host, and optionally a path. No query string or credentials.

When the upstream has a path, it's prefixed to every request. With the second example above, a request to `internal.gozar.example.com/<key>/users` goes to `partner.example.com/api/v3/users`.

You can also point a built-in name at a different upstream, by setting `upstream` for it in the [configuration](configuration.md).

## Redirects

When an upstream redirects to a URL on any **enabled** service, gozar rewrites the `Location` header so the client follows it through gozar too. The key and URL form the client used are kept.

A GitHub archive download shows why this matters:

```text
GET  https://github.gozar.example.com/<key>/golang/example/archive/refs/heads/master.zip
302  Location: https://github-codeload.gozar.example.com/<key>/golang/example/zip/refs/heads/master
200  the .zip file
```

Without `github-codeload` enabled, the redirect would point at `codeload.github.com` itself, which the client might not reach.

A redirect to a site that isn't an enabled service is passed on unchanged.

## What isn't rewritten

gozar changes only the request URL, a few headers, and redirect locations. It doesn't rewrite response bodies. When an API returns links to *other* hosts inside JSON or HTML, the client follows those directly. Package registries such as npm and PyPI work this way, so they aren't in the built-in list.
