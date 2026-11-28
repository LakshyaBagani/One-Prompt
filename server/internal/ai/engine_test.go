package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// fakeModel answers each call through a function of the call, so parallel
// variant calls get deterministic replies. It records every call.
type fakeModel struct {
	mu    sync.Mutex
	calls []Call
	gen   func(c Call) string // purpose "generate"
	fix   func(c Call) string // purpose "fix"
	fact  func(c Call) string // purpose "factcheck"; default: nothing unsupported
}

func (f *fakeModel) Complete(_ context.Context, c Call) (*Completion, error) {
	f.mu.Lock()
	f.calls = append(f.calls, c)
	f.mu.Unlock()
	var fn func(Call) string
	switch c.Purpose {
	case "generate":
		fn = f.gen
	case "fix":
		fn = f.fix
	case "factcheck":
		fn = f.fact
		if fn == nil {
			fn = func(Call) string { return `{"drafts":[]}` }
		}
	}
	if fn == nil {
		return nil, errors.New("fake: no reply for " + c.Purpose)
	}
	return &Completion{Text: fn(c), Provider: "openai", Model: "gpt-6-luna", Usage: Usage{Calls: 1, PromptTokens: 100, CompletionTokens: 50}}, nil
}

func (f *fakeModel) by(purpose string) []Call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []Call
	for _, c := range f.calls {
		if c.Purpose == purpose {
			out = append(out, c)
		}
	}
	return out
}

func js(v any) string { b, _ := json.Marshal(v); return string(b) }

func li(hook, body string, tags []string, comment string) map[string]any {
	if tags == nil {
		tags = []string{}
	}
	return map[string]any{"hook": hook, "body": body, "hashtags": tags, "firstComment": comment, "angle": "result first", "why": "leads with the outcome", "charCount": 0}
}

// bySlot answers generate calls by the angle in the user message.
func bySlot(result, problem, story string) func(Call) string {
	return func(c Call) string {
		switch {
		case strings.Contains(c.User, "problem first"):
			return problem
		case strings.Contains(c.User, "detail first"):
			return story
		}
		return result
	}
}

func same(s string) func(Call) string { return func(Call) string { return s } }

const notes = "moved our job queue from redis to postgres using SKIP LOCKED. took 3 days, retries were the hard part. team of 4. one less service to run"

// A body of about 900 characters built only from facts in the notes.
var goodBody = strings.Join([]string{
	"The switch took 3 days. The queue itself was quick to build, because workers claim jobs with SKIP LOCKED and Postgres does the hard work of handing each job to one worker.",
	"Most of the time went into retries. Every job had to be safe to run twice, and that meant going through each handler and asking what happens if it runs again halfway through.",
	"Running fewer systems matters at our size. There is one fewer thing to back up, one fewer dashboard to watch and one fewer system to page someone about at night.",
	"Redis did its job well for us. We simply had no need for a second system at the volume we run today.",
	"If you run a small team, which piece of infrastructure did you remove last, and how did you decide it could go?",
}, "\n\n")

const goodHook = "Our job queue now runs on Postgres instead of Redis. One less service for a team of 4 to run."

var good = js(li(goodHook, goodBody, nil, ""))

func brief(t *testing.T, b Brief) Brief {
	t.Helper()
	if b.Idea == "" {
		b.Idea = notes
	}
	if err := b.Normalize(); err != nil {
		t.Fatal(err)
	}
	return b
}

func codes(ps []Problem) string {
	var c []string
	for _, p := range ps {
		c = append(c, p.Code)
	}
	return strings.Join(c, ",")
}

func hasCode(ps []Problem, code string) bool {
	for _, p := range ps {
		if p.Code == code {
			return true
		}
	}
	return false
}

