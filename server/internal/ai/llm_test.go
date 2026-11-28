package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// redirect sends every request to the test server.
type redirect struct{ target *url.URL }

func (r redirect) RoundTrip(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = r.target.Scheme, r.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

func testClient(t *testing.T, cfg Config, h http.HandlerFunc) (*Client, *[]time.Duration) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	if cfg.OpenAIKey == "" {
		cfg.OpenAIKey = "k"
	}
	cfg.OpenAIModel = "gpt-6-luna"
	c := NewClient(cfg, &http.Client{Transport: redirect{u}})
	var slept []time.Duration
	c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
	return c, &slept
}

func okReply(w http.ResponseWriter, content string) {
	json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
		"choices": []any{map[string]any{"message": map[string]any{"content": content}}},
		"usage":   map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "completion_tokens_details": map[string]any{"reasoning_tokens": 3}},
	})
}

func TestRetriesTemporaryFailuresWithBackoff(t *testing.T) {
	var n atomic.Int32
	c, slept := testClient(t, Config{Backoff: 100 * time.Millisecond}, func(w http.ResponseWriter, r *http.Request) {
		switch n.Add(1) {
		case 1:
			w.WriteHeader(503)
			w.Write([]byte(`{"error":{"message":"overloaded"}}`)) //nolint:errcheck
		case 2:
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"message":"Rate limit reached"}}`)) //nolint:errcheck
		default:
			okReply(w, `{"ok":true}`)
		}
	})
	comp, err := c.Complete(context.Background(), Call{System: "s", User: "u"})
	if err != nil {
		t.Fatal(err)
	}
	if comp.Attempts != 3 || comp.Usage.ReasoningTokens != 3 || comp.Usage.Calls != 1 {
		t.Fatalf("attempts %d usage %+v", comp.Attempts, comp.Usage)
	}
	if len(*slept) != 2 || (*slept)[0] < 100*time.Millisecond || (*slept)[0] > 150*time.Millisecond || (*slept)[1] != 2*time.Second {
		t.Fatalf("backoff = %v (want ~100ms with jitter, then Retry-After 2s)", *slept)
	}
}

func TestDoesNotRetryPermanentFailures(t *testing.T) {
	var n atomic.Int32
	c, _ := testClient(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"message":"You exceeded your current quota"}}`)) //nolint:errcheck
	})
	_, err := c.Complete(context.Background(), Call{User: "u"})
	var ue *UpstreamError
	if !errors.As(err, &ue) || ue.Status != 429 || n.Load() != 1 {
		t.Fatalf("insufficient quota must not be retried: %v after %d calls", err, n.Load())
	}
	n.Store(0)
	c, _ = testClient(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"message":"bad input"}}`)) //nolint:errcheck
	})
	if _, err := c.Complete(context.Background(), Call{User: "u"}); err == nil || n.Load() != 1 {
		t.Fatalf("a 400 must not be retried (%d calls)", n.Load())
	}
}

func TestSchemaFallbackWhenStructuredOutputIsUnsupported(t *testing.T) {
	var bodies []map[string]any
	c, _ := testClient(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b) //nolint:errcheck
		bodies = append(bodies, b)
		if _, has := b["response_format"]; has {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"response_format json_schema is not supported by this model"}}`)) //nolint:errcheck
			return
		}
		okReply(w, "```json\n{\"variants\":[]}\n```")
	})
	comp, err := c.Complete(context.Background(), Call{System: "sys", User: "u", Schema: map[string]any{"type": "object"}})
	if err != nil || len(bodies) != 2 {
		t.Fatalf("err %v, calls %d", err, len(bodies))
	}
	sys := bodies[1]["messages"].([]any)[0].(map[string]any)["content"].(string)
	if !strings.Contains(sys, "JSON schema") || extractJSON(comp.Text) != `{"variants":[]}` {
		t.Fatalf("fallback system prompt %q / text %q", sys, comp.Text)
	}
}

func TestRequestShapeAndOverrides(t *testing.T) {
	var body map[string]any
	c, _ := testClient(t, Config{ReasoningEffort: "low"}, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			w.WriteHeader(401)
			return
		}
		json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
		okReply(w, "{}")
	})
	_, err := c.Complete(context.Background(), Call{User: "u", SchemaName: "x", Schema: map[string]any{"type": "object"}, Model: "gpt-6.1-terra", ReasoningEffort: "medium", ServiceTier: "flex"})
	if err != nil {
		t.Fatal(err)
	}
	rf := body["response_format"].(map[string]any)["json_schema"].(map[string]any)
	if body["model"] != "gpt-6.1-terra" || body["reasoning_effort"] != "medium" || body["service_tier"] != "flex" || rf["strict"] != true || rf["name"] != "x" || body["temperature"] != nil {
		t.Fatalf("request = %v", body)
	}
}

func TestAttemptTimeout(t *testing.T) {
	c, _ := testClient(t, Config{Timeout: 50 * time.Millisecond, MaxRetries: -1}, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	start := time.Now()
	_, err := c.Complete(context.Background(), Call{User: "u"})
	var ue *UpstreamError
	if !errors.As(err, &ue) || ue.Message != "timed out" || time.Since(start) > time.Second {
		t.Fatalf("want a quick timeout error, got %v after %v", err, time.Since(start))
	}
}

func TestEmptyAndTruncatedCompletions(t *testing.T) {
	c, _ := testClient(t, Config{MaxRetries: -1}, func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": ""}, "finish_reason": "length"}}}) //nolint:errcheck
	})
	_, err := c.Complete(context.Background(), Call{User: "u"})
	var ue *UpstreamError
	if !errors.As(err, &ue) || ue.Retryable() {
		t.Fatalf("a completion cut by the token limit is not retryable: %v", err)
	}
}

func TestCompleteStreamParsesServerSentEvents(t *testing.T) {
	var body map[string]any
	c, _ := testClient(t, Config{}, func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&body) //nolint:errcheck
		w.Header().Set("Content-Type", "text/event-stream")
		for _, chunk := range []string{
			`{"choices":[{"delta":{"content":"{\"hook\":\"We "}}]}`,
			`{"choices":[{"delta":{"content":"moved\"}"},"finish_reason":"stop"}]}`,
			`{"choices":[],"usage":{"prompt_tokens":1200,"completion_tokens":40,"prompt_tokens_details":{"cached_tokens":1024}}}`,
		} {
			w.Write([]byte("data: " + chunk + "\n\n")) //nolint:errcheck
			w.(http.Flusher).Flush()
		}
		w.Write([]byte("data: [DONE]\n\n")) //nolint:errcheck
	})
	var seen []string
	comp, err := c.CompleteStream(context.Background(), Call{User: "u"}, func(s string) { seen = append(seen, s) })
	if err != nil {
		t.Fatal(err)
	}
	if body["stream"] != true || body["stream_options"] == nil {
		t.Fatalf("request = %v", body)
	}
	if comp.Text != `{"hook":"We moved"}` || len(seen) != 2 || seen[0] != `{"hook":"We ` {
		t.Fatalf("text %q, deltas %q", comp.Text, seen)
	}
	if comp.Usage.PromptTokens != 1200 || comp.Usage.CachedTokens != 1024 || comp.Usage.CompletionTokens != 40 {
		t.Fatalf("usage = %+v", comp.Usage)
	}
}
