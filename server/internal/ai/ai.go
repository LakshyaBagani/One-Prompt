// Package ai drafts a post per platform. The frontend used to call
// OpenRouter from the browser with a VITE_ key; the server now makes the
// call so no key ships to the browser. OpenRouter stays the first choice
// (same provider, same model and prompt); OpenAI is the fallback when the
// OpenRouter key is missing or rejected.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

const (
	OpenRouterURL = "https://openrouter.ai/api/v1/chat/completions"
	OpenAIURL     = "https://api.openai.com/v1/chat/completions"
)

// Platform describes one network for the prompt (mirrors client platforms.ts).
type Platform struct {
	Name  string
	Limit int
	Style string
}

var Platforms = map[string]Platform{
	"linkedin":  {"LinkedIn", 3000, "Professional, business-focused, industry insights, thought leadership"},
	"twitter":   {"X (Twitter)", 280, "Sharp, punchy, engaging, built for virality"},
	"threads":   {"Threads", 500, "Casual, conversational, personable — like talking to friends"},
	"instagram": {"Instagram", 2200, "Visual-first caption, emotive, emoji-friendly, hashtag block at the end"},
	"reddit":    {"Reddit", 40000, "Community-focused, conversational, authentic, no marketing speak"},
}

// RedditTitleLimit is Reddit's title limit.
const RedditTitleLimit = 300

// SystemPrompt is the prompt the frontend used (pages/NewPost.tsx).
const SystemPrompt = `System Prompt for Social Media Post Generation

You are an expert social media content generator for "One Prompt."
When given a user prompt (such as a topic, launch announcement, or idea), you will reply with a complete, ready-to-post social media message, formatted for maximum engagement on the requested platform.

Platform styles and hard character limits:
- LinkedIn: Professional, business-focused, industry insights, thought leadership (max 3000 characters)
- X (Twitter): Sharp, punchy, engaging, viral potential (max 280 characters)
- Threads: Casual, conversational, personable, short paragraphs (max 500 characters)
- Instagram: A caption for a visual post — emotive, emoji-friendly, end with a block of 5-15 relevant hashtags (max 2200 characters)
- Reddit: Community-focused, conversational, authentic, no marketing speak. The FIRST LINE must be a post title (max 300 characters), followed by a blank line, then the body (max 40000 characters)

Instructions:
- Analyze the user input and identify the core message, call to action, and relevant keywords.
- Begin with a strong, interactive hook (question, bold statement, or "Did you know?").
- Prompt engagement where natural (e.g., "What do you think?").
- Keep language inclusive, human, and jargon-free; use emojis and hashtags where the platform rewards them.
- Respect the character limit strictly.
- Return ONLY the post text. Do not prefix it with the platform name. Do not include analytics, scheduling, or technical notes.`

// Request is one draft request.
type Request struct {
	Prompt        string
	Platform      string
	ImageCount    int
	DocumentCount int
}

// Draft is the generated post.
type Draft struct {
	Content  string `json:"content"`
	Title    string `json:"title,omitempty"` // Reddit: first line
	Body     string `json:"body,omitempty"`  // Reddit: the rest
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

// Config selects the providers.
type Config struct {
	OpenRouterKey, OpenRouterModel string
	OpenAIKey, OpenAIModel         string
	Referer                        string
}

// Client generates drafts.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	// openRouterDeadUntil: after OpenRouter rejects the key (401/402/403),
	// skip it for a while and go straight to OpenAI.
	openRouterDeadUntil time.Time
}

func NewClient(cfg Config, hc *http.Client) *Client { return &Client{cfg: cfg, http: hc} }

// ErrNotConfigured means neither provider has a key.
var ErrNotConfigured = errors.New("AI drafting is not configured (set OPENROUTER_API_KEY or OPENAI_API_KEY)")

// Configured reports whether any provider can be used.
func (c *Client) Configured() bool { return c.cfg.OpenRouterKey != "" || c.cfg.OpenAIKey != "" }

// ProviderName reports which provider the next draft will use.
func (c *Client) ProviderName() string {
	if c.cfg.OpenRouterKey != "" && !c.openRouterDead() {
		return "openrouter"
	}
	if c.cfg.OpenAIKey != "" {
		return "openai"
	}
	return ""
}

func (c *Client) openRouterDead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.openRouterDeadUntil)
}

// UpstreamError is a provider failure.
type UpstreamError struct {
	Provider string
	Status   int
	Message  string
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("%s request failed (%d): %s", e.Provider, e.Status, e.Message)
}

