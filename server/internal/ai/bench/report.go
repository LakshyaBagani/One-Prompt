package main

import (
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
)

// Agg is the score of one (platform, prompt version, generator) cell.
type Agg struct {
	Platform string `json:"platform"`
	Version  string `json:"version"`
	Gen      string `json:"gen"`
	Outputs  int    `json:"outputs"`
	Errors   int    `json:"errors"`
	Judged   int    `json:"judged"`

	// Automatic checks.
	AutoPassTop       float64 `json:"autoPassTop"`       // top variant passes the gate and has no unsupported claim
	GatePassAll       float64 `json:"gatePassAll"`       // share of all variants passing the final gate
	FirstPassAll      float64 `json:"firstPassAll"`      // share of variants passing before the fix pass
	FixPassRate       float64 `json:"fixPassRate"`       // share of outputs that needed a fix pass
	DetectorHitsFirst float64 `json:"detectorHitsFirst"` // humanizer findings per variant before the fix pass
	DetectorHitsFinal float64 `json:"detectorHitsFinal"`
	LimitOK           float64 `json:"limitOK"`
	HookOK            float64 `json:"hookOK"`
	HashtagsOK        float64 `json:"hashtagsOK"`
	Unsupported       float64 `json:"unsupportedRate"` // variants with at least one unsupported claim (LLM fact check)
	DetFactErrors     float64 `json:"detFactErrorsFirst"`

	// LLM judge.
	JudgeMean    float64            `json:"judgeMean"`    // mean over all variants and criteria
	JudgeBest    float64            `json:"judgeBest"`    // mean of each output's best variant
	CriteriaMean map[string]float64 `json:"criteriaMean"` // per criterion, all variants

	// Pairwise.
	Wins    float64 `json:"wins"`
	Losses  float64 `json:"losses"`
	Ties    float64 `json:"ties"`
	WinRate float64 `json:"winRate"` // (wins + ties/2) / games

	CostPerOutput float64 `json:"costPerOutputUSD"`
	// Latency: first streamed text, first checked variant, all variants.
	FirstTextP50    int64 `json:"firstTextP50ms"`
	FirstTextP95    int64 `json:"firstTextP95ms"`
	FirstVariantP50 int64 `json:"firstVariantP50ms"`
	FirstVariantP95 int64 `json:"firstVariantP95ms"`
	LatencyP50      int64 `json:"allVariantsP50ms"`
	LatencyP95      int64 `json:"allVariantsP95ms"`
}

// Results is results.json.
type Results struct {
	Generator   string                       `json:"generator"`
	Judge       string                       `json:"judge"`
	Dataset     int                          `json:"datasetSize"`
	Versions    []Agg                        `json:"versions"`
	Winners     map[string]string            `json:"winners"`
	WinnerWhy   map[string]string            `json:"winnerWhy"`
	HeadToHead  map[string]map[string]string `json:"headToHead"`  // platform -> "a vs b" -> "w-l-t"
	Efforts     []Agg                        `json:"efforts"`     // the winning prompt at other luna reasoning efforts
	EffortPairs map[string]map[string]string `json:"effortPairs"` // platform -> gen -> "w-l-t vs baseline"
	Spend       SpendSummary                 `json:"spend"`
}

var hookLimits = map[string]int{"linkedin": 200, "instagram": 125}
var tagRanges = map[string][2]int{"linkedin": {0, 3}, "twitter": {0, 2}, "threads": {0, 1}, "instagram": {3, 8}, "reddit": {0, 0}}
var limits = map[string]int{"linkedin": 3000, "twitter": 280, "threads": 500, "instagram": 2200, "reddit": 40000}

func (b *Bench) aggregate(platform, version, gen string, ideas []Idea) Agg {
	return b.aggregateIn(outDir, platform, version, gen, ideas)
}

// pct50/95 of a sample (nearest rank).
func percentile(xs []int64, p float64) int64 {
	if len(xs) == 0 {
		return 0
	}
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	i := int(math.Ceil(p*float64(len(xs)))) - 1
	return xs[max(0, min(i, len(xs)-1))]
}

