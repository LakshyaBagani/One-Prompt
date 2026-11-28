package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// Variant is one candidate post. Every platform fills the shared fields;
// Title/Thread/AltText/Subreddits are platform-specific.
type Variant struct {
	Angle        string   `json:"angle"`
	Why          string   `json:"why"`
	Hook         string   `json:"hook"`
	Body         string   `json:"body"`
	Hashtags     []string `json:"hashtags"`
	FirstComment string   `json:"firstComment"`
	// Text is the post exactly as it would be published (for Reddit the
	// body; the title is separate). CharCount is its length.
	Text      string `json:"text"`
	CharCount int    `json:"charCount"`

	Title            string      `json:"title,omitempty"`            // Reddit
	Thread           []string    `json:"thread,omitempty"`           // X thread / Threads chain option
	AltText          string      `json:"altText,omitempty"`          // Instagram
	HashtagPlacement string      `json:"hashtagPlacement,omitempty"` // Instagram: caption | firstComment
	Subreddits       []Subreddit `json:"subreddits,omitempty"`       // Reddit suggestions

	Checks Checks `json:"checks"`

	raw         map[string]any // the variant in the model's JSON shape, for the fix pass
	unsupported []string       // claims the latest fact check found unsupported
}

// Subreddit is a suggested community. FromNotes marks names the user
// gave; the rest are the model's suggestions and must be checked.
type Subreddit struct {
	Name      string `json:"name"`
	Reason    string `json:"reason"`
	FromNotes bool   `json:"fromNotes"`
	Suggested bool   `json:"suggested"`
}

// Problem is one failed check. Errors trigger the fix pass; warnings are
// reported (and sent along when a fix pass runs anyway).
type Problem struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Severity string `json:"severity"` // error | warning
}

const (
	SevError   = "error"
	SevWarning = "warning"
)

func errorf(code, format string, a ...any) Problem {
	return Problem{Code: code, Message: fmt.Sprintf(format, a...), Severity: SevError}
}

func warnf(code, format string, a ...any) Problem {
	return Problem{Code: code, Message: fmt.Sprintf(format, a...), Severity: SevWarning}
}

// Checks is the quality gate's verdict on a returned variant.
type Checks struct {
	Passed   bool      `json:"passed"`
	Fixed    bool      `json:"fixed"` // the fix pass rewrote this variant
	Problems []Problem `json:"problems"`
	// FirstPass are the problems found before any fix (benchmark only).
	FirstPass []Problem `json:"-"`
}

// Generator is one platform's prompt, schema and gate.
type Generator interface {
	ID() string
	// Versions lists the prompt versions; the first is the production one.
	Versions() []string
	System(version string) string
	Schema(version string) map[string]any
	// Extra adds platform-specific lines to the user message.
	Extra(b Brief) string
	Parse(raw []byte) ([]Variant, error)
	// Raw renders a variant back into the model's JSON shape.
	Raw(v Variant) map[string]any
	// Assemble builds Text and CharCount from the parts.
	Assemble(v *Variant, b Brief)
	// Check applies the platform rules (humanize and fact checks are
	// added by the engine).
	Check(v Variant, b Brief) []Problem
	// Enforce applies deterministic fixes so the hard limits always hold.
	Enforce(v *Variant, b Brief)
	// Prose returns the texts a reader sees, for humanize and fact checks.
	Prose(v Variant) []string
	// Warnings are notes about the request itself (e.g. a missing image).
	Warnings(b Brief) []string
	// Angles are the angle given to each parallel variant call.
	Angles() []string
	// StreamFields are the JSON fields shown to the user while a variant
	// streams (in schema order, e.g. hook then body).
	StreamFields() []string
}

var generators = map[string]Generator{}

func register(g Generator) { generators[g.ID()] = g }

// GeneratorFor returns the platform's generator.
func GeneratorFor(platform string) (Generator, bool) {
	g, ok := generators[platform]
	return g, ok
}

// Engine runs the generators.
type Engine struct {
	Model Model
	Log   *slog.Logger
	// FactCheckEffort is the reasoning effort of the model fact check. It
	// can differ from the writing effort: the benchmark found the check
	// needs more reasoning than the writing does.
	FactCheckEffort string
	// Versions overrides the production prompt version per platform.
	Versions map[string]string
}

