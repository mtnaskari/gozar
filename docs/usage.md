---
title: Use gozar from your code
description: Change one base URL to send Telegram, GitHub, OpenAI-compatible and any other HTTP API requests through your gozar, with examples in Python, Node.js, Go, PHP and the shell.
---

# Use it from your code

With gozar, you change one thing: the base URL. Requests, responses, headers, status codes, streams and uploads are passed through unchanged.

## Your base URL

Each proxy's page in the panel shows its base URL, with `{KEY}` where your key goes. It's one of:

| Address | Base URL | When |
|---|---|---|
| The proxy's own domain | `https://tg.example.com/<key>` | The proxy has a [domain](domains.md). Recommended. |
| The panel's domain | `https://gozar.example.com/<key>` | The panel has a domain. Any proxy's key works there. |
| The server's IP | `https://203.0.113.5/<key>` | For trying it out. Most programs refuse the temporary certificate. |

The key decides which proxy a request goes to, so one address serves every proxy. Everything after the key is sent to the upstream as is:

```text
https://api.telegram.org/bot123:ABC/getMe
https://tg.example.com/<key>/bot123:ABC/getMe
```

In the examples below, `https://tg.example.com/<key>` stands for the base URL of your Telegram proxy, and so on. `<key>` is the key you made for it, like `gz_4k2m…`.

### Key in a header instead

If you don't want the key in the URL, leave it out and send it in the `X-Gozar-Key` header. gozar removes the header before forwarding.

```bash
curl https://gh-api.example.com/repos/golang/go -H "X-Gozar-Key: <key>"
```

This is useful with SDKs that let you set default headers. With the key in the path, everything works with a URL alone, which is why it's the default.

## Telegram bots

Telegram's Bot API puts the bot token in the path, so the base URL ends just before `/bot`.

**python-telegram-bot** (version 20 and later):

```python
from telegram.ext import Application

app = (
    Application.builder()
    .token(TOKEN)
    .base_url("https://tg.example.com/<key>/bot")
    .base_file_url("https://tg.example.com/<key>/file/bot")
    .build()
)
```

**aiogram** 3:

```python
from aiogram import Bot
from aiogram.client.session.aiohttp import AiohttpSession
from aiogram.client.telegram import TelegramAPIServer

session = AiohttpSession(api=TelegramAPIServer.from_base("https://tg.example.com/<key>"))
bot = Bot(TOKEN, session=session)
```

**pyTelegramBotAPI** (telebot):

```python
from telebot import apihelper

apihelper.API_URL = "https://tg.example.com/<key>/bot{0}/{1}"
apihelper.FILE_URL = "https://tg.example.com/<key>/file/bot{0}/{1}"
```

**Telegraf** (Node.js):

```js
const bot = new Telegraf(TOKEN, {
  telegram: { apiRoot: "https://tg.example.com/<key>" },
});
```

**grammY** (Node.js):

```js
const bot = new Bot(TOKEN, {
  client: { apiRoot: "https://tg.example.com/<key>" },
});
```

**node-telegram-bot-api**:

```js
const bot = new TelegramBot(TOKEN, {
  polling: true,
  baseApiUrl: "https://tg.example.com/<key>",
});
```

**Go** with go-telegram-bot-api:

```go
bot, err := tgbotapi.NewBotAPIWithAPIEndpoint(token, "https://tg.example.com/<key>/bot%s/%s")
```

**PHP**, or anything else, with plain HTTP:

```php
$base = "https://tg.example.com/<key>/bot" . $token;
$me = json_decode(file_get_contents("$base/getMe"), true);
```

Polling with `getUpdates` works through gozar. A webhook is different: Telegram calls *your* server, so gozar isn't involved, and your bot's server must be reachable from Telegram.

## GitHub and git

Add the `github` service. Its proxy also reaches the hosts GitHub sends downloads to (`codeload.github.com`, `objects.githubusercontent.com`, `release-assets.githubusercontent.com` and `raw.githubusercontent.com`), so archive and release downloads follow their redirects through gozar.

In these examples, `https://gh.example.com/<key>` is the base URL of your `github` proxy.

Clone through gozar:

```bash
git clone https://gh.example.com/<key>/golang/example.git
```

Or send every `github.com` URL on a machine through gozar, so existing clones, Go modules and build tools work unchanged:

```bash
git config --global url."https://gh.example.com/<key>/".insteadOf "https://github.com/"
```

Download an archive, a release file, or a raw file:

```bash
curl -LO https://gh.example.com/<key>/golang/example/archive/refs/heads/master.zip
curl -O https://gh.example.com/<key>/_gozar/raw.githubusercontent.com/golang/go/master/README.md
```

GitHub redirects the archive download to `codeload.github.com`. gozar rewrites the redirect to `https://gh.example.com/<key>/_gozar/codeload.github.com/…`, so it comes back through gozar. See [redirects](services.md#redirects).

For the GitHub API, add the `github-api` service:

```bash
curl https://gh-api.example.com/<key>/repos/golang/go -H "Authorization: Bearer $GITHUB_TOKEN"
```

## OpenAI-compatible SDKs

Add the `openai` service. Its base URL needs `/v1` at the end:

```python
from openai import OpenAI

client = OpenAI(base_url="https://ai.example.com/<key>/v1")
```

```js
import OpenAI from "openai";

const client = new OpenAI({ baseURL: "https://ai.example.com/<key>/v1" });
```

Or set it for every tool that reads the environment variable:

```bash
export OPENAI_BASE_URL="https://ai.example.com/<key>/v1"
```

Streaming responses arrive as they are generated: gozar passes each chunk on at once.

The same pattern works for other OpenAI-compatible APIs. With a `groq` proxy, use `…/<key>/openai/v1`. With `openrouter`, use `…/<key>/api/v1`.

## Anthropic

```python
from anthropic import Anthropic

client = Anthropic(base_url="https://claude.example.com/<key>")
```

```bash
export ANTHROPIC_BASE_URL="https://claude.example.com/<key>"
```

## Google Gemini

```python
from google import genai
from google.genai import types

client = genai.Client(http_options=types.HttpOptions(base_url="https://gemini.example.com/<key>"))
```

> [!WARNING]
> Some AI providers don't offer service in every country, and may close accounts that reach them from unsupported regions. gozar changes the network path of your requests, not who you are to the provider. Follow the terms of each service you use.

## Any other HTTP API

In the panel, add a proxy with *Another service*: give it a name and the API's base URL, like `https://api.weather.example`. Then replace the base URL in your code:

```text
https://api.weather.example/v2/forecast?city=Tehran
https://weather.example.com/<key>/v2/forecast?city=Tehran
```

Most libraries take a base URL option. When one doesn't, set the URL where it builds requests, or put gozar's URL in a configuration value or environment variable your code already reads.

## Errors gozar adds

gozar passes the upstream's own errors through unchanged. It adds only these:

| Status | Body | Meaning |
|---|---|---|
| 404 | `404 page not found` | Missing, wrong or revoked key, or a key for another proxy on a proxy's domain. Deliberately the same as an empty server. |
| 404 | `{"error":{"type":"gozar_error",…}}` | A `/_gozar/<host>/` path for a host the proxy doesn't reach. |
| 413 | `{"error":{"type":"gozar_error",…}}` | The request body is larger than [`max_body_mb`](configuration.md). |
| 502 | `{"error":{"type":"gozar_error",…}}` | gozar couldn't reach the upstream. The panel's failure log says why. |
| 503 | `{"error":{"type":"gozar_error",…}}` | The proxy is turned off in the panel. |