func TestOneParallelCallPerVariantWithACacheableSystemPrompt(t *testing.T) {
	m := &fakeModel{gen: bySlot(js(li(goodHook, goodBody, []string{"PostgreSQL", "#Backend"}, "")), good,
		js(li("Retries took most of the 3 days when we moved our queue to Postgres.", goodBody, nil, "")))}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"})
	if err != nil {
		t.Fatal(err)
	}
	gens := m.by("generate")
	if len(gens) != 3 || len(m.by("fix")) != 0 || len(m.by("factcheck")) != 3 || res.FixPass {
		t.Fatalf("calls: %d generate, %d fix, %d factcheck", len(gens), len(m.by("fix")), len(m.by("factcheck")))
	}
	angles := map[string]bool{}
	for _, c := range gens {
		if c.System != gens[0].System {
			t.Fatal("the system prompt must be identical across variant calls (prompt caching)")
		}
		if c.MaxTokens == 0 || c.MaxTokens > 8000 {
			t.Fatalf("output cap = %d", c.MaxTokens)
		}
		for _, a := range (linkedin{}).Angles() {
			if strings.Contains(c.User, a) {
				angles[a] = true
			}
		}
	}
	if len(angles) != 3 {
		t.Fatal("each variant call gets its own angle")
	}
	if len(res.Variants) != 3 {
		t.Fatalf("variants = %d", len(res.Variants))
	}
	var tagged *Variant
	for i := range res.Variants {
		if !res.Variants[i].Checks.Passed {
			t.Fatalf("clean variant failed: %v", res.Variants[i].Checks.Problems)
		}
		if strings.HasSuffix(res.Variants[i].Text, "#PostgreSQL #Backend") {
			tagged = &res.Variants[i]
		}
	}
	if tagged == nil || tagged.CharCount != Len(tagged.Text) || !strings.HasPrefix(tagged.Text, goodHook+"\n\n") {
		t.Fatal("assembled text: hook, blank line, body, hashtags")
	}
	if !strings.Contains(gens[0].System, "…see more") || !strings.Contains(gens[0].System, "game-changer") || !strings.Contains(gens[0].User, notes) {
		t.Fatal("the call must carry the LinkedIn rules, the humanizer rules and the notes")
	}
}

func TestOnlyFailingVariantsGoToTheFixPass(t *testing.T) {
	longHook := "Big news: we moved our job queue to Postgres, and it was a game-changer for the whole team of 4 because there is now one less service to run, monitor, back up, upgrade, patch and page someone about at night or on weekends."
	bad := js(li(longHook, goodBody+"\n\nIt cut our bill by 40% — and that changes everything.", []string{"#a", "#b", "#c", "#d"}, ""))
	m := &fakeModel{gen: bySlot(bad, good, good), fix: same(js(li(goodHook, goodBody, []string{"#PostgreSQL"}, "")))}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"})
	if err != nil {
		t.Fatal(err)
	}
	fixes := m.by("fix")
	if len(fixes) != 1 || !res.FixPass {
		t.Fatalf("want exactly one fix call (for the failing variant), got %d", len(fixes))
	}
	for _, want := range []string{"hook is", "game-changer", "Big news", "40%", "dash", "4 hashtags", "that changes everything"} {
		if !strings.Contains(fixes[0].User, want) {
			t.Errorf("fix prompt does not mention %q", want)
		}
	}
	if !strings.Contains(fixes[0].System, "Keep every fact") {
		t.Fatal("the fix pass must use the humanize rewrite rules")
	}
	fixed := 0
	for _, v := range res.Variants {
		if !v.Checks.Passed {
			t.Fatalf("variant still failing after fix: %v", v.Checks.Problems)
		}
		if v.Checks.Fixed {
			fixed++
			if !hasCode(v.Checks.FirstPass, "hook.length") || !hasCode(v.Checks.FirstPass, "fact.number") {
				t.Fatalf("first-pass problems not kept: %s", codes(v.Checks.FirstPass))
			}
		}
	}
	if fixed != 1 {
		t.Fatalf("fixed variants = %d", fixed)
	}
}