// Options tune one generation.
type Options struct {
	Version         string // prompt version (default: production)
	N               int    // variants (default 3)
	Model           string // model override (benchmark)
	ReasoningEffort string
	ServiceTier     string
	NoFix           bool // skip the fix pass (benchmark)
	NoFactCheck     bool // skip the model fact check (tests)
	// FactCheckEffort overrides Engine.FactCheckEffort (benchmark).
	FactCheckEffort string
}

// Result is one platform's output.
type Result struct {
	Platform      string    `json:"platform"`
	Variants      []Variant `json:"variants"`
	Warnings      []string  `json:"warnings"`
	PromptVersion string    `json:"promptVersion"`
	Provider      string    `json:"provider"`
	Model         string    `json:"model"`
	FixPass       bool      `json:"fixPass"`
	Usage         Usage     `json:"usage"`
	LatencyMs     int64     `json:"latencyMs"`
	// FirstTextMs is when the first streamed text arrived, FirstVariantMs
	// when the first checked variant was ready (0 when not measured).
	FirstTextMs    int64 `json:"firstTextMs"`
	FirstVariantMs int64 `json:"firstVariantMs"`
}

// Event is one step of a streamed generation.
type Event struct {
	Type     string   `json:"type"` // "delta" | "variant" | "done"
	Platform string   `json:"platform"`
	Index    int      `json:"index"`             // variant slot
	Text     string   `json:"text,omitempty"`    // delta: the visible text so far
	Variant  *Variant `json:"variant,omitempty"` // variant: the checked variant
	Result   *Result  `json:"result,omitempty"`  // done: the final result
}

// GenerationError is a model reply that could not be used.
type GenerationError struct{ Message string }

func (e *GenerationError) Error() string { return e.Message }

func (e *Engine) version(g Generator, opt string) string {
	if opt != "" {
		return opt
	}
	if v := e.Versions[g.ID()]; v != "" {
		return v
	}
	return g.Versions()[0]
}

// Generate writes variants for one platform.
func (e *Engine) Generate(ctx context.Context, platform string, b Brief, o Options) (*Result, error) {
	return e.Stream(ctx, platform, b, o, nil)
}

// Stream writes variants for one platform, one model call per variant, all
// in parallel. emit (when not nil) receives the visible text of each
// variant as it is written, then each variant as soon as it has passed
// through the gate (and the fix pass, when it needed one), then the
// final result. Calls to emit are serialised.
func (e *Engine) Stream(ctx context.Context, platform string, b Brief, o Options, emit func(Event)) (*Result, error) {
	g, ok := generators[platform]
	if !ok {
		return nil, fmt.Errorf("unknown platform %q", platform)
	}
	n := o.N
	if n <= 0 || n > 3 {
		n = 3
	}
	version := e.version(g, o.Version)
	angles := g.Angles()
	extra := g.Extra(b)
	return e.run(ctx, g, version, g.System(version), func(i int) string {
		return b.render(platform, angles[i%len(angles)], extra)
	}, b, b.FactSource(), n, o, emit)
}

// Rewrite actions.
var RewriteActions = map[string]string{
	"shorter":      "Make it clearly shorter, about half the current length. Keep the hook's specific point, the most concrete details and the ending.",
	"punchier":     "Make it punchier: a sharper and more specific hook, shorter sentences, no filler or qualifiers. Stay plain: no hype words and no dramatic fragments.",
	"personal":     "Make it more personal: first person, the writer's own reaction, and one concrete moment or detail from the notes or the draft. Do not invent experiences.",
	"professional": "Make it more professional: precise and measured, no slang or jokes, a clear order of ideas. Keep it human and avoid corporate jargon.",
}

// Draft is an existing post to rewrite.
type Draft struct {
	Text  string `json:"text"`
	Title string `json:"title"`
}

