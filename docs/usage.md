---
title: Use gozar from your code
description: Change one base URL to send Telegram, GitHub, OpenAI-compatible and any other HTTP API requests through your gozar, with examples in Python, Node.js, Go, PHP and the shell.
---

# Use it from your code

With gozar, you change one thing: the base URL. Requests, responses, headers, status codes, streams and uploads are passed through unchanged.

## Your base URL

Each service is reachable in two forms. In the examples, `<key>` is your access key, like `gz_4k2m…`.

| Form | URL | When to use it |
|---|---|---|
| **Subdomain** | `https://telegram.gozar.example.com/<key>` | With a domain. Cleanest, and recommended. |
| **Path** | `https://gozar.example.com/<key>/telegram` | Without a wildcard DNS record, or by IP address. |

Both work at the same time. Everything after the base URL is sent to the upstream as is:

```text
https://api.telegram.org/bot123:ABC/getMe
https://telegram.gozar.example.com/<key>/bot123:ABC/getMe
```

`gozar urls` prints the base URL of every service, and the page at `https://gozar.example.com/<key>/` shows them with code samples to copy.

### Key in a header instead

If you don't want the key in the URL, leave it out and send it in the `X-Gozar-Key` header. gozar removes the header before forwarding.

```bash
curl https://github-api.gozar.example.com/repos/golang/go -H "X-Gozar-Key: <key>"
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
    .base_url("https://telegram.gozar.example.com/<key>/bot")
    .base_file_url("https://telegram.gozar.example.com/<key>/file/bot")
    .build()
)
```

**aiogram** 3:

```python
from aiogram import Bot
from aiogram.client.session.aiohttp import AiohttpSession
from aiogram.client.telegram import TelegramAPIServer

session = AiohttpSession(api=TelegramAPIServer.from_base("https://telegram.gozar.example.com/<key>"))
bot = Bot(TOKEN, session=session)
```

**pyTelegramBotAPI** (telebot):

```python
from telebot import apihelper

apihelper.API_URL = "https://telegram.gozar.example.com/<key>/bot{0}/{1}"
apihelper.FILE_URL = "https://telegram.gozar.example.com/<key>/file/bot{0}/{1}"
```

**Telegraf** (Node.js):

```js
const bot = new Telegraf(TOKEN, {
  telegram: { apiRoot: "https://telegram.gozar.example.com/<key>" },
});
```

**grammY** (Node.js):

```js
const bot = new Bot(TOKEN, {
  client: { apiRoot: "https://telegram.gozar.example.com/<key>" },
});
```

**node-telegram-bot-api**:

```js
const bot = new TelegramBot(TOKEN, {
  polling: true,
  baseApiUrl: "https://telegram.gozar.example.com/<key>",
});
```

**Go** with go-telegram-bot-api:

```go
bot, err := tgbotapi.NewBotAPIWithAPIEndpoint(token, "https://telegram.gozar.example.com/<key>/bot%s/%s")
```

**PHP**, or anything else, with plain HTTP:

```php
$base = "https://telegram.gozar.example.com/<key>/bot" . $token;
$me = json_decode(file_get_contents("$base/getMe"), true);
```

Polling with `getUpdates` works through gozar. A webhook is different: Telegram calls *your* server, so gozar isn't involved, and your bot's server must be reachable from Telegram.

## GitHub and git

Enable `github`, plus `github-codeload` for archive downloads and `github-raw` for raw files. `gozar init` enables these by default.

Clone through gozar:

```bash
git clone https://github.gozar.example.com/<key>/golang/example.git
```

Or send every `github.com` URL on a machine through gozar, so existing clones, Go modules and build tools work unchanged:

```bash
git config --global url."https://github.gozar.example.com/<key>/".insteadOf "https://github.com/"
```

Download an archive or a raw file:

```bash
curl -LO https://github.gozar.example.com/<key>/golang/example/archive/refs/heads/master.zip
curl -O https://github-raw.gozar.example.com/<key>/golang/go/master/README.md
```

GitHub redirects archive downloads to `codeload.github.com`, and release downloads to `release-assets.githubusercontent.com`. gozar rewrites a redirect to any **enabled** service so it comes back through gozar. Enable `github-codeload` and `github-assets` to follow them. See [redirects](services.md#redirects).

The GitHub API:

```bash
curl https://github-api.gozar.example.com/<key>/repos/golang/go -H "Authorization: Bearer $GITHUB_TOKEN"
```

## OpenAI-compatible SDKs

Enable the `openai` service. Its base URL needs `/v1` at the end:

```python
from openai import OpenAI

client = OpenAI(base_url="https://openai.gozar.example.com/<key>/v1")
```

```js
import OpenAI from "openai";

const client = new OpenAI({ baseURL: "https://openai.gozar.example.com/<key>/v1" });
```

Or set it for every tool that reads the environment variable:

```bash
export OPENAI_BASE_URL="https://openai.gozar.example.com/<key>/v1"
```

Streaming responses arrive as they are generated: gozar passes each chunk on at once.

The same pattern works for other OpenAI-compatible APIs. With `groq`, use `…/<key>/openai/v1`. With `openrouter`, use `…/<key>/api/v1`.

## Anthropic

```python
from anthropic import Anthropic

client = Anthropic(base_url="https://anthropic.gozar.example.com/<key>")
```

```bash
export ANTHROPIC_BASE_URL="https://anthropic.gozar.example.com/<key>"
```

## Google Gemini

```python
from google import genai
from google.genai import types

client = genai.Client(http_options=types.HttpOptions(base_url="https://gemini.gozar.example.com/<key>"))
```

> [!WARNING]
> Some AI providers don't offer service in every country, and may close accounts that reach them from unsupported regions. gozar changes the network path of your requests, not who you are to the provider. Follow the terms of each service you use.

## Any other HTTP API

[Add it as a service](services.md#add-your-own), then replace its base URL in your code:

```bash
gozar add weather --upstream https://api.weather.example
```

```text
https://api.weather.example/v2/forecast?city=Tehran
https://weather.gozar.example.com/<key>/v2/forecast?city=Tehran
```

Most libraries take a base URL option. When one doesn't, set the URL where it builds requests, or put gozar's URL in a configuration value or environment variable your code already reads.

## Errors gozar adds

gozar passes the upstream's own errors through unchanged. It adds only these:

| Status | Body | Meaning |
|---|---|---|
| 404 | `404 page not found` | Missing or wrong key, or a service that isn't enabled. Deliberately the same as an empty server. |
| 413 | `{"error":{"type":"gozar_error",…}}` | The request body is larger than [`max_body_mb`](configuration.md). |
| 502 | `{"error":{"type":"gozar_error",…}}` | gozar couldn't reach the upstream. Run `gozar check` on the server. |