func (b *Bench) aggregateIn(root, platform, version, gen string, ideas []Idea) Agg {
	a := Agg{Platform: platform, Version: version, Gen: gen, CriteriaMean: map[string]float64{}}
	var variants, judgedVariants, judgedOutputs float64
	var lat, firstText, firstVariant []int64
	var cost float64
	for _, d := range ideas {
		var r GenRecord
		if !readJSON(genPathIn(root, platform, version, gen, d.ID), &r) {
			continue
		}
		a.Outputs++
		if r.Error != "" || r.Result == nil {
			a.Errors++
			continue
		}
		res := r.Result
		lat = append(lat, res.LatencyMs)
		if res.FirstTextMs > 0 {
			firstText = append(firstText, res.FirstTextMs)
		}
		fv := res.FirstVariantMs
		if fv == 0 { // the batch pipeline returned every variant at once
			fv = res.LatencyMs
		}
		firstVariant = append(firstVariant, fv)
		cost += r.CostUSD
		if res.FixPass {
			a.FixPassRate++
		}
		var jr JudgeRecord
		judged := readJSON(judgePathIn(root, platform, version, gen, d.ID), &jr) && len(jr.Variants) == len(res.Variants)
		if judged {
			a.Judged++
			judgedOutputs++
		}
		for i, v := range res.Variants {
			variants++
			if v.Checks.Passed {
				a.GatePassAll++
			}
			if i < len(r.FirstPass) && !ai.Fails(r.FirstPass[i]) {
				a.FirstPassAll++
			}
			if i < len(r.FirstPass) {
				for _, p := range r.FirstPass[i] {
					if strings.HasPrefix(p.Code, "humanize.") {
						a.DetectorHitsFirst++
					}
					if strings.HasPrefix(p.Code, "fact.") {
						a.DetFactErrors++
					}
				}
			}
			for _, p := range v.Checks.Problems {
				if strings.HasPrefix(p.Code, "humanize.") {
					a.DetectorHitsFinal++
				}
			}
			n := v.CharCount
			if platform == "twitter" {
				n = ai.XLen(v.Text)
			}
			if n <= limits[platform] && (platform != "reddit" || ai.Len(v.Title) <= ai.RedditTitleLimit) {
				a.LimitOK++
			}
			if hl, ok := hookLimits[platform]; !ok || ai.Len(v.Hook) <= hl {
				a.HookOK++
			}
			if tr := tagRanges[platform]; len(v.Hashtags) >= tr[0] && len(v.Hashtags) <= tr[1] {
				a.HashtagsOK++
			}
			if judged {
				js := jr.Variants[i]
				judgedVariants++
				a.JudgeMean += js.Mean
				for _, c := range Criteria {
					a.CriteriaMean[c] += float64(js.Scores[c])
				}
				if len(js.Unsupported) > 0 {
					a.Unsupported++
				}
			}
		}
		if judged && len(res.Variants) > 0 {
			a.JudgeBest += jr.Variants[jr.Best].Mean
			top := res.Variants[0]
			if top.Checks.Passed && len(jr.Variants[0].Unsupported) == 0 {
				a.AutoPassTop++
			}
		}
	}
	ok := float64(a.Outputs - a.Errors)
	div := func(x, n float64) float64 {
		if n == 0 {
			return 0
		}
		return x / n
	}
	a.FixPassRate = div(a.FixPassRate, ok)
	a.GatePassAll = div(a.GatePassAll, variants)
	a.FirstPassAll = div(a.FirstPassAll, variants)
	a.DetectorHitsFirst = div(a.DetectorHitsFirst, variants)
	a.DetectorHitsFinal = div(a.DetectorHitsFinal, variants)
	a.DetFactErrors = div(a.DetFactErrors, variants)
	a.LimitOK = div(a.LimitOK, variants)
	a.HookOK = div(a.HookOK, variants)
	a.HashtagsOK = div(a.HashtagsOK, variants)
	a.Unsupported = div(a.Unsupported, judgedVariants)
	a.JudgeMean = div(a.JudgeMean, judgedVariants)
	a.JudgeBest = div(a.JudgeBest, judgedOutputs)
	a.AutoPassTop = div(a.AutoPassTop, judgedOutputs)
	for _, c := range Criteria {
		a.CriteriaMean[c] = div(a.CriteriaMean[c], judgedVariants)
	}
	a.CostPerOutput = div(cost, ok)
	a.LatencyP50, a.LatencyP95 = percentile(lat, 0.5), percentile(lat, 0.95)
	a.FirstTextP50, a.FirstTextP95 = percentile(firstText, 0.5), percentile(firstText, 0.95)
	a.FirstVariantP50, a.FirstVariantP95 = percentile(firstVariant, 0.5), percentile(firstVariant, 0.95)
	return a
}