// Rewrite rewrites one draft for one platform according to action.
func (e *Engine) Rewrite(ctx context.Context, platform string, b Brief, d Draft, action string, o Options) (*Result, error) {
	g, ok := generators[platform]
	if !ok {
		return nil, fmt.Errorf("unknown platform %q", platform)
	}
	guide, ok := RewriteActions[action]
	if !ok {
		return nil, &BriefError{"Unsupported rewrite action " + action}
	}
	n := o.N
	if n <= 0 || n > 3 {
		n = 1
	}
	version := e.version(g, o.Version)
	var extra strings.Builder
	extra.WriteString(g.Extra(b))
	extra.WriteString("\nCurrent draft (the writer may have edited it; its facts count as the writer's own):\n\"\"\"\n")
	if d.Title != "" {
		extra.WriteString("Title: " + d.Title + "\n\n")
	}
	extra.WriteString(d.Text)
	extra.WriteString("\n\"\"\"\nRewrite this draft, keeping its angle. " + guide + "\n")
	user := b.render(platform, "", extra.String())
	src := b.FactSource() + "\n" + d.Title + "\n" + d.Text
	return e.run(ctx, g, version, g.System(version), func(int) string { return user }, b, src, n, o, nil)
}

func (e *Engine) logger() *slog.Logger {
	if e.Log != nil {
		return e.Log
	}
	return slog.Default()
}

// outputTokens caps a variant's reply: room for the platform's longest
// post as JSON, plus the reasoning the effort level allows.
func outputTokens(platform, effort string) int {
	base := map[string]int{"linkedin": 1400, "twitter": 900, "threads": 900, "instagram": 1100, "reddit": 1600}[platform]
	switch effort {
	case "none", "minimal":
		return base
	case "low":
		return base + 2000
	}
	return base + 5000
}

// runState is shared by the parallel variant calls of one generation.
type runState struct {
	mu      sync.Mutex
	res     *Result
	start   time.Time
	emit    func(Event)
	visible map[int]string
}

func (st *runState) addUsage(c *Completion) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.res.Usage.Add(c.Usage)
	st.res.Provider, st.res.Model = c.Provider, c.Model
}

func (st *runState) send(ev Event) {
	st.mu.Lock()
	defer st.mu.Unlock()
	ms := time.Since(st.start).Milliseconds()
	switch ev.Type {
	case "delta":
		if st.visible[ev.Index] == ev.Text {
			return
		}
		st.visible[ev.Index] = ev.Text
		if st.res.FirstTextMs == 0 {
			st.res.FirstTextMs = ms
		}
	case "variant":
		if st.res.FirstVariantMs == 0 {
			st.res.FirstVariantMs = ms
		}
	}
	if st.emit != nil {
		st.emit(ev)
	}
}

// call asks for one variant, streaming its visible text when possible.
func (e *Engine) call(ctx context.Context, g Generator, version, system, user string, o Options, purpose string, st *runState, slot int) (*Variant, error) {
	effort := o.ReasoningEffort
	if effort == "" {
		if c, ok := e.Model.(*Client); ok {
			effort = c.cfg.ReasoningEffort
		}
	}
	c := Call{
		System: system, User: user, SchemaName: g.ID() + "_variant", Schema: g.Schema(version), MaxTokens: outputTokens(g.ID(), effort),
		Model: o.Model, ReasoningEffort: o.ReasoningEffort, ServiceTier: o.ServiceTier, Purpose: purpose,
	}
	var comp *Completion
	var err error
	if sm, ok := e.Model.(Streamer); ok && purpose == "generate" {
		comp, err = sm.CompleteStream(ctx, c, func(soFar string) {
			// Show fields in schema order, stopping at the first one not
			// started yet, so the text only ever grows.
			var parts []string
			for _, f := range g.StreamFields() {
				v, ok := partialString(soFar, f)
				if !ok {
					break
				}
				if v != "" {
					parts = append(parts, v)
				}
			}
			if len(parts) > 0 {
				st.send(Event{Type: "delta", Platform: g.ID(), Index: slot, Text: strings.Join(parts, "\n\n")})
			}
		})
	} else {
		comp, err = e.Model.Complete(ctx, c)
	}
	if err != nil {
		return nil, err
	}
	st.addUsage(comp)
	vs, perr := g.Parse([]byte(extractJSON(comp.Text)))
	if perr == nil && len(vs) > 0 {
		return &vs[0], nil
	}
	// One more try for a reply that was not valid JSON for the schema.
	c.User = user + "\n\nYour previous reply was not a valid JSON object for the schema. Reply again with only the JSON object."
	comp, err = e.Model.Complete(ctx, c)
	if err != nil {
		return nil, err
	}
	st.addUsage(comp)
	vs, perr = g.Parse([]byte(extractJSON(comp.Text)))
	if perr != nil || len(vs) == 0 {
		return nil, &GenerationError{"the AI reply could not be read, please try again"}
	}
	return &vs[0], nil
}