func TestEachLinkedInRule(t *testing.T) {
	b := brief(t, Brief{Links: []string{"https://example.com/post"}})
	g := linkedin{}
	e := &Engine{}
	check := func(v Variant) []Problem {
		g.Assemble(&v, b)
		return e.check(g, v, b, b.FactSource())
	}
	base := Variant{Hook: goodHook, Body: goodBody, FirstComment: "Write-up: https://example.com/post"}
	if ps := check(base); Fails(ps) {
		t.Fatalf("base variant must pass: %v", ps)
	}
	for name, tc := range map[string]struct {
		mutate func(*Variant)
		code   string
	}{
		"hook over 200":       {func(v *Variant) { v.Hook = strings.Repeat("Postgres runs our queue. ", 10) }, "hook.length"},
		"over 3000":           {func(v *Variant) { v.Body = strings.Repeat(goodBody+"\n\n", 4) }, "limit"},
		"too short":           {func(v *Variant) { v.Body = "Took 3 days. Anyone else?" }, "length.target"},
		"four hashtags":       {func(v *Variant) { v.Hashtags = []string{"#a", "#b", "#c", "#d"} }, "hashtags.count"},
		"inline hashtag":      {func(v *Variant) { v.Body = strings.Replace(goodBody, "Postgres", "#Postgres", 1) }, "hashtags.inline"},
		"link in body":        {func(v *Variant) { v.Body += " https://example.com/post" }, "links.inline"},
		"link not in comment": {func(v *Variant) { v.FirstComment = "" }, "links.comment"},
		"long paragraph":      {func(v *Variant) { v.Body = strings.Repeat("We moved it in 3 days. ", 6) + "\n\n" + goodBody }, "paragraph.long"},
		"bait ending":         {func(v *Variant) { v.Body = goodBody + "\n\nAgree?" }, "bait"},
		"comment yes":         {func(v *Variant) { v.Body = goodBody + "\n\nComment YES if you want the code." }, "bait"},
		"invented number": {func(v *Variant) {
			v.Body = strings.Replace(goodBody, "The switch took 3 days.", "The switch took 3 days and cut costs by 35%.", 1)
		}, "fact.number"},
		"invented quote": {func(v *Variant) { v.Body += "\n\nAs our CTO said, \"never run two queues when one will do\"." }, "fact.quote"},
		"invented link":  {func(v *Variant) { v.FirstComment += " https://other.example.com" }, "fact.link"},
		"em dash": {func(v *Variant) {
			v.Body = strings.Replace(goodBody, "The switch took", "The switch — finally — took", 1)
		}, "humanize.dashes"},
		"not x but y":       {func(v *Variant) { v.Body = "It's not just a queue, but a new way of working.\n\n" + goodBody }, "humanize.not-x-but-y"},
		"staged opener":     {func(v *Variant) { v.Hook = "I'm excited to announce our queue now runs on Postgres." }, "humanize.staged-opener"},
		"hype word":         {func(v *Variant) { v.Body = strings.Replace(goodBody, "quick to build", "a game-changer", 1) }, "humanize.ai-words"},
		"bold label":        {func(v *Variant) { v.Body = "**Lesson:** retries are hard.\n\n" + goodBody }, "humanize.bold"},
		"emoji not allowed": {func(v *Variant) { v.Hook += " 🚀" }, "humanize.emoji"},
	} {
		v := base
		tc.mutate(&v)
		ps := check(v)
		if !hasCode(ps, tc.code) {
			t.Errorf("%s: want %s, got %s", name, tc.code, codes(ps))
		}
		if !Fails(ps) && tc.code != "length.target" {
			t.Errorf("%s: must fail the gate", name)
		}
	}
}

func TestEnforceNeverReturnsOverLimit(t *testing.T) {
	huge := strings.Repeat("We moved our queue to Postgres in 3 days. ", 120) // ~5,000 chars
	m := &fakeModel{
		gen: same(js(li(goodHook+" — a long hook that keeps going and going past the limit of what LinkedIn shows before the fold, which is about 200 characters.", huge, []string{"#a", "#b", "#c", "#d", "#e"}, ""))),
		fix: same(js(li(goodHook, huge, nil, ""))), // the fix pass is still over the limit
	}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range res.Variants {
		if v.CharCount > liLimit || Len(v.Text) > liLimit || Len(v.Hook) > liHookLimit || len(v.Hashtags) > liMaxTags {
			t.Fatalf("over a limit after enforcement: text %d, hook %d, tags %d", Len(v.Text), Len(v.Hook), len(v.Hashtags))
		}
		if strings.Contains(v.Text, "—") {
			t.Fatal("dashes must be replaced as a last resort")
		}
	}
}

func TestFixThatIsWorseIsDiscarded(t *testing.T) {
	m := &fakeModel{
		gen: same(js(li(goodHook, goodBody+"\n\nThat changes everything.", nil, ""))),
		fix: same(js(li(goodHook, goodBody+"\n\nWe cut costs by 70% and 3x the speed, a game-changer — truly.", nil, ""))),
	}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules", N: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v := res.Variants[0]; v.Checks.Fixed || strings.Contains(v.Text, "70%") {
		t.Fatalf("a worse fix must not replace the draft: %q", v.Text)
	}
}

