package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Model completes one chat call. *Client is the real implementation;
// tests and the benchmark substitute their own.
type Model interface {
	Complete(ctx context.Context, c Call) (*Completion, error)
}

// Streamer is a Model that can stream: onDelta receives the whole reply
// so far each time more of it arrives.
type Streamer interface {
	CompleteStream(ctx context.Context, c Call, onDelta func(soFar string)) (*Completion, error)
}

// Call is one chat completion request.
type Call struct {
	System string
	User   string
	// SchemaName and Schema request structured output (strict JSON
	// schema). A nil Schema asks for plain text.
	SchemaName string
	Schema     map[string]any
	MaxTokens  int
	// Model, ReasoningEffort and ServiceTier override the client's
	// defaults for this call (used by the benchmark).
	Model           string
	ReasoningEffort string
	ServiceTier     string
	// Purpose labels the call in logs and usage ("generate", "fix").
	Purpose string
}

// Usage is token accounting for one or more calls.
type Usage struct {
	Calls            int `json:"calls"`
	PromptTokens     int `json:"promptTokens"`
	CachedTokens     int `json:"cachedTokens"`
	CompletionTokens int `json:"completionTokens"`
	ReasoningTokens  int `json:"reasoningTokens"`
}

// Add accumulates o into u.
func (u *Usage) Add(o Usage) {
	u.Calls += o.Calls
	u.PromptTokens += o.PromptTokens
	u.CachedTokens += o.CachedTokens
	u.CompletionTokens += o.CompletionTokens
	u.ReasoningTokens += o.ReasoningTokens
}

// Completion is a successful call.
type Completion struct {
	Text     string
	Provider string
	Model    string
	Usage    Usage
	Attempts int
	Latency  time.Duration
}

// Config selects the providers and the call policy.
type Config struct {
	OpenRouterKey, OpenRouterModel string
	OpenAIKey, OpenAIModel         string
	Referer                        string
	// ReasoningEffort is sent to OpenAI reasoning models ("low",
	// "medium", ...); empty leaves the model default.
	ReasoningEffort string
	// Timeout bounds one attempt (default 60s). The caller's context
	// bounds the whole call including retries.
	Timeout time.Duration
	// MaxRetries is how many times a retryable failure (network, 408,
	// 409, 429, 5xx, empty completion) is retried (default 2).
	MaxRetries int
	// Backoff is the first retry delay, doubled each time with jitter
	// (default 500ms). Retry-After is honoured up to 10s.
	Backoff time.Duration
}

// Client calls OpenRouter (when its key is set) or OpenAI.
type Client struct {
	cfg  Config
	http *http.Client
	mu   sync.Mutex
	// openRouterDeadUntil: after OpenRouter rejects the key (401/402/403),
	// skip it for a while and go straight to OpenAI.
	openRouterDeadUntil time.Time
	sleep               func(context.Context, time.Duration) error
}

// NewClient returns a client using hc for every provider call.
func NewClient(cfg Config, hc *http.Client) *Client {
	if cfg.Timeout <= 0 {
		cfg.Timeout = 60 * time.Second
	}
	if cfg.MaxRetries < 0 {
		cfg.MaxRetries = 0
	} else if cfg.MaxRetries == 0 {
		cfg.MaxRetries = 2
	}
	if cfg.Backoff <= 0 {
		cfg.Backoff = 500 * time.Millisecond
	}
	return &Client{cfg: cfg, http: hc, sleep: sleepCtx}
}

// ErrNotConfigured means neither provider has a key.
var ErrNotConfigured = errors.New("AI drafting is not configured (set OPENROUTER_API_KEY or OPENAI_API_KEY)")

// Configured reports whether any provider can be used.
func (c *Client) Configured() bool { return c.cfg.OpenRouterKey != "" || c.cfg.OpenAIKey != "" }

// ProviderName reports which provider the next call will use.
func (c *Client) ProviderName() string {
	if c.cfg.OpenRouterKey != "" && !c.openRouterDead() {
		return "openrouter"
	}
	if c.cfg.OpenAIKey != "" {
		return "openai"
	}
	return ""
}

// DefaultModel is the model the next call will use.
func (c *Client) DefaultModel() string {
	if c.ProviderName() == "openrouter" {
		return c.cfg.OpenRouterModel
	}
	return c.cfg.OpenAIModel
}

func (c *Client) openRouterDead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.openRouterDeadUntil)
}

// UpstreamError is a provider failure.
type UpstreamError struct {
	Provider   string
	Status     int
	Message    string
	RetryAfter time.Duration
}