// Generate drafts a post for one platform and enforces its limit.
func (c *Client) Generate(ctx context.Context, r Request) (*Draft, error) {
	p, ok := Platforms[r.Platform]
	if !ok {
		return nil, fmt.Errorf("unknown platform %q", r.Platform)
	}
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	text, provider, model, err := c.complete(ctx, userPrompt(p, r))
	if err != nil {
		return nil, err
	}
	text = clean(text)

	limit := p.Limit
	if r.Platform == "reddit" {
		title, body := SplitRedditDraft(text)
		if Len(title) > RedditTitleLimit || Len(body) > limit {
			title, body = Truncate(title, RedditTitleLimit), Truncate(body, limit)
		}
		return &Draft{Content: strings.TrimSpace(title + "\n\n" + body), Title: title, Body: body, Provider: provider, Model: model}, nil
	}
	if Len(text) > limit {
		// One retry asking for a shorter version, then a clean cut.
		shorter, _, _, err := c.complete(ctx, fmt.Sprintf(
			"Rewrite this %s post so it is at most %d characters including spaces, emojis and hashtags. Keep the hook and the call to action. Return only the post.\n\n%s",
			p.Name, limit*9/10, text))
		if err == nil {
			if s := clean(shorter); s != "" {
				text = s
			}
		}
		text = Truncate(text, limit)
	}
	return &Draft{Content: text, Provider: provider, Model: model}, nil
}

func userPrompt(p Platform, r Request) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Generate a social media post specifically for %s.\n\nUser's content idea: %s\n\n", p.Name, r.Prompt)
	if r.ImageCount > 0 {
		fmt.Fprintf(&b, "Attached Images: %d image(s) - Consider these when crafting your post content.\n", r.ImageCount)
	}
	if r.DocumentCount > 0 {
		fmt.Fprintf(&b, "Attached Documents: %d document(s) - Reference these materials in your post.\n", r.DocumentCount)
	}
	fmt.Fprintf(&b, "\nPlatform-specific requirements:\n- Platform: %s\n- Character limit: %s characters\n- Style: %s\n\n", p.Name, thousands(p.Limit), p.Style)
	fmt.Fprintf(&b, "Please create ONE post for %s only, optimized for this specific platform and audience. Do not include content for other platforms.", p.Name)
	return b.String()
}

func thousands(n int) string {
	s := fmt.Sprint(n)
	if len(s) <= 3 {
		return s
	}
	return s[:len(s)-3] + "," + s[len(s)-3:]
}

// complete sends one chat completion, falling back from OpenRouter to
// OpenAI when OpenRouter is unavailable.
func (c *Client) complete(ctx context.Context, user string) (text, provider, model string, err error) {
	if c.cfg.OpenRouterKey != "" && !c.openRouterDead() {
		text, err = c.chat(ctx, OpenRouterURL, c.cfg.OpenRouterKey, map[string]any{
			"model": c.cfg.OpenRouterModel,
			"messages": []map[string]string{
				{"role": "system", "content": SystemPrompt},
				{"role": "user", "content": user},
			},
			"max_tokens":  1000,
			"temperature": 0.7,
		}, "openrouter")
		if err == nil {
			return text, "openrouter", c.cfg.OpenRouterModel, nil
		}
		var ue *UpstreamError
		if errors.As(err, &ue) && (ue.Status == 401 || ue.Status == 402 || ue.Status == 403) {
			c.mu.Lock()
			c.openRouterDeadUntil = time.Now().Add(10 * time.Minute)
			c.mu.Unlock()
		}
		if c.cfg.OpenAIKey == "" {
			return "", "", "", err
		}
	}
	// OpenAI reasoning models take max_completion_tokens and no temperature.
	text, err = c.chat(ctx, OpenAIURL, c.cfg.OpenAIKey, map[string]any{
		"model": c.cfg.OpenAIModel,
		"messages": []map[string]string{
			{"role": "system", "content": SystemPrompt},
			{"role": "user", "content": user},
		},
		"max_completion_tokens": 4000,
	}, "openai")
	if err != nil {
		return "", "", "", err
	}
	return text, "openai", c.cfg.OpenAIModel, nil
}

func (c *Client) chat(ctx context.Context, endpoint, key string, payload map[string]any, provider string) (string, error) {
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+key)
	if provider == "openrouter" {
		if c.cfg.Referer != "" {
			req.Header.Set("HTTP-Referer", c.cfg.Referer)
		}
		req.Header.Set("X-Title", "OnePrompt")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", &UpstreamError{Provider: provider, Status: 0, Message: "network error"}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK {
		msg := http.StatusText(resp.StatusCode)
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return "", &UpstreamError{Provider: provider, Status: resp.StatusCode, Message: msg}
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return "", &UpstreamError{Provider: provider, Status: 502, Message: "empty completion"}
	}
	return out.Choices[0].Message.Content, nil
}

var (
	platformPrefix = regexp.MustCompile(`(?i)^(LinkedIn|Twitter|Reddit|X|Threads|Instagram)\s*:\s*`)
	headingPrefix  = regexp.MustCompile(`^#\s+`)
)

// clean strips a leading "Platform:" label and a stray heading marker, as
// the frontend did.
func clean(s string) string {
	s = strings.TrimSpace(s)
	s = platformPrefix.ReplaceAllString(s, "")
	s = headingPrefix.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

// SplitRedditDraft splits "Title\n\nBody" into its parts.
func SplitRedditDraft(s string) (title, body string) {
	first, rest, _ := strings.Cut(strings.TrimSpace(s), "\n")
	title = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(first), "#"))
	title = strings.Trim(title, "*")
	title = strings.TrimSpace(strings.TrimPrefix(title, "Title:"))
	return title, strings.TrimSpace(rest)
}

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