func (b *Bench) pairsFor(kind, platform, gen string) []PairRecord {
	var out []PairRecord
	matches, _ := filepath.Glob(filepath.Join(outDir, "pair", kind, platform, sanitize(gen), "*", "*.json"))
	for _, m := range matches {
		var pr PairRecord
		if readJSON(m, &pr) {
			out = append(out, pr)
		}
	}
	return out
}

func (b *Bench) buildResults() Results {
	res := Results{Generator: b.gen.Key(), Judge: judgeConf.Key(), Dataset: len(b.dataset),
		Winners: map[string]string{}, WinnerWhy: map[string]string{}, HeadToHead: map[string]map[string]string{}, EffortPairs: map[string]map[string]string{}}
	for _, p := range b.platforms {
		g, _ := ai.GeneratorFor(p)
		cells := map[string]*Agg{}
		for _, v := range g.Versions() {
			a := b.aggregate(p, v, b.gen.Key(), b.dataset)
			if a.Outputs == 0 {
				continue
			}
			cells[v] = &a
		}
		h2h := map[string][3]int{}
		for _, pr := range b.pairsFor("versions", p, b.gen.Key()) {
			l, r := cells[pr.Left], cells[pr.Right]
			if l == nil || r == nil {
				continue
			}
			key := pr.Left + " vs " + pr.Right
			s := h2h[key]
			switch pr.Winner {
			case pr.Left:
				l.Wins++
				r.Losses++
				s[0]++
			case pr.Right:
				r.Wins++
				l.Losses++
				s[1]++
			default:
				l.Ties++
				r.Ties++
				s[2]++
			}
			h2h[key] = s
		}
		res.HeadToHead[p] = map[string]string{}
		for k, s := range h2h {
			res.HeadToHead[p][k] = fmt.Sprintf("%d-%d-%d", s[0], s[1], s[2])
		}
		// The owner's latency target is a first variant in about 5 s, so a
		// version whose first variant (p50) is slower than 6 s and more
		// than 25% slower than the fastest version is not eligible.
		fastest := int64(math.MaxInt64)
		for _, a := range cells {
			if a.FirstVariantP50 > 0 && a.FirstVariantP50 < fastest {
				fastest = a.FirstVariantP50
			}
		}
		fastEnough := func(a *Agg) bool {
			return a.FirstVariantP50 <= 6000 || float64(a.FirstVariantP50) <= 1.25*float64(fastest)
		}
		best := ""
		for _, v := range g.Versions() {
			a := cells[v]
			if a == nil {
				continue
			}
			if games := a.Wins + a.Losses + a.Ties; games > 0 {
				a.WinRate = (a.Wins + a.Ties/2) / games
			}
			res.Versions = append(res.Versions, *a)
			if !fastEnough(a) {
				continue
			}
			if best == "" || better(a, cells[best]) {
				best = v
			}
		}
		if best != "" {
			w := cells[best]
			res.Winners[p] = best
			res.WinnerWhy[p] = fmt.Sprintf("pairwise win rate %.0f%%, judge best-variant mean %.2f, top variant passes all checks on %.0f%% of ideas, first variant %d ms p50",
				100*w.WinRate, w.JudgeBest, 100*w.AutoPassTop, w.FirstVariantP50)
		}
		// Model comparison on the winning prompt.
		if best != "" {
			gens := map[string]bool{}
			matches, _ := filepath.Glob(filepath.Join(outDir, "gen", p, best, "*"))
			for _, m := range matches {
				gens[filepath.Base(m)] = true
			}
			modelIdeas := b.modelIdeas(p, best)
			for _, gk := range sortedKeys(gens) {
				model, effort, _ := strings.Cut(gk, "_") // gpt-6-luna_none-low -> gpt-6-luna@none+low
				gen := model + "@" + strings.Replace(effort, "-", "+", 1)
				a := b.aggregate(p, best, gen, modelIdeas)
				if a.Outputs == 0 {
					continue
				}
				var w, l, t int
				for _, pr := range b.pairsFor("effort", p, best) {
					if pr.Right != gen {
						continue
					}
					switch pr.Winner {
					case pr.Right:
						w++
					case pr.Left:
						l++
					default:
						t++
					}
				}
				if gen != b.gen.Key() {
					if res.EffortPairs[p] == nil {
						res.EffortPairs[p] = map[string]string{}
					}
					res.EffortPairs[p][gen] = fmt.Sprintf("%d-%d-%d", w, l, t)
					if games := float64(w + l + t); games > 0 {
						a.WinRate = (float64(w) + float64(t)/2) / games
					}
				}
				res.Efforts = append(res.Efforts, a)
			}
		}
	}
	res.Spend = loadSpend()
	return res
}