func (e *UpstreamError) Error() string {
	return fmt.Sprintf("%s request failed (%d): %s", e.Provider, e.Status, e.Message)
}

// Retryable reports whether trying again may succeed.
func (e *UpstreamError) Retryable() bool {
	if e.Status == 429 && strings.Contains(strings.ToLower(e.Message), "quota") {
		return false // insufficient_quota does not clear by waiting
	}
	switch e.Status {
	case 0, 408, 409, 425, 429, 500, 502, 503, 504:
		return true
	}
	return false
}

// Complete sends one call, retrying temporary failures with backoff and
// falling back from OpenRouter to OpenAI when OpenRouter is unavailable.
func (c *Client) Complete(ctx context.Context, call Call) (*Completion, error) {
	return c.CompleteStream(ctx, call, nil)
}

// CompleteStream is Complete with streaming: onDelta (when not nil) gets
// the reply so far as it is generated. A retry starts the reply again, so
// onDelta always receives the full text, never a fragment.
func (c *Client) CompleteStream(ctx context.Context, call Call, onDelta func(string)) (*Completion, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	start := time.Now()
	if c.cfg.OpenRouterKey != "" && !c.openRouterDead() && call.Model == "" {
		comp, err := c.withRetries(ctx, call, "openrouter", onDelta)
		if err == nil {
			comp.Latency = time.Since(start)
			return comp, nil
		}
		var ue *UpstreamError
		if errors.As(err, &ue) && (ue.Status == 401 || ue.Status == 402 || ue.Status == 403) {
			c.mu.Lock()
			c.openRouterDeadUntil = time.Now().Add(10 * time.Minute)
			c.mu.Unlock()
		}
		if c.cfg.OpenAIKey == "" || ctx.Err() != nil {
			return nil, err
		}
	}
	if c.cfg.OpenAIKey == "" {
		return nil, ErrNotConfigured
	}
	comp, err := c.withRetries(ctx, call, "openai", onDelta)
	if err != nil {
		return nil, err
	}
	comp.Latency = time.Since(start)
	return comp, nil
}

func (c *Client) withRetries(ctx context.Context, call Call, provider string, onDelta func(string)) (*Completion, error) {
	var lastErr error
	schemaOK := true
	for attempt := 0; attempt <= c.cfg.MaxRetries; attempt++ {
		comp, err := c.once(ctx, call, provider, schemaOK, onDelta)
		if err == nil {
			comp.Attempts = attempt + 1
			return comp, nil
		}
		lastErr = err
		var ue *UpstreamError
		if !errors.As(err, &ue) {
			return nil, err
		}
		// A provider or model without structured outputs: ask for JSON in
		// the prompt instead and parse it leniently.
		if ue.Status == 400 && schemaOK && call.Schema != nil && mentionsSchema(ue.Message) {
			schemaOK = false
			attempt--
			continue
		}
		if !ue.Retryable() || attempt == c.cfg.MaxRetries {
			break
		}
		delay := c.cfg.Backoff << attempt
		delay += time.Duration(rand.Int64N(int64(delay)/2 + 1))
		if ue.RetryAfter > 0 {
			delay = min(ue.RetryAfter, 10*time.Second)
		}
		if err := c.sleep(ctx, delay); err != nil {
			return nil, lastErr
		}
	}
	return nil, lastErr
}

