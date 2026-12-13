// Package catalog lists the services gozar knows by name, so a proxy for one
// of them needs no URL.
package catalog

import "sort"

// Kind tells the panel which code samples to show for a proxy.
type Kind string

// Kinds of service. They only affect the samples shown.
const (
	Generic   Kind = "generic"
	Telegram  Kind = "telegram"
	OpenAI    Kind = "openai" // OpenAI-compatible SDKs
	Anthropic Kind = "anthropic"
	Gemini    Kind = "gemini"
	Git       Kind = "git"
)

// Service is a built-in service.
type Service struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Upstream string `json:"upstream"`
	Kind     Kind   `json:"kind"`
	// RedirectHosts are other hosts this service redirects to, such as
	// codeload.github.com for archive downloads. Redirects to them are sent
	// back through the same proxy, with the same key.
	RedirectHosts []string `json:"redirect_hosts,omitempty"`
	En            string   `json:"en"`
	Fa            string   `json:"fa"`
}

// Services lists the built-in services by ID.
var Services = map[string]Service{
	"telegram": {"telegram", "Telegram Bot API", "https://api.telegram.org", Telegram, nil,
		"Telegram bots, including file downloads", "ربات\u200cهای تلگرام، همراه با دانلود فایل"},
	"github": {"github", "GitHub", "https://github.com", Git,
		[]string{"codeload.github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com", "raw.githubusercontent.com"},
		"git clone, archives and release downloads", "git clone، دانلود آرشیو و فایل\u200cهای release"},
	"github-api": {"github-api", "GitHub API", "https://api.github.com", Generic, nil,
		"GitHub REST and GraphQL API", "API رسمی گیت\u200cهاب (REST و GraphQL)"},
	"github-raw": {"github-raw", "GitHub raw files", "https://raw.githubusercontent.com", Generic, nil,
		"Raw files from GitHub repositories", "فایل\u200cهای خام مخزن\u200cهای گیت\u200cهاب"},
	"openai": {"openai", "OpenAI", "https://api.openai.com", OpenAI, nil,
		"OpenAI API", "API شرکت OpenAI"},
	"anthropic": {"anthropic", "Anthropic", "https://api.anthropic.com", Anthropic, nil,
		"Anthropic API (Claude)", "API شرکت Anthropic (Claude)"},
	"gemini": {"gemini", "Google Gemini", "https://generativelanguage.googleapis.com", Gemini, nil,
		"Google Gemini API", "API جمنای گوگل"},
	"groq": {"groq", "Groq", "https://api.groq.com", Generic, nil,
		"Groq API (OpenAI-compatible under /openai/v1)", "API گروک (سازگار با OpenAI در /openai/v1)"},
	"mistral": {"mistral", "Mistral AI", "https://api.mistral.ai", Generic, nil,
		"Mistral AI API", "API شرکت Mistral"},
	"openrouter": {"openrouter", "OpenRouter", "https://openrouter.ai", Generic, nil,
		"OpenRouter API (OpenAI-compatible under /api/v1)", "API اوپن\u200cروتر (سازگار با OpenAI در /api/v1)"},
	"huggingface": {"huggingface", "Hugging Face", "https://huggingface.co", Generic,
		[]string{"cdn-lfs.huggingface.co", "cdn-lfs-us-1.huggingface.co", "cas-bridge.xethub.hf.co"},
		"Hugging Face Hub, including model downloads", "هاب Hugging Face، همراه با دانلود مدل\u200cها"},
	"discord": {"discord", "Discord", "https://discord.com", Generic, nil,
		"Discord HTTP API and webhooks", "API و وب\u200cهوک\u200cهای دیسکورد"},
	"slack": {"slack", "Slack", "https://slack.com", Generic, nil,
		"Slack Web API and webhooks", "API و وب\u200cهوک\u200cهای اسلک"},
	"notion": {"notion", "Notion", "https://api.notion.com", Generic, nil,
		"Notion API", "API نوشن"},
	"stripe": {"stripe", "Stripe", "https://api.stripe.com", Generic, nil,
		"Stripe API", "API استرایپ"},
}

// List returns the built-in services, Telegram and GitHub first, then by ID.
func List() []Service {
	out := make([]Service, 0, len(Services))
	for _, s := range Services {
		out = append(out, s)
	}
	rank := map[string]int{"telegram": 0, "github": 1, "github-api": 2, "openai": 3, "anthropic": 4, "gemini": 5}
	sort.Slice(out, func(i, j int) bool {
		ri, iok := rank[out[i].ID]
		rj, jok := rank[out[j].ID]
		switch {
		case iok && jok:
			return ri < rj
		case iok != jok:
			return iok
		default:
			return out[i].ID < out[j].ID
		}
	})
	return out
}