// modelIdeas is the subset of ideas that every model was run on.
func (b *Bench) modelIdeas(platform, version string) []Idea {
	var out []Idea
	for _, d := range b.dataset {
		matches, _ := filepath.Glob(filepath.Join(outDir, "gen", platform, version, "*", d.ID+".json"))
		if len(matches) > 1 {
			out = append(out, d)
		}
	}
	if len(out) == 0 {
		return b.dataset
	}
	return out
}

// better ranks versions: pass the automatic checks first, then the
// pairwise win rate, then the judge. (Versions too slow to stream a first
// variant in time are excluded before this; see fastEnough.)
func better(a, c *Agg) bool {
	aOK, cOK := a.AutoPassTop >= 0.9, c.AutoPassTop >= 0.9
	if aOK != cOK {
		return aOK
	}
	if math.Abs(a.WinRate-c.WinRate) > 0.02 {
		return a.WinRate > c.WinRate
	}
	return a.JudgeBest > c.JudgeBest
}

func (b *Bench) winnersFromReport() map[string]string {
	r := b.buildResults()
	if len(r.Winners) == 0 {
		log.Fatal("no winners yet: run gen, judge and pair first, or pass -winners")
	}
	return r.Winners
}

func pct(f float64) string { return fmt.Sprintf("%.0f%%", 100*f) }

