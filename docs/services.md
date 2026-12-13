---
title: Services
description: The services built into gozar's panel, how to add any HTTP API of your own as a proxy, and how gozar follows redirects to a proxy's extra hosts.
---

# Services

Each proxy in gozar forwards to one upstream base URL. The panel has a catalog of common services, so you add one with a click, and you can add any other HTTP API by its address.

## Built-in services

| Name | Upstream | For |
|---|---|---|
| `telegram` | `https://api.telegram.org` | Telegram Bot API, including file downloads |
| `github` | `https://github.com` | `git clone`, archives and release downloads |
| `github-api` | `https://api.github.com` | GitHub REST and GraphQL API |
| `github-raw` | `https://raw.githubusercontent.com` | Raw files from repositories |
| `openai` | `https://api.openai.com` | OpenAI API |
| `anthropic` | `https://api.anthropic.com` | Anthropic API (Claude) |
| `gemini` | `https://generativelanguage.googleapis.com` | Google Gemini API |
| `groq` | `https://api.groq.com` | Groq API (OpenAI-compatible under `/openai/v1`) |
| `mistral` | `https://api.mistral.ai` | Mistral AI API |
| `openrouter` | `https://openrouter.ai` | OpenRouter API (OpenAI-compatible under `/api/v1`) |
| `huggingface` | `https://huggingface.co` | Hugging Face Hub, including model downloads |
| `discord` | `https://discord.com` | Discord HTTP API and webhooks |
| `slack` | `https://slack.com` | Slack Web API and webhooks |
| `notion` | `https://api.notion.com` | Notion API |
| `stripe` | `https://api.stripe.com` | Stripe API |

A proxy made from the catalog is named after the service, like `telegram`. The panel shows code samples for Telegram, GitHub, OpenAI, Anthropic and Gemini proxies.

## Add your own

In **Proxies → Add a proxy**, choose *Another service* and give:

- **Name:** 1 to 32 lowercase English letters, digits or dashes, like `weather`.
- **Service address:** a plain base URL with `https://` (or `http://`), a host, and optionally a path. No query string or credentials.

When the upstream has a path, it's prefixed to every request. With `https://partner.example.com/api/v3`, a request to `…/<key>/users` goes to `https://partner.example.com/api/v3/users`.

Proxy names must be unique. To have two proxies for the same service, for example one per team, add the second with *Another service* and the same address.

## Redirects

Some services send downloads to other hosts. Built-in services that do have **extra hosts**, listed on the proxy's page:

| Service | Extra hosts |
|---|---|
| `github` | `codeload.github.com`, `objects.githubusercontent.com`, `release-assets.githubusercontent.com`, `raw.githubusercontent.com` |
| `huggingface` | `cdn-lfs.huggingface.co`, `cdn-lfs-us-1.huggingface.co`, `cas-bridge.xethub.hf.co` |

A proxy reaches its extra hosts through the path `/<key>/_gozar/<host>/…`. When the upstream redirects to its own host or to one of its extra hosts, gozar rewrites the `Location` header so the client follows it through gozar too, with the same key:

```text
GET  https://gh.example.com/<key>/golang/example/archive/refs/heads/master.zip
302  Location: https://gh.example.com/<key>/_gozar/codeload.github.com/golang/example/zip/refs/heads/master
200  the .zip file
```

A redirect anywhere else is passed on unchanged. A `/_gozar/` path to a host the proxy doesn't list gets `404`.

## What isn't rewritten

gozar changes only the request URL, a few headers, and redirect locations. It doesn't rewrite response bodies. When an API returns links to *other* hosts inside JSON or HTML, the client follows those directly. Package registries such as npm and PyPI work this way, so they aren't in the catalog.
