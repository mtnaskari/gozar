// Package samples writes the code samples the panel shows for a proxy.
package samples

import (
	"strings"

	"github.com/mtnaskari/gozar/internal/catalog"
)

// Sample is one titled snippet.
type Sample struct {
	Title string `json:"title"`
	Lang  string `json:"lang"`
	Code  string `json:"code"`
}

// For returns samples for a service of the given kind, reached at base (which
// already includes the access key) and normally at upstream.
func For(kind catalog.Kind, base, upstream string) []Sample {
	r := strings.NewReplacer("{B}", base, "{U}", upstream)
	var out []Sample
	for _, s := range byKind(kind) {
		s.Code = r.Replace(s.Code)
		out = append(out, s)
	}
	return out
}

func byKind(kind catalog.Kind) []Sample {
	switch kind {
	case catalog.Telegram:
		return []Sample{
			{"Test with curl", "bash", `curl {B}/bot<TOKEN>/getMe`},
			{"python-telegram-bot", "python", `app = (
    Application.builder()
    .token(TOKEN)
    .base_url("{B}/bot")
    .base_file_url("{B}/file/bot")
    .build()
)`},
			{"aiogram 3", "python", `from aiogram import Bot
from aiogram.client.session.aiohttp import AiohttpSession
from aiogram.client.telegram import TelegramAPIServer

session = AiohttpSession(api=TelegramAPIServer.from_base("{B}"))
bot = Bot(TOKEN, session=session)`},
			{"Telegraf (Node.js)", "js", `const bot = new Telegraf(TOKEN, { telegram: { apiRoot: "{B}" } });`},
			{"node-telegram-bot-api", "js", `const bot = new TelegramBot(TOKEN, { polling: true, baseApiUrl: "{B}" });`},
			{"Go (go-telegram-bot-api)", "go", `bot, err := tgbotapi.NewBotAPIWithAPIEndpoint(token, "{B}/bot%s/%s")`},
		}
	case catalog.OpenAI:
		return []Sample{
			{"Test with curl", "bash", `curl {B}/v1/models -H "Authorization: Bearer $OPENAI_API_KEY"`},
			{"Python", "python", `from openai import OpenAI

client = OpenAI(base_url="{B}/v1")`},
			{"Node.js", "js", `const client = new OpenAI({ baseURL: "{B}/v1" });`},
			{"Environment variable", "bash", `export OPENAI_BASE_URL="{B}/v1"`},
		}
	case catalog.Anthropic:
		return []Sample{
			{"Test with curl", "bash", `curl {B}/v1/models -H "x-api-key: $ANTHROPIC_API_KEY" -H "anthropic-version: 2023-06-01"`},
			{"Python", "python", `from anthropic import Anthropic

client = Anthropic(base_url="{B}")`},
			{"Node.js", "js", `const client = new Anthropic({ baseURL: "{B}" });`},
			{"Environment variable", "bash", `export ANTHROPIC_BASE_URL="{B}"`},
		}
	case catalog.Gemini:
		return []Sample{
			{"Test with curl", "bash", `curl {B}/v1beta/models -H "x-goog-api-key: $GEMINI_API_KEY"`},
			{"Python (google-genai)", "python", `from google import genai
from google.genai import types

client = genai.Client(http_options=types.HttpOptions(base_url="{B}"))`},
		}
	case catalog.Git:
		return []Sample{
			{"Clone", "bash", `git clone {B}/OWNER/REPO.git`},
			{"Send every github.com URL through gozar", "bash", `git config --global url."{B}/".insteadOf "https://github.com/"`},
		}
	default:
		return []Sample{
			{"Use it", "text", `Replace {U} with {B} in your code.`},
			{"Test with curl", "bash", `curl -i {B}/`},
		}
	}
}