func (e *Engine) run(ctx context.Context, g Generator, version, system string, user func(slot int) string, b Brief, src string, n int, o Options, emit func(Event)) (*Result, error) {
	st := &runState{res: &Result{Platform: g.ID(), PromptVersion: version, Warnings: g.Warnings(b)}, start: time.Now(), emit: emit, visible: map[int]string{}}
	slots := make([]*Variant, n)
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			slots[i], errs[i] = e.variant(ctx, g, version, system, user(i), b, src, o, st, i)
		}(i)
	}
	wg.Wait()
	res := st.res
	var vs []Variant
	for _, v := range slots {
		if v != nil {
			vs = append(vs, *v)
		}
	}
	if len(vs) == 0 {
		for _, err := range errs {
			if err != nil {
				return nil, err
			}
		}
		return nil, &GenerationError{"no variant could be written, please try again"}
	}
	for i, err := range errs {
		if err != nil {
			e.logger().Warn("ai variant failed", "platform", g.ID(), "slot", i, "err", err)
		}
	}
	// A variant that still makes claims the notes do not support is
	// dropped while at least two clean ones remain.
	clean := 0
	for _, v := range vs {
		if len(v.unsupported) == 0 {
			clean++
		}
	}
	if clean >= 2 {
		kept := vs[:0]
		for _, v := range vs {
			if len(v.unsupported) == 0 {
				kept = append(kept, v)
			}
		}
		vs = kept
	}
	sort.SliceStable(vs, func(a, c int) bool {
		return score(vs[a].Checks.Problems) < score(vs[c].Checks.Problems)
	})
	res.Variants = vs
	res.FixPass = false
	for _, v := range vs {
		if v.Checks.Fixed || len(v.Checks.FirstPass) > 0 && Fails(v.Checks.FirstPass) {
			res.FixPass = true
		}
	}
	res.LatencyMs = time.Since(st.start).Milliseconds()
	if res.Warnings == nil {
		res.Warnings = []string{}
	}
	st.send(Event{Type: "done", Platform: g.ID(), Result: res})
	return res, nil
}

// variant writes and checks one variant: generate, gate (deterministic and
// fact check), one fix pass only if it fails, re-check, enforce. It emits
// the variant as soon as it is ready.
func (e *Engine) variant(ctx context.Context, g Generator, version, system, user string, b Brief, src string, o Options, st *runState, slot int) (*Variant, error) {
	v, err := e.call(ctx, g, version, system, user, o, "generate", st, slot)
	if err != nil {
		return nil, err
	}
	g.Assemble(v, b)
	e.verify(ctx, g, v, src, o, st)
	v.Checks.FirstPass = e.problems(g, *v, b, src)
	if Fails(v.Checks.FirstPass) && !o.NoFix {
		cand, err := e.call(ctx, g, version, fixSystem(system), fixUser(g, b, *v, src), o, "fix", st, slot)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			e.logger().Warn("ai fix pass failed; keeping the first draft", "platform", g.ID(), "err", err)
		} else {
			g.Assemble(cand, b)
			// Check the facts again only when the draft had unsupported
			// claims; the deterministic fact checks always run.
			if len(v.unsupported) > 0 {
				e.verify(ctx, g, cand, src, o, st)
			}
			// Keep the rewrite only when it is not worse than the original.
			if score(e.problems(g, *cand, b, src)) <= score(v.Checks.FirstPass) {
				cand.Checks.FirstPass = v.Checks.FirstPass
				cand.Checks.Fixed = true
				v = cand
			}
		}
	}
	g.Enforce(v, b)
	g.Assemble(v, b)
	v.Checks.Problems = e.problems(g, *v, b, src)
	v.Checks.Passed = !Fails(v.Checks.Problems)
	if v.Checks.Problems == nil {
		v.Checks.Problems = []Problem{}
	}
	out := *v
	st.send(Event{Type: "variant", Platform: g.ID(), Index: slot, Variant: &out})
	return v, nil
}