func mentionsSchema(msg string) bool {
	m := strings.ToLower(msg)
	return strings.Contains(m, "response_format") || strings.Contains(m, "json_schema") || strings.Contains(m, "structured")
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) once(ctx context.Context, call Call, provider string, schemaOK bool, onDelta func(string)) (*Completion, error) {
	ctx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	system := call.System
	if call.Schema != nil && !schemaOK {
		s, _ := json.Marshal(call.Schema)
		system += "\n\nReply with only one JSON object (no code fences) matching this JSON schema:\n" + string(s)
	}
	msgs := []map[string]string{{"role": "system", "content": system}, {"role": "user", "content": call.User}}
	maxTokens := call.MaxTokens
	if maxTokens == 0 {
		maxTokens = 6000
	}
	var endpoint, key, model string
	payload := map[string]any{"messages": msgs}
	switch provider {
	case "openrouter":
		endpoint, key, model = OpenRouterURL, c.cfg.OpenRouterKey, c.cfg.OpenRouterModel
		payload["max_tokens"] = maxTokens
		payload["temperature"] = 0.7
	default:
		endpoint, key, model = OpenAIURL, c.cfg.OpenAIKey, c.cfg.OpenAIModel
		// OpenAI reasoning models take max_completion_tokens and no temperature.
		payload["max_completion_tokens"] = maxTokens
		effort := c.cfg.ReasoningEffort
		if call.ReasoningEffort != "" {
			effort = call.ReasoningEffort
		}
		if effort != "" {
			payload["reasoning_effort"] = effort
		}
		if call.ServiceTier != "" {
			payload["service_tier"] = call.ServiceTier
		}
	}
	if call.Model != "" {
		model = call.Model
	}
	payload["model"] = model
	if onDelta != nil {
		payload["stream"] = true
		payload["stream_options"] = map[string]any{"include_usage": true}
	}
	if call.Schema != nil && schemaOK {
		name := call.SchemaName
		if name == "" {
			name = "result"
		}
		payload["response_format"] = map[string]any{
			"type":        "json_schema",
			"json_schema": map[string]any{"name": name, "strict": true, "schema": call.Schema},
		}
	}

	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return nil, err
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
		msg := "network error"
		if errors.Is(err, context.DeadlineExceeded) {
			msg = "timed out"
		}
		return nil, &UpstreamError{Provider: provider, Status: 0, Message: msg}
	}
	defer resp.Body.Close()
	if onDelta != nil && resp.StatusCode == http.StatusOK {
		return readStream(resp.Body, provider, model, onDelta)
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens        int `json:"prompt_tokens"`
			CompletionTokens    int `json:"completion_tokens"`
			PromptTokensDetails struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionTokensDetails struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
		} `json:"usage"`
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
		ue := &UpstreamError{Provider: provider, Status: resp.StatusCode, Message: msg}
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			ue.RetryAfter = time.Duration(s) * time.Second
		}
		return nil, ue
	}
	usage := Usage{
		Calls: 1, PromptTokens: out.Usage.PromptTokens, CachedTokens: out.Usage.PromptTokensDetails.CachedTokens,
		CompletionTokens: out.Usage.CompletionTokens, ReasoningTokens: out.Usage.CompletionTokensDetails.ReasoningTokens,
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		msg := "empty completion"
		if len(out.Choices) > 0 && out.Choices[0].Message.Refusal != "" {
			return nil, &UpstreamError{Provider: provider, Status: 422, Message: "the model refused: " + out.Choices[0].Message.Refusal}
		}
		if len(out.Choices) > 0 && out.Choices[0].FinishReason == "length" {
			// Retrying the same call would hit the same limit.
			return nil, &UpstreamError{Provider: provider, Status: 422, Message: "completion hit the token limit"}
		}
		return nil, &UpstreamError{Provider: provider, Status: 502, Message: msg}
	}
	return &Completion{Text: out.Choices[0].Message.Content, Provider: provider, Model: model, Usage: usage}, nil
}

// readStream reads a chat completion stream (server-sent events).
func readStream(body io.Reader, provider, model string, onDelta func(string)) (*Completion, error) {
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	var text strings.Builder
	usage := Usage{Calls: 1}
	finish := ""
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
				FinishReason *string `json:"finish_reason"`
			} `json:"choices"`
			Usage *struct {
				PromptTokens        int `json:"prompt_tokens"`
				CompletionTokens    int `json:"completion_tokens"`
				PromptTokensDetails struct {
					CachedTokens int `json:"cached_tokens"`
				} `json:"prompt_tokens_details"`
				CompletionTokensDetails struct {
					ReasoningTokens int `json:"reasoning_tokens"`
				} `json:"completion_tokens_details"`
			} `json:"usage"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Error != nil {
			return nil, &UpstreamError{Provider: provider, Status: 502, Message: chunk.Error.Message}
		}
		if chunk.Usage != nil {
			usage.PromptTokens, usage.CompletionTokens = chunk.Usage.PromptTokens, chunk.Usage.CompletionTokens
			usage.CachedTokens = chunk.Usage.PromptTokensDetails.CachedTokens
			usage.ReasoningTokens = chunk.Usage.CompletionTokensDetails.ReasoningTokens
		}
		for _, ch := range chunk.Choices {
			if ch.FinishReason != nil {
				finish = *ch.FinishReason
			}
			if ch.Delta.Content != "" {
				text.WriteString(ch.Delta.Content)
				onDelta(text.String())
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, &UpstreamError{Provider: provider, Status: 0, Message: "stream interrupted"}
	}
	if strings.TrimSpace(text.String()) == "" {
		if finish == "length" {
			return nil, &UpstreamError{Provider: provider, Status: 422, Message: "completion hit the token limit"}
		}
		return nil, &UpstreamError{Provider: provider, Status: 502, Message: "empty completion"}
	}
	return &Completion{Text: text.String(), Provider: provider, Model: model, Usage: usage}, nil
}