func (b *Bench) report() {
	r := b.buildResults()
	writeJSON(filepath.Join(benchDir, "results.json"), r)
	var s strings.Builder
	s.WriteString("# Generator benchmark results\n\n")
	s.WriteString("Generated by `go run ./internal/ai/bench -stage report` from the cached runs. The reasoning behind the prompt changes and sample outputs are in [NOTES.md](NOTES.md).\n\n")
	fmt.Fprintf(&s, "- Dataset: %d ideas ([dataset.json](dataset.json)), written as messy user notes.\n", r.Dataset)
	fmt.Fprintf(&s, "- Every call uses `gpt-6-luna`, the production model. Generator `%s` (model@reasoning effort), judge `%s`.\n", r.Generator, r.Judge)
	fmt.Fprintf(&s, "- Each output is the full production pipeline: generate, deterministic gate, model fact check, one fix pass, re-check, enforcement.\n")
	fmt.Fprintf(&s, "- API spend across every bench run, from the per-call ledger (out/spend.jsonl): **$%.4f over %d calls**", r.Spend.TotalUSD, r.Spend.Calls)
	if sol := r.Spend.ByModel["gpt-6.2-sol"]; sol > 0 {
		fmt.Fprintf(&s, ", of which $%.4f was the gpt-6.2-sol judge of rounds 1 and 2, before the owner set gpt-6-luna for every call (all later calls are luna)", sol)
	}
	s.WriteString(".\n\n")
	s.WriteString("**Self-judging.** The judge is the same model as the generator, so it may favour its own phrasing and miss its own mistakes. These limit that bias:\n\n")
	s.WriteString("- Winners come from **blinded pairwise comparisons**. Each pair is asked twice with the order swapped (the first order is random), and a win counts only when both orders agree; a split verdict is a tie.\n")
	s.WriteString("- **Deterministic gate metrics** (limits, hook length, hashtags, humanizer detector hits, invented numbers, links, handles and quotes, repetition) do not depend on any model.\n")
	s.WriteString("- A version that passes the automatic checks on at least 90% of ideas (target 95%) ranks above one that does not, whatever its pairwise record, and a version must stream its first variant within about 6 s to be eligible.\n")
	s.WriteString("- The production fact check and the judge's fact check use different prompts, but they are the same model, so the unsupported-claim rate below is likely an underestimate. NOTES.md adds a manual review of LinkedIn outputs against the notes.\n")
	s.WriteString("- Rubric scores (1-10) are reported but only break ties.\n\n")
	s.WriteString("Columns: **auto** = the top variant passes every gate check and the judge's fact check found no unsupported claim; **gate** = share of all variants passing the final gate; **1st pass** = share passing before the fix pass; **hits** = humanizer detector findings per variant before / after the fix pass; **unsup.** = variants with an unsupported claim (judge's fact check); **judge** = mean rubric score over all variants / of the best variant; **win** = pairwise win rate against the other versions (wins + ties/2).\n\n")
	before := b.beforeResults()
	if len(before) > 0 {
		s.WriteString("## Speed: before and after\n\n")
		s.WriteString("Before: round 3, one call returning every variant, then the fact check, one fix pass for the failing variants and a re-check, all in sequence, at reasoning effort low (the winning prompt per platform at the time). After: one streamed call per variant, all in parallel, each variant checked and fixed on its own and sent as soon as it is ready; production writes at effort none and fact-checks at low (`gpt-6-luna@none+low`). Times are milliseconds per idea, measured by the benchmark client over the network to the OpenAI API with 8 to 16 requests in flight; the batch pipeline shows nothing until every variant is done. Quality columns as defined above.\n\n")
		s.WriteString("| platform | prompt | first text p50 / p95 | first variant p50 / p95 | all variants p50 / p95 | auto | gate | unsup. | judge best | human |\n|---|---|---|---|---|---|---|---|---|---|\n")
		for _, p := range b.platforms {
			bf, ok := before[p]
			if !ok {
				continue
			}
			fmt.Fprintf(&s, "| %s, before | %s, `gpt-6-luna@low` | n/a | %d / %d | %d / %d | %s | %s | %s | %.2f | %.1f |\n", ai.Platforms[p].Name, bf.Version,
				bf.FirstVariantP50, bf.FirstVariantP95, bf.LatencyP50, bf.LatencyP95, pct(bf.AutoPassTop), pct(bf.GatePassAll), pct(bf.Unsupported), bf.JudgeBest, bf.CriteriaMean["human"])
			// "After" is the production setting when it was measured on the
			// winning prompt, otherwise the benchmark's generator setting.
			a := b.aggregate(p, r.Winners[p], b.prod.Key(), b.dataset)
			if a.Outputs == 0 || a.Judged == 0 {
				for _, v := range r.Versions {
					if v.Platform == p && v.Version == r.Winners[p] {
						a = v
					}
				}
			}
			fmt.Fprintf(&s, "| %s, after | %s, `%s` | %d / %d | %d / %d | %d / %d | %s | %s | %s | %.2f | %.1f |\n", ai.Platforms[p].Name, a.Version, a.Gen,
				a.FirstTextP50, a.FirstTextP95, a.FirstVariantP50, a.FirstVariantP95, a.LatencyP50, a.LatencyP95, pct(a.AutoPassTop), pct(a.GatePassAll), pct(a.Unsupported), a.JudgeBest, a.CriteriaMean["human"])
		}
		s.WriteString("\n")
	}
	for _, p := range b.platforms {
		fmt.Fprintf(&s, "## %s\n\n", ai.Platforms[p].Name)
		s.WriteString("| version | auto | gate | 1st pass | hits | unsup. | judge (all / best) | hook | clarity | specific | voice | human | cta | win | W-L-T | first text p50 | first variant p50 / p95 | all p50 / p95 | $/post |\n")
		s.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
		for _, a := range r.Versions {
			if a.Platform != p {
				continue
			}
			mark := ""
			if r.Winners[p] == a.Version {
				mark = " **(winner)**"
			}
			c := a.CriteriaMean
			fmt.Fprintf(&s, "| %s%s | %s | %s | %s | %.2f / %.2f | %s | %.2f / %.2f | %.1f | %.1f | %.1f | %.1f | %.1f | %.1f | %s | %.0f-%.0f-%.0f | %d | %d / %d | %d / %d | %.4f |\n",
				a.Version, mark, pct(a.AutoPassTop), pct(a.GatePassAll), pct(a.FirstPassAll), a.DetectorHitsFirst, a.DetectorHitsFinal, pct(a.Unsupported),
				a.JudgeMean, a.JudgeBest, c["hook"], c["clarity"], c["specificity"], c["voice"], c["human"], c["cta"], pct(a.WinRate), a.Wins, a.Losses, a.Ties,
				a.FirstTextP50, a.FirstVariantP50, a.FirstVariantP95, a.LatencyP50, a.LatencyP95, a.CostPerOutput)
		}
		if h := r.HeadToHead[p]; len(h) > 0 {
			s.WriteString("\nHead to head (wins-losses-ties for the first version; a split verdict across the two orders is a tie): ")
			var parts []string
			for _, k := range sortedKeys(h) {
				parts = append(parts, fmt.Sprintf("%s %s", k, h[k]))
			}
			s.WriteString(strings.Join(parts, "; ") + "\n")
		}
		if w := r.Winners[p]; w != "" {
			fmt.Fprintf(&s, "\nWinner: **%s** (%s).\n", w, r.WinnerWhy[p])
		}
		var efforts []Agg
		for _, a := range r.Efforts {
			if a.Platform == p {
				efforts = append(efforts, a)
			}
		}
		if len(efforts) > 1 {
			fmt.Fprintf(&s, "\nReasoning effort on the winning prompt (%d ideas):\n\n", efforts[0].Outputs)
			s.WriteString("| generator | auto | gate | unsup. | judge (all / best) | human | vs baseline (W-L-T) | first text p50 | first variant p50 / p95 | all p50 / p95 | $/post |\n|---|---|---|---|---|---|---|---|---|---|---|\n")
			for _, a := range efforts {
				vs := "baseline"
				if a.Gen != r.Generator {
					vs = r.EffortPairs[p][a.Gen]
				}
				fmt.Fprintf(&s, "| `%s` | %s | %s | %s | %.2f / %.2f | %.1f | %s | %d | %d / %d | %d / %d | %.4f |\n",
					a.Gen, pct(a.AutoPassTop), pct(a.GatePassAll), pct(a.Unsupported), a.JudgeMean, a.JudgeBest, a.CriteriaMean["human"], vs,
					a.FirstTextP50, a.FirstVariantP50, a.FirstVariantP95, a.LatencyP50, a.LatencyP95, a.CostPerOutput)
			}
		}
		s.WriteString("\n")
	}
	if err := os.WriteFile(filepath.Join(benchDir, "RESULTS.md"), []byte(s.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Print(s.String())
}

// beforeResults scores the archived round-3 batch run (the pipeline
// before parallel, streamed variants) on each platform's winning prompt
// at the time, for the before/after table.
func (b *Bench) beforeResults() map[string]Agg {
	root := filepath.Join(outDir, "round3-batch")
	var old Results
	if !readJSON(filepath.Join(root, "results.json"), &old) {
		return nil
	}
	out := map[string]Agg{}
	for p, v := range old.Winners {
		a := b.aggregateIn(root, p, v, "gpt-6-luna@low", b.dataset)
		if a.Outputs > 0 {
			out[p] = a
		}
	}
	return out
}
