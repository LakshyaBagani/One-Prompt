package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
	"github.com/LakshyaBagani/One-Prompt/server/internal/auth"
	"github.com/LakshyaBagani/One-Prompt/server/internal/db"
)

// All content creation happens here: the client sends the idea and the
// options and renders what comes back. Prompts, provider keys, quality
// checks and limits never reach the browser.

const (
	aiGenerateTimeout = 150 * time.Second
	aiSingleTimeout   = 100 * time.Second
	promptLimit       = ai.IdeaLimit
)

// aiOptions are the fields shared by every AI endpoint.
type aiOptions struct {
	Idea          string         `json:"idea"`
	Prompt        string         `json:"prompt"` // older clients send "prompt"
	Tone          string         `json:"tone"`
	Audience      string         `json:"audience"`
	Goal          string         `json:"goal"`
	Length        string         `json:"length"`
	Emoji         bool           `json:"emoji"`
	Links         []string       `json:"links"`
	ImageCount    int            `json:"imageCount"`
	ImageCounts   map[string]int `json:"imageCounts"` // per platform
	DocumentCount int            `json:"documentCount"`
	Subreddits    []string       `json:"subreddits"`
	AvoidHooks    []string       `json:"avoidHooks"`
}

func (o aiOptions) brief(platform string) ai.Brief {
	idea := o.Idea
	if strings.TrimSpace(idea) == "" {
		idea = o.Prompt
	}
	b := ai.Brief{Idea: idea, Tone: o.Tone, Audience: o.Audience, Goal: o.Goal, Length: o.Length, Emoji: o.Emoji,
		Links: o.Links, ImageCount: o.ImageCount, DocumentCount: o.DocumentCount, Subreddits: o.Subreddits, AvoidHooks: o.AvoidHooks}
	if n, ok := o.ImageCounts[platform]; ok {
		b.ImageCount = n
	}
	return b
}

// decode reads a JSON body into v, or writes a 400.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, jsonBodyLimit+1))
	if err != nil || len(raw) > jsonBodyLimit {
		fail(w, http.StatusBadRequest, "Invalid JSON body")
		return false
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	if err := json.Unmarshal(raw, v); err != nil {
		fail(w, http.StatusBadRequest, "Invalid JSON body")
		return false
	}
	return true
}

// aiLimit is the plan's allowance of AI drafts per rolling 24 hours (nil
// for plans without a cap), next to the post quota in publish.QuotaFor.
func (s *Server) aiLimit(plan string) *int {
	var n int
	switch plan {
	case "FREE":
		n = s.Cfg.AIDailyLimitFree
	case "PROFESSIONAL":
		n = s.Cfg.AIDailyLimitPro
	default:
		return nil
	}
	if n <= 0 {
		return nil
	}
	return &n
}

// AIQuota is the AI allowance shown in /auth/me and AI responses.
type AIQuota struct {
	Plan      string `json:"plan"`
	Used      int    `json:"used"`
	Limit     *int   `json:"limit"`
	Remaining *int   `json:"remaining"`
	Window    string `json:"window"`
}

func (s *Server) aiQuota(ctx context.Context, u *db.User) (AIQuota, error) {
	used, err := s.Store.AIUsageCount(ctx, u.ID, s.now())
	if err != nil {
		return AIQuota{}, err
	}
	q := AIQuota{Plan: u.Subscription, Used: used, Limit: s.aiLimit(u.Subscription), Window: "24h"}
	if q.Limit != nil {
		rem := max(*q.Limit-used, 0)
		q.Remaining = &rem
	}
	return q, nil
}

// aiRun is one AI request after validation: it applies the rate limit and
// the plan quota, runs fn for each platform in parallel and records usage.
type aiRun struct {
	kind      string
	platforms []string
	timeout   time.Duration
	fn        func(ctx context.Context, platform string) (*ai.Result, error)
	// onStart runs after the quota is reserved, before any model call (the
	// streaming endpoint sends its headers here).
	onStart func()
}

type aiOutcome struct {
	results map[string]*ai.Result
	errors  map[string]error
	quota   AIQuota
}