func TestLinksMoveToFirstComment(t *testing.T) {
	b := brief(t, Brief{Idea: notes + " write-up at https://example.com/queue"})
	if len(b.Links) != 1 {
		t.Fatalf("links pasted in the notes must be picked up: %v", b.Links)
	}
	withLink := js(li(goodHook, goodBody+"\n\nFull write-up: https://example.com/queue", nil, ""))
	m := &fakeModel{gen: same(withLink), fix: same(withLink)}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", b, Options{Version: "rules", N: 1})
	if err != nil {
		t.Fatal(err)
	}
	if v := res.Variants[0]; strings.Contains(v.Text, "https://") || !strings.Contains(v.FirstComment, "https://example.com/queue") {
		t.Fatalf("text %q / comment %q", v.Text, v.FirstComment)
	}
}

func TestInvalidJSONIsRetriedOnce(t *testing.T) {
	m := &fakeModel{gen: func(c Call) string {
		if strings.Contains(c.User, "not a valid JSON") {
			return "```json\n" + good + "\n```"
		}
		return "Sure! Here is a post"
	}}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules", N: 1})
	if err != nil || len(res.Variants) != 1 || len(m.by("generate")) != 2 {
		t.Fatalf("err %v, calls %d", err, len(m.by("generate")))
	}
	m = &fakeModel{gen: same("nope")}
	_, err = (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"})
	var ge *GenerationError
	if !errors.As(err, &ge) {
		t.Fatalf("want GenerationError, got %v", err)
	}
}

func TestPlanVersionSchemaAndParse(t *testing.T) {
	raw, _ := json.Marshal(linkedin{}.Schema("plan"))
	if !strings.Contains(string(raw), `"plan"`) || !strings.Contains(string(raw), `"variant"`) {
		t.Fatal("plan version must ask for a plan and a variant")
	}
	vs, err := linkedin{}.Parse([]byte(`{"plan":{"facts":["3 days"],"reader":"devs"},"variant":{"hook":"h","body":"b","hashtags":[],"firstComment":"","angle":"a","why":"b","charCount":3}}`))
	if err != nil || len(vs) != 1 || vs[0].Hook != "h" {
		t.Fatalf("parse plan reply: %v %v", err, vs)
	}
}

func TestSchemaPutsTheVisibleTextFirst(t *testing.T) {
	for _, id := range PlatformOrder {
		g, _ := GeneratorFor(id)
		raw, _ := json.Marshal(g.Schema("rules"))
		s := string(raw)
		first := g.StreamFields()[0]
		if i, j := strings.Index(s, `"`+first+`"`), strings.Index(s, `"angle"`); i < 0 || j < 0 || i > j {
			t.Errorf("%s: %q must come before \"angle\" in the schema so it streams first", id, first)
		}
	}
}

func TestPartialString(t *testing.T) {
	for raw, want := range map[string]string{
		`{"hook":"We moved`:                "We moved",
		`{"hook":"Line one\nline \"two\""`: "Line one\nline \"two\"",
		`{"hook": "café time", "body":"`:   "café time",
		`{"hook":"ends with escape \`:      "ends with escape ",
	} {
		if got, ok := partialString(raw, "hook"); !ok || got != want {
			t.Errorf("partialString(%q) = %q, %v", raw, got, ok)
		}
	}
	if _, ok := partialString(`{"angle":"x"`, "hook"); ok {
		t.Error("a missing key is not found")
	}
}

// streamModel streams each generate reply in small chunks.
type streamModel struct{ fakeModel }

func (s *streamModel) CompleteStream(ctx context.Context, c Call, onDelta func(string)) (*Completion, error) {
	comp, err := s.Complete(ctx, c)
	if err != nil {
		return nil, err
	}
	for i := 10; i < len(comp.Text); i += 10 {
		onDelta(comp.Text[:i])
	}
	onDelta(comp.Text)
	return comp, nil
}

func TestStreamEmitsTextThenVariantsThenDone(t *testing.T) {
	// The model writes keys in schema order: hook, then body.
	ordered := `{"hook":` + js(goodHook) + `,"body":` + js(goodBody) + `,"hashtags":[],"firstComment":"","angle":"a","why":"b","charCount":0}`
	m := &streamModel{fakeModel{gen: same(ordered)}}
	var mu sync.Mutex
	var events []Event
	res, err := (&Engine{Model: m}).Stream(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"}, func(ev Event) {
		mu.Lock()
		defer mu.Unlock()
		events = append(events, ev)
	})
	if err != nil {
		t.Fatal(err)
	}
	var deltas, variants int
	firstVariant := -1
	for i, ev := range events {
		switch ev.Type {
		case "delta":
			deltas++
			if firstVariant >= 0 && ev.Index == events[firstVariant].Index {
				t.Fatal("no text for a slot after its variant was sent")
			}
			if !strings.HasPrefix(goodHook+"\n\n"+goodBody, ev.Text) {
				t.Fatalf("delta text must be the visible text so far: %q", ev.Text)
			}
		case "variant":
			variants++
			if firstVariant < 0 {
				firstVariant = i
			}
			if ev.Variant == nil || !ev.Variant.Checks.Passed {
				t.Fatal("a variant event carries the checked variant")
			}
		}
	}
	if deltas < 3 || variants != 3 || events[len(events)-1].Type != "done" || events[len(events)-1].Result != res {
		t.Fatalf("events: %d deltas, %d variants, last %q", deltas, variants, events[len(events)-1].Type)
	}
	if res.FirstTextMs > res.FirstVariantMs || res.FirstVariantMs > res.LatencyMs {
		t.Fatalf("timings: first text %d, first variant %d, all %d", res.FirstTextMs, res.FirstVariantMs, res.LatencyMs)
	}
}

func TestRewriteAllowsFactsFromTheDraft(t *testing.T) {
	draft := goodHook + "\n\n" + goodBody + "\n\nWe also deleted 2 cron jobs."
	m := &fakeModel{gen: same(js(li("We deleted 2 cron jobs and moved our queue to Postgres in 3 days.", goodBody, nil, "")))}
	res, err := (&Engine{Model: m}).Rewrite(context.Background(), "linkedin", brief(t, Brief{}), Draft{Text: draft}, "shorter", Options{Version: "rules"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Variants) != 1 || hasCode(res.Variants[0].Checks.Problems, "fact.number") {
		t.Fatal("one rewrite, and a number from the writer's draft is not invented")
	}
	if u := m.by("generate")[0].User; !strings.Contains(u, "about half the current length") || !strings.Contains(u, "We also deleted 2 cron jobs") {
		t.Fatal("the rewrite call must carry the draft and the action")
	}
	if _, err := (&Engine{Model: m}).Rewrite(context.Background(), "linkedin", brief(t, Brief{}), Draft{Text: draft}, "louder", Options{}); !IsInputError(err) {
		t.Fatal("an unknown action is an input error")
	}
}

func TestFactCheckFeedsTheFixPass(t *testing.T) {
	lesson := "It taught me to never trust a single deploy."
	m := &fakeModel{
		gen: bySlot(js(li(goodHook, goodBody+"\n\n"+lesson, nil, "")), good, good),
		fix: same(good),
		fact: func(c Call) string {
			if strings.Contains(c.User, lesson) {
				return `{"drafts":[{"index":1,"unsupported":["\"It taught me to never trust a single deploy\": the notes state no lesson"]}]}`
			}
			return `{"drafts":[{"index":1,"unsupported":[]}]}`
		},
	}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"})
	if err != nil {
		t.Fatal(err)
	}
	fixes := m.by("fix")
	if len(fixes) != 1 || len(m.by("factcheck")) != 4 {
		t.Fatalf("want 3 checks + 1 fix + 1 re-check, got %d fixes and %d checks", len(fixes), len(m.by("factcheck")))
	}
	if !strings.Contains(fixes[0].User, "never trust a single deploy") || !strings.Contains(fixes[0].User, "Unsupported by the notes") {
		t.Fatal("the fix pass must receive the unsupported claim")
	}
	for _, c := range m.by("factcheck") {
		if !strings.Contains(c.User, notes) || strings.Count(c.User, "=== Draft") != 1 {
			t.Fatal("each check sees one draft and the notes")
		}
	}
	for _, v := range res.Variants {
		if strings.Contains(v.Text, "taught me") || !v.Checks.Passed {
			t.Fatalf("variant = %q, problems %v", v.Text, v.Checks.Problems)
		}
	}
}

func TestStillUnsupportedVariantsAreDropped(t *testing.T) {
	bad := js(li(goodHook, goodBody+"\n\nOur customers love it.", nil, ""))
	m := &fakeModel{
		gen: bySlot(bad, good, good), fix: same(bad),
		fact: func(c Call) string {
			if strings.Contains(c.User, "customers love it") {
				return `{"drafts":[{"index":1,"unsupported":["customers love it"]}]}`
			}
			return `{"drafts":[]}`
		},
	}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Variants) != 2 {
		t.Fatalf("the unsupported variant must be dropped while two clean ones remain, got %d", len(res.Variants))
	}
	for _, v := range res.Variants {
		if strings.Contains(v.Text, "customers") {
			t.Fatal("unsupported claim returned")
		}
	}
	// If the fact check itself fails, generation still succeeds on the deterministic gate.
	m = &fakeModel{gen: same(good), fact: same("not json")}
	if _, err := (&Engine{Model: m}).Generate(context.Background(), "linkedin", brief(t, Brief{}), Options{Version: "rules"}); err != nil {
		t.Fatal(err)
	}
}

// ------------------------------------------------------------- X

func xv(post string, tags, thread []string) map[string]any {
	if tags == nil {
		tags = []string{}
	}
	if thread == nil {
		thread = []string{}
	}
	return map[string]any{"post": post, "thread": thread, "hashtags": tags, "angle": "a", "why": "b"}
}

func TestXRules(t *testing.T) {
	long := strings.Repeat("Moved the queue to Postgres in 3 days. ", 12)
	m := &fakeModel{
		gen: func(c Call) string {
			if strings.Contains(c.User, "problem first") {
				return js(xv(long, nil, nil))
			}
			return js(xv("Moved our job queue from Redis to Postgres. Retries took most of the 3 days.", []string{"#postgres", "#redis", "#go"},
				[]string{"Moved our queue to Postgres.", "2/3 Retries were hard.", "3/3 Team of 4, one less service."}))
		},
		fix: same(js(xv(long, nil, nil))),
	}
	res, err := (&Engine{Model: m}).Generate(context.Background(), "twitter", brief(t, Brief{}), Options{Version: "rules"})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range res.Variants {
		if XLen(v.Text) > xLimit || len(v.Hashtags) > xMaxTags {
			t.Fatalf("X post over limit: %d chars, %d tags", XLen(v.Text), len(v.Hashtags))
		}
		for i, p := range v.Thread {
			if XLen(p) > xLimit || !threadPrefix.MatchString(p) {
				t.Fatalf("thread post %d = %q", i, p)
			}
		}
	}
	if XLen("see https://example.com/a/very/long/path/that/is/long") != 4+23 || XLen("ok 🚀") != 5 {
		t.Fatalf("XLen = %d / %d", XLen("see https://example.com/a/very/long/path/that/is/long"), XLen("ok 🚀"))
	}
}

func TestXAsksForThreadOnLongNotes(t *testing.T) {
	b := brief(t, Brief{Idea: strings.Repeat("We learned a lot moving the queue. ", 25)})
	if !strings.Contains(xGen{}.Extra(b), "thread") {
		t.Fatal("long notes must ask for a thread")
	}
	v := Variant{Body: "We moved the queue."}
	xGen{}.Assemble(&v, b)
	if !hasCode(xGen{}.Check(v, b), "thread.missing") {
		t.Fatal("a missing thread on long notes is flagged")
	}
}
func TestThreadsRules(t *testing.T) {
	b := brief(t, Brief{})
	v := Variant{Hook: "We moved our queue to Postgres.", Body: strings.Repeat("Retries took most of the 3 days. ", 20), Hashtags: []string{"#postgres", "#redis"}}
	threadsGen{}.Assemble(&v, b)
	ps := threadsGen{}.Check(v, b)
	if !hasCode(ps, "limit") || !hasCode(ps, "hashtags.count") {
		t.Fatalf("want limit and tag problems, got %s", codes(ps))
	}
	threadsGen{}.Enforce(&v, b)
	if v.CharCount > thLimit || len(v.Hashtags) > 1 {
		t.Fatalf("after enforcement: %d chars, %d tags", v.CharCount, len(v.Hashtags))
	}
}
func TestInstagramRules(t *testing.T) {
	b := brief(t, Brief{})
	if w := (instagramGen{}).Warnings(b); len(w) == 0 || !strings.Contains(w[0], "image") {
		t.Fatal("no image attached must produce a warning")
	}
	if w := (instagramGen{}).Warnings(brief(t, Brief{ImageCount: 1})); len(w) != 0 {
		t.Fatal("no warning when an image is attached")
	}
	v := Variant{Hook: strings.Repeat("Our queue runs on Postgres now. ", 5), Body: "Took 3 days. What would you move next?", Hashtags: []string{"#postgres"}}
	instagramGen{}.Assemble(&v, b)
	ps := instagramGen{}.Check(v, b)
	for _, c := range []string{"hook.length", "hashtags.count", "alt.missing"} {
		if !hasCode(ps, c) {
			t.Errorf("want %s, got %s", c, codes(ps))
		}
	}
	v = Variant{Hook: "Our queue runs on Postgres now.", Body: "Took 3 days.", Hashtags: []string{"#a", "#b", "#c"}, HashtagPlacement: "firstComment", AltText: "Diagram"}
	instagramGen{}.Assemble(&v, b)
	if strings.Contains(v.Text, "#a") || v.FirstComment != "#a #b #c" {
		t.Fatalf("firstComment placement: text %q comment %q", v.Text, v.FirstComment)
	}
}
func TestRedditRules(t *testing.T) {
	b := brief(t, Brief{Idea: "I built a CLI that finds unused env vars. post in r/node maybe", Goal: "promote"})
	v := Variant{Title: "Check out my amazing CLI!!", Body: "It finds unused env vars. Check it out #node", Subreddits: []Subreddit{{Name: "r/node"}, {Name: "javascript"}, {Name: "bad name!"}}}
	redditGen{}.Assemble(&v, b)
	ps := redditGen{}.Check(v, b)
	for _, c := range []string{"title.style", "hashtags", "marketing", "disclosure"} {
		if !hasCode(ps, c) {
			t.Errorf("want %s, got %s", c, codes(ps))
		}
	}
	if len(v.Subreddits) != 2 || !v.Subreddits[0].FromNotes || v.Subreddits[0].Name != "node" || !v.Subreddits[1].Suggested {
		t.Fatalf("subreddits = %+v", v.Subreddits)
	}
	redditGen{}.Enforce(&v, b)
	if strings.Contains(v.Title, "!") || strings.Contains(v.Body, "#node") {
		t.Fatalf("after enforcement: %q / %q", v.Title, v.Body)
	}
	ok := Variant{Title: "I built a CLI that finds unused env vars", Body: "I built this because our env file was a mess. What false positives should I expect?"}
	redditGen{}.Assemble(&ok, b)
	if hasCode(redditGen{}.Check(ok, b), "disclosure") {
		t.Fatal("\"I built\" is a disclosure")
	}
}
func TestBriefNormalize(t *testing.T) {
	for name, b := range map[string]Brief{
		"empty idea":    {},
		"bad tone":      {Idea: "x", Tone: "angry"},
		"bad goal":      {Idea: "x", Goal: "sell"},
		"bad length":    {Idea: "x", Length: "huge"},
		"bad link":      {Idea: "x", Links: []string{"javascript:alert(1)"}},
		"too long":      {Idea: strings.Repeat("a", IdeaLimit+1)},
		"bad subreddit": {Idea: "x", Subreddits: []string{"no spaces allowed"}},
	} {
		if err := b.Normalize(); !IsInputError(err) {
			t.Errorf("%s: want an input error, got %v", name, err)
		}
	}
	b := Brief{Idea: " notes ", Tone: "Bold", Subreddits: []string{"r/golang"}}
	if err := b.Normalize(); err != nil || b.Tone != "bold" || b.Length != "standard" || b.Subreddits[0] != "golang" {
		t.Fatalf("normalized = %+v, %v", b, err)
	}
}
func TestRepetitionIsCaughtAndDropped(t *testing.T) {
	hook := "Prod was down for 47 minutes last Tuesday after a migration locked writes."
	body := "Last Tuesday prod went down for 47 minutes because a migration locked writes. Rolling back did not help.\n\nThe new app version expected the column.\n\nThe deployed app version expected that new column. What do you check before a migration?"
	ps := repetitionProblems(hook, body)
	if len(ps) != 2 {
		t.Fatalf("want one hook repeat and one body repeat, got %v", ps)
	}
	got := dropRepeatedHook(hook, body)
	if strings.Contains(got, "went down") || !strings.HasPrefix(got, "Rolling back did not help.") {
		t.Fatalf("dropRepeatedHook = %q", got)
	}
	if ps := repetitionProblems(hook, "Rolling back did not help, because the app expected the column.\n\nWhat do you check?"); len(ps) != 0 {
		t.Fatalf("a body that continues must pass: %v", ps)
	}
}

func TestEveryGeneratorHasThreeVersionsAnglesAndStrictSchemas(t *testing.T) {
	for _, id := range PlatformOrder {
		g, ok := GeneratorFor(id)
		if !ok {
			t.Fatalf("no generator for %s", id)
		}
		if len(g.Versions()) != 3 || len(g.Angles()) != 3 || len(g.StreamFields()) == 0 {
			t.Errorf("%s: %d versions, %d angles", id, len(g.Versions()), len(g.Angles()))
		}
		for _, v := range g.Versions() {
			if !strings.Contains(g.System(v), "Never invent numbers") || !strings.Contains(g.System(v), humanize.PromptRules()[:40]) {
				t.Errorf("%s/%s: system prompt lacks the fact or humanizer rules", id, v)
			}
			var schema map[string]any
			raw, _ := json.Marshal(g.Schema(v))
			json.Unmarshal(raw, &schema) //nolint:errcheck
			assertStrict(t, id+"/"+v, schema)
		}
	}
}

// assertStrict checks the OpenAI strict-mode rules: every object lists all
// its properties as required and forbids additional ones.
func assertStrict(t *testing.T, name string, s map[string]any) {
	t.Helper()
	switch s["type"] {
	case "object":
		props, _ := s["properties"].(map[string]any)
		req, _ := s["required"].([]any)
		if s["additionalProperties"] != false || len(req) != len(props) {
			t.Errorf("%s: object not strict (%d required of %d)", name, len(req), len(props))
		}
		for k, p := range props {
			assertStrict(t, name+"."+k, p.(map[string]any))
		}
	case "array":
		assertStrict(t, name+"[]", s["items"].(map[string]any))
	}
}

func TestCurlyApostrophesCountAsDisclosure(t *testing.T) {
	b := brief(t, Brief{Idea: "hosting a free postgres workshop for students", Goal: "promote"})
	v := Variant{Title: "Free Postgres workshop for students", Body: "I\u2019m hosting a free workshop on Postgres performance. What would you want covered?"}
	redditGen{}.Assemble(&v, b)
	if hasCode(redditGen{}.Check(v, b), "disclosure") {
		t.Fatal("\"I\u2019m hosting\" is a disclosure")
	}
}

func TestAltTextIsNotModelFactChecked(t *testing.T) {
	v := Variant{Hook: "Mugs are live.", Body: "Small batch.", AltText: "Image of handmade mugs"}
	got := strings.Join(factProse(instagramGen{}, v), "|")
	if strings.Contains(got, "Image of handmade mugs") || !strings.Contains(got, "Mugs are live.") {
		t.Fatalf("factProse = %q", got)
	}
}

func TestCodeTicksAreRemovedOutsideReddit(t *testing.T) {
	b := brief(t, Brief{})
	v := Variant{Hook: "Rewrote it with `LATERAL`.", Body: goodBody + "\n\nWe used `unnest(array)` too."}
	linkedin{}.Enforce(&v, b)
	if strings.Contains(v.Text, "`") {
		t.Fatalf("LinkedIn shows backticks literally: %q", v.Text)
	}
	r := Variant{Title: "LATERAL joins", Body: "I used `unnest(array)` with LATERAL. Has anyone measured this?"}
	redditGen{}.Enforce(&r, b)
	if !strings.Contains(r.Text, "`unnest(array)`") {
		t.Fatal("Reddit renders markdown, so code ticks stay")
	}
}
