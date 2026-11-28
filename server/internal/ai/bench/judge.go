package main

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"log"
	"path/filepath"
	"strings"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
)

// ---------------------------------------------------------- rubric judge

// Criteria are scored 1-10 by the judge.
var Criteria = []string{"hook", "clarity", "specificity", "voice", "human", "cta"}

var platformRubric = map[string]string{
	"linkedin":  "LinkedIn: the first ~200 characters must earn the \"…see more\" click; short paragraphs with white space; one clear idea; professional but human; ends with a genuine question or a clear next step; 0-3 relevant hashtags; links belong in the first comment.",
	"twitter":   "X: one punchy standalone post within 280 characters; the sharpest specific point first; at most two hashtags; a thread (if present) numbered with each post adding a new point.",
	"threads":   "Threads: conversational and casual, like talking to people who follow you; within 500 characters; at most one topic tag; a short chain only if needed.",
	"instagram": "Instagram: a caption whose first line (~125 characters) works as a hook before \"more\"; warm, conversational body; 3-8 relevant hashtags at the end or in the first comment; useful alt text.",
	"reddit":    "Reddit: a plain, specific title; a body that reads like a community member sharing something useful or asking a real question; no marketing tone or hashtags; self-promotion disclosed; asks for feedback or experiences.",
}

const judgeSystem = `You are a demanding editor who judges social media posts written by an assistant from a person's rough notes.

Score every variant from 1 to 10 on each criterion:
- hook: does the opening earn attention on this platform with something specific?
- clarity: one clear idea, easy to follow, good structure for the platform.
- specificity: concrete details from the notes instead of generic statements.
- voice: fits the platform's norms (given below) and the requested tone.
- human: reads like a real person wrote it. Penalise AI tells hard: "not X but Y" contrasts, rhythmic lists of three, staged openers ("Here's the thing", "Big news"), hype words (game-changer, unlock, elevate, delve), one-line moral closers, em dashes, bold labels, emoji bullets, filler.
- cta: the ending is a genuine question or a clear next step suited to the platform; engagement bait ("Agree?", "Comment YES") scores 1-2.
Calibrate: 5 is an average post by a competent person, 7 is good, 8 is strong enough to publish as is, 9-10 is exceptional. Do not give everything 8.

Fact check: list every claim in the post text that the notes do not support: numbers, names, events, results, features, quotes, dates, durations, attributions or experiences that are not in the notes. Reasonable paraphrase, opinions, reactions, questions to the reader and generic framing are fine. These are platform conventions, not claims, and must not be listed: hashtags, the [suggested subreddits] list, the [alt text] (it describes an image you cannot see), and a first comment that only holds a link. Return an empty list when everything in the post traces back to the notes.`

func judgeSchema() map[string]any {
	scores := map[string]any{}
	for _, c := range Criteria {
		scores[c] = map[string]any{"type": "integer", "description": "1-10"}
	}
	item := map[string]any{
		"type": "object", "additionalProperties": false,
		"required": append(append([]string{"index"}, Criteria...), "unsupported", "note"),
		"properties": merge(scores, map[string]any{
			"index":       map[string]any{"type": "integer", "description": "variant number, starting at 1"},
			"unsupported": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "claims not supported by the notes"},
			"note":        map[string]any{"type": "string", "description": "one short line: the main weakness"},
		}),
	}
	return map[string]any{"type": "object", "additionalProperties": false, "required": []string{"variants"},
		"properties": map[string]any{"variants": map[string]any{"type": "array", "items": item}}}
}

func merge(a, b map[string]any) map[string]any {
	for k, v := range b {
		a[k] = v
	}
	return a
}

// VariantScore is the judge's verdict on one variant.
type VariantScore struct {
	Scores      map[string]int `json:"scores"`
	Unsupported []string       `json:"unsupported"`
	Note        string         `json:"note"`
	Mean        float64        `json:"mean"`
}