// run returns false after writing an error response.
func (s *Server) runAI(w http.ResponseWriter, r *http.Request, run aiRun) (*aiOutcome, bool) {
	if s.AI == nil || !s.AI.Configured() || s.Engine == nil {
		fail(w, http.StatusServiceUnavailable, ai.ErrNotConfigured.Error())
		return nil, false
	}
	uid := userID(r)
	if !s.aiLimiter.allowN("ai|"+strconv.Itoa(uid), len(run.platforms), s.now()) {
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, "Too many AI requests, please wait a minute and try again.")
		return nil, false
	}
	user, err := s.Store.UserByID(r.Context(), uid)
	if err != nil {
		s.internal(w, r, err)
		return nil, false
	}
	if user == nil {
		fail(w, http.StatusNotFound, "User not found")
		return nil, false
	}
	limit := s.aiLimit(user.Subscription)
	ids, _, err := s.Store.ReserveAIUsage(r.Context(), uid, run.kind, run.platforms, limit, s.now())
	if errors.Is(err, db.ErrAIQuota) {
		fail(w, http.StatusTooManyRequests, fmt.Sprintf("Daily AI limit reached for the %s plan (%d drafts in 24 hours). Each platform drafted counts as one.", user.Subscription, *limit))
		return nil, false
	}
	if err != nil {
		s.internal(w, r, err)
		return nil, false
	}

	if run.onStart != nil {
		run.onStart()
	}
	ctx, cancel := context.WithTimeout(r.Context(), run.timeout)
	defer cancel()
	out := &aiOutcome{results: map[string]*ai.Result{}, errors: map[string]error{}}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i, p := range run.platforms {
		wg.Add(1)
		go func(id int, platform string) {
			defer wg.Done()
			res, err := run.fn(ctx, platform)
			rec := db.AIUsageResult{OK: err == nil}
			if res != nil {
				rec.Provider, rec.Model, rec.PromptVersion = res.Provider, res.Model, res.PromptVersion
				rec.Calls, rec.PromptTokens, rec.CompletionTokens = res.Usage.Calls, res.Usage.PromptTokens, res.Usage.CompletionTokens
			}
			if ferr := s.Store.FinishAIUsage(context.WithoutCancel(ctx), id, rec); ferr != nil {
				s.Log.Error("record AI usage", "err", ferr)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				out.errors[platform] = err
				return
			}
			out.results[platform] = res
		}(ids[i], p)
	}
	wg.Wait()
	if q, err := s.aiQuota(context.WithoutCancel(r.Context()), user); err == nil {
		out.quota = q
	}
	return out, true
}

// aiError maps a generation error to a status and message.
func (s *Server) aiError(platform string, err error) (int, string) {
	var ue *ai.UpstreamError
	var ge *ai.GenerationError
	switch {
	case errors.As(err, &ue):
		s.Log.Warn("ai provider failed", "platform", platform, "provider", ue.Provider, "status", ue.Status, "err", ue.Message)
		return http.StatusBadGateway, "AI provider error: " + ue.Message
	case errors.As(err, &ge):
		return http.StatusBadGateway, ge.Message
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "The AI took too long to answer, please try again."
	case ai.IsInputError(err):
		return http.StatusBadRequest, err.Error()
	}
	s.Log.Error("ai generation failed", "platform", platform, "err", err)
	return http.StatusInternalServerError, "AI generation failed"
}

func (s *Server) errorMap(errs map[string]error) map[string]string {
	out := map[string]string{}
	for p, err := range errs {
		_, out[p] = s.aiError(p, err)
	}
	return out
}

// normalize validates the options once (the platform only changes the
// image count).
func normalizeBrief(w http.ResponseWriter, o aiOptions, platform string) (ai.Brief, bool) {
	b := o.brief(platform)
	if err := b.Normalize(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return b, false
	}
	return b, true
}

type generateReq struct {
	aiOptions
	Platforms []string `json:"platforms"`
	Kind      string   `json:"kind"` // "regenerate" when asking for new variants
}

// parseGenerate validates a generate request: the platforms and one brief
// per platform.
func parseGenerate(w http.ResponseWriter, r *http.Request) (*generateReq, []string, map[string]ai.Brief, bool) {
	var req generateReq
	if !decode(w, r, &req) {
		return nil, nil, nil, false
	}
	var platforms []string
	seen := map[string]bool{}
	for _, p := range req.Platforms {
		if _, ok := ai.Platforms[p]; !ok {
			fail(w, http.StatusBadRequest, "Unsupported platform: "+p)
			return nil, nil, nil, false
		}
		if !seen[p] {
			seen[p] = true
			platforms = append(platforms, p)
		}
	}
	if len(platforms) == 0 {
		fail(w, http.StatusBadRequest, "Choose at least one platform")
		return nil, nil, nil, false
	}
	briefs := map[string]ai.Brief{}
	for _, p := range platforms {
		b, ok := normalizeBrief(w, req.aiOptions, p)
		if !ok {
			return nil, nil, nil, false
		}
		briefs[p] = b
	}
	if req.Kind != "regenerate" {
		req.Kind = "generate"
	}
	return &req, platforms, briefs, true
}

