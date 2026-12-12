package config

import "sort"

// Kind tells the usage page which code samples to show for a service.
type Kind string

// Kinds of service. They only affect the samples on the usage page.
const (
	KindGeneric   Kind = "generic"
	KindTelegram  Kind = "telegram"
	KindOpenAI    Kind = "openai" // OpenAI-compatible SDKs
	KindAnthropic Kind = "anthropic"
	KindGemini    Kind = "gemini"
	KindGit       Kind = "git"
)

// Known is a built-in service that can be enabled by name alone.
type Known struct {
	Name        string
	Upstream    string
	Description string
	Kind        Kind
}

// Catalog lists the built-in services by name.
var Catalog = map[string]Known{
	"telegram":        {"telegram", "https://api.telegram.org", "Telegram Bot API, including file downloads", KindTelegram},
	"github":          {"github", "https://github.com", "github.com: git clone, git pull and archive downloads", KindGit},
	"github-api":      {"github-api", "https://api.github.com", "GitHub REST and GraphQL API", KindGeneric},
	"github-raw":      {"github-raw", "https://raw.githubusercontent.com", "Raw files from GitHub repositories", KindGeneric},
	"github-codeload": {"github-codeload", "https://codeload.github.com", "GitHub archive downloads (.zip and .tar.gz)", KindGeneric},
	"github-objects":  {"github-objects", "https://objects.githubusercontent.com", "GitHub release and LFS downloads (older host)", KindGeneric},
	"github-assets":   {"github-assets", "https://release-assets.githubusercontent.com", "GitHub release downloads", KindGeneric},
	"openai":          {"openai", "https://api.openai.com", "OpenAI API", KindOpenAI},
	"anthropic":       {"anthropic", "https://api.anthropic.com", "Anthropic API", KindAnthropic},
	"gemini":          {"gemini", "https://generativelanguage.googleapis.com", "Google Gemini API", KindGemini},
	"groq":            {"groq", "https://api.groq.com", "Groq API (OpenAI-compatible under /openai/v1)", KindGeneric},
	"mistral":         {"mistral", "https://api.mistral.ai", "Mistral AI API", KindGeneric},
	"openrouter":      {"openrouter", "https://openrouter.ai", "OpenRouter API (OpenAI-compatible under /api/v1)", KindGeneric},
	"huggingface":     {"huggingface", "https://huggingface.co", "Hugging Face Hub", KindGeneric},
	"discord":         {"discord", "https://discord.com", "Discord HTTP API and webhooks", KindGeneric},
	"slack":           {"slack", "https://slack.com", "Slack Web API and webhooks", KindGeneric},
	"notion":          {"notion", "https://api.notion.com", "Notion API", KindGeneric},
	"stripe":          {"stripe", "https://api.stripe.com", "Stripe API", KindGeneric},
}

// CatalogNames returns the built-in service names in alphabetical order.
func CatalogNames() []string {
	names := make([]string, 0, len(Catalog))
	for name := range Catalog {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// DefaultServices are enabled by gozar init when no list is given.
var DefaultServices = []string{"telegram", "github", "github-api", "github-raw", "github-codeload"}