// JudgeRecord is a cached judgement of one generation.
type JudgeRecord struct {
	Idea     string         `json:"idea"`
	Platform string         `json:"platform"`
	Version  string         `json:"version"`
	Gen      string         `json:"gen"`
	Variants []VariantScore `json:"variants"`
	Best     int            `json:"best"` // index of the best variant (mean, minus unsupported claims)
	CostUSD  float64        `json:"costUSD"`
	At       time.Time      `json:"at"`
}

func judgePath(platform, version, gen, idea string) string {
	return judgePathIn(outDir, platform, version, gen, idea)
}

func judgePathIn(root, platform, version, gen, idea string) string {
	return filepath.Join(root, "judge", platform, version, sanitize(gen), idea+".json")
}

// render shows a variant the way a reader would see it.
func render(platform string, v ai.Variant) string {
	var s strings.Builder
	switch platform {
	case "reddit":
		fmt.Fprintf(&s, "Title: %s\n\n%s\n", v.Title, v.Text)
		var subs []string
		for _, r := range v.Subreddits {
			subs = append(subs, "r/"+r.Name)
		}
		fmt.Fprintf(&s, "\n[suggested subreddits: %s]", strings.Join(subs, ", "))
	default:
		s.WriteString(v.Text)
		if v.FirstComment != "" {
			fmt.Fprintf(&s, "\n\n[first comment] %s", v.FirstComment)
		}
		if len(v.Thread) > 0 {
			label := "thread option"
			if platform == "threads" {
				label = "follow-up chain"
			}
			fmt.Fprintf(&s, "\n\n[%s]\n%s", label, strings.Join(v.Thread, "\n---\n"))
		}
		if v.AltText != "" {
			fmt.Fprintf(&s, "\n\n[alt text] %s", v.AltText)
		}
	}
	return s.String()
}

func notesBlock(d Idea) string {
	b := d.Brief
	s := fmt.Sprintf("Notes:\n\"\"\"\n%s\n\"\"\"\n", b.Idea)
	if len(b.Links) > 0 {
		s += "Links given: " + strings.Join(b.Links, " ") + "\n"
	}
	s += fmt.Sprintf("Requested: tone=%s goal=%s length=%s emoji=%v images=%d\n", or(b.Tone, "match the notes"), or(b.Goal, "-"), b.Length, b.Emoji, b.ImageCount)
	return s
}