// POST /ai/generate {idea, platforms[], tone?, audience?, goal?, length?,
// emoji?, links?, imageCounts?, subreddits?}: drafts for every platform in
// one call.
func (s *Server) aiGenerate(w http.ResponseWriter, r *http.Request) {
	req, platforms, briefs, ok := parseGenerate(w, r)
	if !ok {
		return
	}
	out, ok := s.runAI(w, r, aiRun{kind: req.Kind, platforms: platforms, timeout: aiGenerateTimeout,
		fn: func(ctx context.Context, p string) (*ai.Result, error) {
			return s.Engine.Generate(ctx, p, briefs[p], ai.Options{})
		}})
	if !ok {
		return
	}
	if len(out.results) == 0 {
		status, msg := s.aiError(platforms[0], out.errors[platforms[0]])
		writeJSON(w, status, map[string]any{"success": false, "message": msg, "errors": s.errorMap(out.errors), "aiQuota": out.quota})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "results": out.results, "errors": s.errorMap(out.errors), "aiQuota": out.quota})
}

// POST /ai/generate/stream: the same body as /ai/generate (plus
// "kind":"regenerate" with avoidHooks for new variants), answered as
// server-sent events while the variants are written:
//
//	event: delta    {platform, index, text}      the visible text of a variant so far
//	event: variant  {platform, index, variant}   a variant that has been through the gate
//	event: result   {platform, result}           every variant of a platform
//	event: error    {platform, message}          a platform that failed
//	event: done     {aiQuota, errors}
//
// Validation, rate-limit and quota errors are answered as JSON before the
// stream starts, like the other endpoints.
func (s *Server) aiGenerateStream(w http.ResponseWriter, r *http.Request) {
	req, platforms, briefs, ok := parseGenerate(w, r)
	if !ok {
		return
	}
	es := &eventStream{w: w, rc: http.NewResponseController(w), last: map[string]time.Time{}}
	out, ok := s.runAI(w, r, aiRun{kind: req.Kind, platforms: platforms, timeout: aiGenerateTimeout,
		onStart: es.start,
		fn: func(ctx context.Context, p string) (*ai.Result, error) {
			res, err := s.Engine.Stream(ctx, p, briefs[p], ai.Options{}, es.forward)
			if err != nil {
				_, msg := s.aiError(p, err)
				es.send("error", map[string]any{"platform": p, "message": msg})
			}
			return res, err
		}})
	if !ok {
		return
	}
	es.send("done", map[string]any{"aiQuota": out.quota, "errors": s.errorMap(out.errors)})
}

// eventStream writes server-sent events, one writer at a time.
type eventStream struct {
	mu   sync.Mutex
	w    http.ResponseWriter
	rc   *http.ResponseController
	last map[string]time.Time // per variant slot, for throttling text updates
}

func (es *eventStream) start() {
	h := es.w.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // no proxy buffering
	es.w.WriteHeader(http.StatusOK)
	es.rc.Flush() //nolint:errcheck
}

func (es *eventStream) send(event string, v any) {
	raw, _ := json.Marshal(v)
	es.mu.Lock()
	defer es.mu.Unlock()
	fmt.Fprintf(es.w, "event: %s\ndata: %s\n\n", event, raw)
	es.rc.Flush() //nolint:errcheck
}

// forward turns engine events into stream events. Text updates are sent
// at most every 60 ms per variant; the checked variant follows anyway.
func (es *eventStream) forward(ev ai.Event) {
	switch ev.Type {
	case "delta":
		key := ev.Platform + "|" + strconv.Itoa(ev.Index)
		es.mu.Lock()
		if time.Since(es.last[key]) < 60*time.Millisecond {
			es.mu.Unlock()
			return
		}
		es.last[key] = time.Now()
		es.mu.Unlock()
		es.send("delta", map[string]any{"platform": ev.Platform, "index": ev.Index, "text": ev.Text})
	case "variant":
		es.send("variant", map[string]any{"platform": ev.Platform, "index": ev.Index, "variant": ev.Variant})
	case "done":
		es.send("result", map[string]any{"platform": ev.Platform, "result": ev.Result})
	}
}

// POST /ai/regenerate {platform, idea, ...options, avoidHooks?}: new
// variants for one platform, with hooks different from the ones shown.
func (s *Server) aiRegenerate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		aiOptions
		Platform string `json:"platform"`
	}
	if !decode(w, r, &req) {
		return
	}
	if _, ok := ai.Platforms[req.Platform]; !ok {
		fail(w, http.StatusBadRequest, "Unsupported platform: "+req.Platform)
		return
	}
	b, ok := normalizeBrief(w, req.aiOptions, req.Platform)
	if !ok {
		return
	}
	s.single(w, r, "regenerate", req.Platform, func(ctx context.Context) (*ai.Result, error) {
		return s.Engine.Generate(ctx, req.Platform, b, ai.Options{})
	})
}