// verify runs the model fact check on v and stores its findings. A failed
// check is logged and skipped: the deterministic fact checks still apply.
func (e *Engine) verify(ctx context.Context, g Generator, v *Variant, src string, o Options, st *runState) {
	v.unsupported = nil
	if o.NoFactCheck {
		return
	}
	claims, usage, err := e.factCheck(ctx, g, []Variant{*v}, src, o)
	if usage != nil {
		st.addUsage(usage)
	}
	if err != nil {
		e.logger().Warn("ai fact check failed; using the deterministic checks only", "platform", g.ID(), "err", err)
		return
	}
	v.unsupported = claims[0]
}

// problems is the full gate: the deterministic checks plus the latest
// model fact check of this variant.
func (e *Engine) problems(g Generator, v Variant, b Brief, src string) []Problem {
	return append(e.check(g, v, b, src), unsupportedProblems(v.unsupported)...)
}

// check runs the platform rules, the humanize detectors, the fact checks
// and the engagement-bait check.
func (e *Engine) check(g Generator, v Variant, b Brief, src string) []Problem {
	ps := g.Check(v, b)
	prose := strings.Join(g.Prose(v), "\n\n")
	for _, f := range humanize.Detect(prose, humanize.Options{Source: src, AllowEmoji: b.Emoji}) {
		sev := SevWarning
		if f.Strong {
			sev = SevError
		}
		ps = append(ps, Problem{Code: "humanize." + f.Pattern, Message: f.String(), Severity: sev})
	}
	ps = append(ps, factProblems(prose, src)...)
	ps = append(ps, baitProblems(prose, src)...)
	return ps
}

// Fails reports whether a variant must be fixed: any error, or two or
// more weak humanizer findings (the skill's "weak alone" rule).
func Fails(ps []Problem) bool {
	weak := 0
	for _, p := range ps {
		if p.Severity == SevError {
			return true
		}
		if strings.HasPrefix(p.Code, "humanize.") {
			weak++
		}
	}
	return weak >= 2
}

func score(ps []Problem) int {
	s := 0
	for _, p := range ps {
		if p.Severity == SevError {
			s += 10
		} else {
			s++
		}
	}
	return s
}

func fixSystem(system string) string {
	return humanize.RewriteSystem + "\n\nThe platform rules below still apply in full.\n\n" + system
}

func fixUser(g Generator, b Brief, v Variant, src string) string {
	var s strings.Builder
	s.WriteString("Notes from the writer (the only source of facts):\n\"\"\"\n")
	s.WriteString(strings.TrimSpace(src))
	s.WriteString("\n\"\"\"\n")
	fmt.Fprintf(&s, "Options: tone=%s goal=%s length=%s emoji=%v links=%d images=%d\n\n", def(b.Tone, "match the notes"), def(b.Goal, "none"), b.Length, b.Emoji, len(b.Links), b.ImageCount)
	raw, _ := json.Marshal(g.Raw(v))
	fmt.Fprintf(&s, "Draft (JSON):\n%s\n\nProblems to fix:\n", raw)
	for i, p := range v.Checks.FirstPass {
		fmt.Fprintf(&s, "%d. %s\n", i+1, p.Message)
	}
	s.WriteString("\nReturn the fixed draft in the same JSON shape. Fix every problem listed and keep its angle, facts and links.")
	return s.String()
}

func def(v, d string) string {
	if v == "" {
		return d
	}
	return v
}

// IsInputError reports errors caused by the request itself.
func IsInputError(err error) bool {
	var be *BriefError
	return errors.As(err, &be)
}