func or(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func (b *Bench) ideaByID(id string) Idea {
	for _, d := range b.dataset {
		if d.ID == id {
			return d
		}
	}
	log.Fatalf("unknown idea %s", id)
	return Idea{}
}

func (b *Bench) judgeOne(ctx context.Context, rec GenRecord) (*JudgeRecord, error) {
	d := b.ideaByID(rec.Idea)
	var u strings.Builder
	u.WriteString("Platform rules: " + platformRubric[rec.Platform] + "\n\n")
	u.WriteString(notesBlock(d))
	for i, v := range rec.Result.Variants {
		fmt.Fprintf(&u, "\n=== Variant %d ===\n%s\n", i+1, render(rec.Platform, v))
	}
	comp, err := b.meter.Complete(ctx, ai.Call{
		System: judgeSystem, User: u.String(), SchemaName: "judgement", Schema: judgeSchema(),
		Model: judgeConf.Model, ReasoningEffort: judgeConf.Effort, Purpose: "judge", MaxTokens: 8000,
	})
	if err != nil {
		return nil, err
	}
	var out struct {
		Variants []map[string]any `json:"variants"`
	}
	if err := json.Unmarshal([]byte(comp.Text), &out); err != nil {
		return nil, err
	}
	jr := &JudgeRecord{Idea: rec.Idea, Platform: rec.Platform, Version: rec.Version, Gen: rec.Gen, At: time.Now(),
		CostUSD: costOf(judgeConf.Model, comp.Usage, "")}
	jr.Variants = make([]VariantScore, len(rec.Result.Variants))
	for _, m := range out.Variants {
		idx := int(num(m["index"])) - 1
		if idx < 0 || idx >= len(jr.Variants) {
			continue
		}
		vs := VariantScore{Scores: map[string]int{}}
		sum := 0
		for _, c := range Criteria {
			n := int(num(m[c]))
			vs.Scores[c] = n
			sum += n
		}
		vs.Mean = float64(sum) / float64(len(Criteria))
		for _, x := range m["unsupported"].([]any) {
			if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
				vs.Unsupported = append(vs.Unsupported, s)
			}
		}
		vs.Note, _ = m["note"].(string)
		jr.Variants[idx] = vs
	}
	best, bestScore := 0, -100.0
	for i, v := range jr.Variants {
		s := v.Mean - 2*float64(len(v.Unsupported))
		if s > bestScore {
			best, bestScore = i, s
		}
	}
	jr.Best = best
	return jr, nil
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

// judgeAll judges every cached generation that has no judgement yet.
func (b *Bench) judgeAll(ctx context.Context) {
	recs := b.allGenRecords("")
	var todo []GenRecord
	for _, r := range recs {
		var jr JudgeRecord
		if !b.force && !b.rejudge && readJSON(judgePath(r.Platform, r.Version, r.Gen, r.Idea), &jr) {
			continue
		}
		todo = append(todo, r)
	}
	log.Printf("judge: %d generations", len(todo))
	parallel(len(todo), b.workers, func(i int) {
		r := todo[i]
		if b.meter.OverBudget() {
			return
		}
		jr, err := b.judgeOne(ctx, r)
		if err != nil {
			log.Printf("  judge %s/%s/%s: %v", r.Platform, r.Version, r.Idea, err)
			return
		}
		writeJSON(judgePath(r.Platform, r.Version, r.Gen, r.Idea), jr)
	})
}

// allGenRecords loads cached generations for the selected platforms
// (and gen config when given).
func (b *Bench) allGenRecords(gen string) []GenRecord {
	var out []GenRecord
	for _, p := range b.platforms {
		matches, _ := filepath.Glob(filepath.Join(outDir, "gen", p, "*", "*", "*.json"))
		for _, m := range matches {
			var r GenRecord
			if !readJSON(m, &r) || r.Error != "" || r.Result == nil {
				continue
			}
			if gen != "" && r.Gen != gen {
				continue
			}
			if len(b.ideaIDs) > 0 && !contains(b.ideaIDs, r.Idea) {
				continue
			}
			out = append(out, r)
		}
	}
	return out
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------ pairwise

const pairSystem = `You compare two social media posts written by an assistant from the same notes, for the same platform. Decide which one a discerning reader on that platform would rather read and the person who wrote the notes would rather publish.

Weigh: the hook, specificity, clarity, platform fit, sounding like a real person (AI tells such as "not X but Y", lists of three, staged openers, hype words and em dashes count against a post), and the ending. Any claim the notes do not support (an invented number, result, name or experience) counts heavily against a post. Length is not a virtue by itself.

The order of the two posts is random; judge only the content. Answer "A", "B" or "tie" (only when they are truly equal).`

// PairRecord is one blinded comparison, asked twice with the order
// swapped. A win counts only when both orders pick the same post, which
// cancels the judge's position bias; a split verdict is a tie.
type PairRecord struct {
	Idea     string    `json:"idea"`
	Platform string    `json:"platform"`
	Gen      string    `json:"gen"`
	Left     string    `json:"left"`  // first contestant (version or gen key)
	Right    string    `json:"right"` // second contestant
	Votes    []string  `json:"votes"` // the winner in each order
	Winner   string    `json:"winner"`
	Reason   string    `json:"reason"`
	CostUSD  float64   `json:"costUSD"`
	At       time.Time `json:"at"`
}

func pairPath(kind, platform, gen, left, right, idea string) string {
	return filepath.Join(outDir, "pair", kind, platform, sanitize(gen), sanitize(left)+"__"+sanitize(right), idea+".json")
}

func coin(s string) bool {
	h := fnv.New32a()
	h.Write([]byte(s))
	return h.Sum32()%2 == 0
}

// askPair shows a as "Post A" and c as "Post B" and returns "A", "B" or "tie".
func (b *Bench) askPair(ctx context.Context, d Idea, platform string, a, c ai.Variant) (string, string, float64, error) {
	user := "Platform rules: " + platformRubric[platform] + "\n\n" + notesBlock(d) +
		"\n=== Post A ===\n" + render(platform, a) + "\n\n=== Post B ===\n" + render(platform, c)
	schema := map[string]any{"type": "object", "additionalProperties": false, "required": []string{"reason", "winner"},
		"properties": map[string]any{
			"reason": map[string]any{"type": "string", "description": "one or two sentences"},
			"winner": map[string]any{"type": "string", "enum": []string{"A", "B", "tie"}},
		}}
	comp, err := b.meter.Complete(ctx, ai.Call{System: pairSystem, User: user, SchemaName: "comparison", Schema: schema,
		Model: judgeConf.Model, ReasoningEffort: judgeConf.Effort, Purpose: "pair", MaxTokens: 4000})
	if err != nil {
		return "", "", 0, err
	}
	var out struct{ Winner, Reason string }
	if err := json.Unmarshal([]byte(comp.Text), &out); err != nil {
		return "", "", 0, err
	}
	return out.Winner, out.Reason, costOf(judgeConf.Model, comp.Usage, ""), nil
}

func (b *Bench) compare(ctx context.Context, d Idea, platform, left, right string, lv, rv ai.Variant) (*PairRecord, error) {
	pr := &PairRecord{Idea: d.ID, Platform: platform, Left: left, Right: right, At: time.Now()}
	// Which order goes first is random (seeded per comparison); both run.
	orders := [][2]bool{{false, true}, {true, false}} // false: left shown as A
	if coin(d.ID + platform + left + right) {
		orders[0], orders[1] = orders[1], orders[0]
	}
	var reasons []string
	for _, o := range orders {
		a, c := lv, rv
		if o[0] {
			a, c = rv, lv
		}
		w, reason, cost, err := b.askPair(ctx, d, platform, a, c)
		if err != nil {
			return nil, err
		}
		pr.CostUSD += cost
		vote := "tie"
		switch {
		case w == "A" && !o[0], w == "B" && o[0]:
			vote = left
		case w == "B" && !o[0], w == "A" && o[0]:
			vote = right
		}
		pr.Votes = append(pr.Votes, vote)
		reasons = append(reasons, reason)
	}
	pr.Winner = "tie"
	if pr.Votes[0] == pr.Votes[1] {
		pr.Winner = pr.Votes[0]
	}
	pr.Reason = strings.Join(reasons, " | ")
	return pr, nil
}

// bestVariant picks the judge's favourite variant of a generation.
func (b *Bench) bestVariant(r GenRecord) (ai.Variant, bool) {
	var jr JudgeRecord
	if !readJSON(judgePath(r.Platform, r.Version, r.Gen, r.Idea), &jr) || r.Result == nil || len(r.Result.Variants) == 0 {
		return ai.Variant{}, false
	}
	if jr.Best >= len(r.Result.Variants) {
		return r.Result.Variants[0], true
	}
	return r.Result.Variants[jr.Best], true
}

// pairAll compares every pair of prompt versions on every idea.
func (b *Bench) pairAll(ctx context.Context, gc GenConfig) {
	type job struct {
		d                     Idea
		platform, left, right string
	}
	var jobs []job
	for _, p := range b.platforms {
		vs := b.versionsFor(p)
		for i := 0; i < len(vs); i++ {
			for j := i + 1; j < len(vs); j++ {
				for _, d := range b.selectedIdeas() {
					if !b.force && !b.rejudge && readJSON(pairPath("versions", p, gc.Key(), vs[i], vs[j], d.ID), &PairRecord{}) {
						continue
					}
					jobs = append(jobs, job{d, p, vs[i], vs[j]})
				}
			}
		}
	}
	log.Printf("pairwise: %d comparisons", len(jobs))
	parallel(len(jobs), b.workers, func(i int) {
		j := jobs[i]
		if b.meter.OverBudget() {
			return
		}
		var lr, rr GenRecord
		if !readJSON(genPath(j.platform, j.left, gc.Key(), j.d.ID), &lr) || !readJSON(genPath(j.platform, j.right, gc.Key(), j.d.ID), &rr) {
			return
		}
		lv, ok1 := b.bestVariant(lr)
		rv, ok2 := b.bestVariant(rr)
		if !ok1 || !ok2 {
			return
		}
		pr, err := b.compare(ctx, j.d, j.platform, j.left, j.right, lv, rv)
		if err != nil {
			log.Printf("  pair %s %s/%s %s: %v", j.platform, j.left, j.right, j.d.ID, err)
			return
		}
		pr.Gen = gc.Key()
		writeJSON(pairPath("versions", j.platform, gc.Key(), j.left, j.right, j.d.ID), pr)
	})
}

// ------------------------------------------------------- model stage

// modelStage runs the winning prompt of each platform at other luna
// settings (reasoning effort), judges the outputs and compares each with
// the baseline.
func (b *Bench) modelStage(ctx context.Context, configs []string, nIdeas int, winners map[string]string) {
	if len(winners) == 0 {
		winners = b.winnersFromReport()
	}
	ideas := b.dataset
	if nIdeas < len(ideas) {
		ideas = ideas[:nIdeas]
	}
	all := append([]GenConfig{b.gen}, nil...)
	for _, c := range configs {
		gc := parseGen(c)
		if gc.Model != "gpt-6-luna" {
			log.Fatalf("%s: only gpt-6-luna is compared (the owner's rule)", c)
		}
		all = append(all, gc)
	}
	for _, gc := range all {
		b.generate(ctx, gc, ideas, winners)
	}
	saved := b.ideaIDs
	b.ideaIDs = nil
	for _, d := range ideas {
		b.ideaIDs = append(b.ideaIDs, d.ID)
	}
	b.judgeAll(ctx)
	type job struct {
		d        Idea
		platform string
		gc       GenConfig
	}
	var jobs []job
	for _, p := range b.platforms {
		for _, gc := range all[1:] {
			for _, d := range ideas {
				if !b.force && !b.rejudge && readJSON(pairPath("effort", p, winners[p], b.gen.Key(), gc.Key(), d.ID), &PairRecord{}) {
					continue
				}
				jobs = append(jobs, job{d, p, gc})
			}
		}
	}
	log.Printf("model pairwise: %d comparisons", len(jobs))
	parallel(len(jobs), b.workers, func(i int) {
		j := jobs[i]
		if b.meter.OverBudget() {
			return
		}
		var base, other GenRecord
		if !readJSON(genPath(j.platform, winners[j.platform], b.gen.Key(), j.d.ID), &base) || !readJSON(genPath(j.platform, winners[j.platform], j.gc.Key(), j.d.ID), &other) {
			return
		}
		lv, ok1 := b.bestVariant(base)
		rv, ok2 := b.bestVariant(other)
		if !ok1 || !ok2 {
			return
		}
		pr, err := b.compare(ctx, j.d, j.platform, b.gen.Key(), j.gc.Key(), lv, rv)
		if err != nil {
			log.Printf("  model pair %s %s: %v", j.platform, j.gc.Key(), err)
			return
		}
		pr.Gen = winners[j.platform]
		writeJSON(pairPath("effort", j.platform, winners[j.platform], b.gen.Key(), j.gc.Key(), j.d.ID), pr)
	})
	b.ideaIDs = saved
}