// POST /ai/rewrite {platform, action, draft:{text, title?}, idea, ...options}:
// action is shorter | punchier | personal | professional.
func (s *Server) aiRewrite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		aiOptions
		Platform string   `json:"platform"`
		Action   string   `json:"action"`
		Draft    ai.Draft `json:"draft"`
		Text     string   `json:"text"` // shorthand for draft.text
	}
	if !decode(w, r, &req) {
		return
	}
	if _, ok := ai.Platforms[req.Platform]; !ok {
		fail(w, http.StatusBadRequest, "Unsupported platform: "+req.Platform)
		return
	}
	if _, ok := ai.RewriteActions[req.Action]; !ok {
		fail(w, http.StatusBadRequest, "Unsupported rewrite action: "+req.Action+" (use shorter, punchier, personal or professional)")
		return
	}
	if req.Draft.Text == "" {
		req.Draft.Text = req.Text
	}
	req.Draft.Text = strings.TrimSpace(req.Draft.Text)
	if req.Draft.Text == "" {
		fail(w, http.StatusBadRequest, "Draft text is required")
		return
	}
	if auth.Len(req.Draft.Text) > ai.Platforms[req.Platform].Limit+2000 {
		fail(w, http.StatusBadRequest, "Draft is too long")
		return
	}
	if strings.TrimSpace(req.Idea) == "" && strings.TrimSpace(req.Prompt) == "" {
		req.Idea = req.Draft.Text // rewriting a draft written by hand: the draft is the source
	}
	b, ok := normalizeBrief(w, req.aiOptions, req.Platform)
	if !ok {
		return
	}
	s.single(w, r, "rewrite", req.Platform, func(ctx context.Context) (*ai.Result, error) {
		return s.Engine.Rewrite(ctx, req.Platform, b, req.Draft, req.Action, ai.Options{})
	})
}

func (s *Server) single(w http.ResponseWriter, r *http.Request, kind, platform string, fn func(ctx context.Context) (*ai.Result, error)) {
	out, ok := s.runAI(w, r, aiRun{kind: kind, platforms: []string{platform}, timeout: aiSingleTimeout,
		fn: func(ctx context.Context, _ string) (*ai.Result, error) { return fn(ctx) }})
	if !ok {
		return
	}
	if err := out.errors[platform]; err != nil {
		status, msg := s.aiError(platform, err)
		writeJSON(w, status, map[string]any{"success": false, "message": msg, "aiQuota": out.quota})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "result": out.results[platform], "aiQuota": out.quota})
}

// POST /ai/draft {prompt, platform, imageCount?, documentCount?}: the
// original single-draft contract, kept for older screens. It runs the same
// generator and returns the best variant as "content" (Reddit also gets
// "title" and "body"), plus all variants.
func (s *Server) aiDraft(w http.ResponseWriter, r *http.Request) {
	b, ok := readJSON(w, r)
	if !ok {
		return
	}
	prompt, platform := strings.TrimSpace(str(b, "prompt")), str(b, "platform")
	if prompt == "" {
		fail(w, http.StatusBadRequest, "Prompt is required")
		return
	}
	if auth.Len(prompt) > promptLimit {
		fail(w, http.StatusBadRequest, "Prompt is too long (max 5000 characters)")
		return
	}
	if _, ok := ai.Platforms[platform]; !ok {
		fail(w, http.StatusBadRequest, "Unsupported platform: "+platform)
		return
	}
	imgs, _ := strconv.Atoi(str(b, "imageCount"))
	docs, _ := strconv.Atoi(str(b, "documentCount"))
	brief := ai.Brief{Idea: prompt, ImageCount: imgs, DocumentCount: docs}
	if err := brief.Normalize(); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	out, ok := s.runAI(w, r, aiRun{kind: "draft", platforms: []string{platform}, timeout: aiSingleTimeout,
		fn: func(ctx context.Context, p string) (*ai.Result, error) {
			return s.Engine.Generate(ctx, p, brief, ai.Options{})
		}})
	if !ok {
		return
	}
	if err := out.errors[platform]; err != nil {
		status, msg := s.aiError(platform, err)
		fail(w, status, msg)
		return
	}
	res := out.results[platform]
	best := res.Variants[0]
	resp := map[string]any{"success": true, "platform": platform, "content": best.Text, "provider": res.Provider, "model": res.Model,
		"variants": res.Variants, "warnings": res.Warnings}
	if platform == "reddit" {
		resp["title"], resp["body"] = best.Title, best.Text
		resp["content"] = strings.TrimSpace(best.Title + "\n\n" + best.Text)
	}
	writeJSON(w, http.StatusOK, resp)
}
