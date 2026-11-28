// Package ai writes posts for every platform on the server. The browser
// only sends the user's idea and options; prompts, provider keys, quality
// checks and limits all live here.
//
// Each platform has its own generator (linkedin.go, x.go, threads.go,
// instagram.go, reddit.go) with its own prompt versions, JSON schema and
// quality gate. engine.go runs them: generate 2-3 variants, check them,
// send failing ones back once with the exact problems, then enforce the
// hard limits so nothing over a platform limit is ever returned. The
// shared anti-AI-writing rules are in the humanize package.
package ai

import (
	"strings"
	"unicode/utf16"
)

const (
	OpenRouterURL = "https://openrouter.ai/api/v1/chat/completions"
	OpenAIURL     = "https://api.openai.com/v1/chat/completions"
)

// Platform names and character limits (UTF-16 units, as the frontend counts).
type Platform struct {
	Name  string
	Limit int
}

var Platforms = map[string]Platform{
	"linkedin":  {"LinkedIn", 3000},
	"twitter":   {"X (Twitter)", 280},
	"threads":   {"Threads", 500},
	"instagram": {"Instagram", 2200},
	"reddit":    {"Reddit", 40000},
}

// PlatformOrder is the display order.
var PlatformOrder = []string{"linkedin", "twitter", "threads", "instagram", "reddit"}

// RedditTitleLimit is Reddit's title limit.
const RedditTitleLimit = 300

// Len counts UTF-16 code units, like JavaScript's String.length.
func Len(s string) int { return len(utf16.Encode([]rune(s))) }

// Truncate cuts s to at most limit UTF-16 units, at a word boundary when
// possible, ending with an ellipsis.
func Truncate(s string, limit int) string {
	if Len(s) <= limit {
		return s
	}
	runes := []rune(s)
	out := make([]rune, 0, len(runes))
	n := 0
	for _, r := range runes {
		w := len(utf16.Encode([]rune{r}))
		if n+w > limit-1 { // room for "…"
			break
		}
		out = append(out, r)
		n += w
	}
	cut := string(out)
	if i := strings.LastIndexAny(cut, " \n"); i > len(cut)*2/3 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " \n,;:-") + "…"
}

// SplitRedditDraft splits "Title\n\nBody" into its parts.
func SplitRedditDraft(s string) (title, body string) {
	first, rest, _ := strings.Cut(strings.TrimSpace(s), "\n")
	title = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(first), "#"))
	title = strings.Trim(title, "*")
	title = strings.TrimSpace(strings.TrimPrefix(title, "Title:"))
	return title, strings.TrimSpace(rest)
}
