// Command bench compares prompt versions for every platform generator with
// real model calls. It is never run by `go test`. Every call uses
// gpt-6-luna, the production model: the generator, the fix pass, the fact
// check and the judge.
//
//	go run ./internal/ai/bench -stage gen      # generate: platforms x versions x ideas
//	go run ./internal/ai/bench -stage judge    # rubric scores + fact check (LLM judge)
//	go run ./internal/ai/bench -stage pair     # blinded pairwise comparisons between versions
//	go run ./internal/ai/bench -stage effort   # winning prompts at another luna reasoning effort
//	go run ./internal/ai/bench -stage report   # results.json + RESULTS.md
//	go run ./internal/ai/bench -stage try -platforms linkedin -ideas lesson-outage -versions plan
//
// Outputs are cached under internal/ai/bench/out (git-ignored), so a stage
// can be re-run or resumed without paying twice. It reads OPENAI_API_KEY
// from the environment or server/.env.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
	"github.com/LakshyaBagani/One-Prompt/server/internal/config"
)

// Idea is one dataset entry.
type Idea struct {
	ID    string   `json:"id"`
	Kind  string   `json:"kind"`
	Brief ai.Brief `json:"brief"`
}

// GenConfig is a generator setting: "gpt-6-luna@none" writes (and fixes
// and fact-checks) at reasoning effort none; "gpt-6-luna@none+low" writes
// at none and fact-checks at low.
type GenConfig struct {
	Model      string
	Effort     string
	FactEffort string
}

func (g GenConfig) Key() string {
	k := g.Model + "@" + g.Effort
	if g.FactEffort != "" {
		k += "+" + g.FactEffort
	}
	return k
}

func parseGen(s string) GenConfig {
	m, e, _ := strings.Cut(s, "@")
	e, f, _ := strings.Cut(e, "+")
	return GenConfig{Model: m, Effort: e, FactEffort: f}
}

var (
	benchDir = "internal/ai/bench"
	outDir   = filepath.Join(benchDir, "out")
	// The judge is the production model too (owner's rule: always
	// gpt-6-luna), at a higher reasoning effort than the generator. See
	// "Self-judging" in RESULTS.md for how the bias is limited.
	judgeConf = GenConfig{Model: "gpt-6-luna", Effort: "medium"}
)

func main() {
	stage := flag.String("stage", "report", "gen | judge | pair | effort | report | try | all")
	platforms := flag.String("platforms", strings.Join(ai.PlatformOrder, ","), "comma list")
	versions := flag.String("versions", "", "comma list of prompt versions (default: all)")
	ideas := flag.String("ideas", "", "comma list of idea ids (default: all)")
	gen := flag.String("gen", "gpt-6-luna@low", "generator model@reasoning_effort")
	efforts := flag.String("efforts", "gpt-6-luna@medium", "effort stage: luna configs compared with -gen")
	effortIdeas := flag.Int("effort-ideas", 14, "effort stage: how many ideas")
	winners := flag.String("winners", "", "effort stage: platform=version,... (default: from the report)")
	workers := flag.Int("workers", 6, "parallel calls")
	force := flag.Bool("force", false, "ignore cached outputs")
	budget := flag.Float64("budget", 6.0, "stop when this run's spend (USD) passes this")
	prod := flag.String("prod", "gpt-6-luna@none+low", "report: the production setting shown as \"after\" when it was measured")
	rejudge := flag.Bool("rejudge", false, "judge and compare again (keeps cached generations)")
	root := flag.String("root", "", "cache directory to use instead of internal/ai/bench/out (e.g. an archived round)")
	flag.Parse()
	if *root != "" {
		outDir = *root
	}

	if err := config.LoadDotEnv(".env"); err != nil {
		log.Fatal(err)
	}
	key := os.Getenv("OPENAI_API_KEY")
	if key == "" {
		log.Fatal("OPENAI_API_KEY is not set")
	}
	client := ai.NewClient(ai.Config{OpenAIKey: key, OpenAIModel: "gpt-6-luna", Timeout: 180 * time.Second, MaxRetries: 3},
		&http.Client{Timeout: 200 * time.Second})
	if !strings.HasPrefix(*gen, "gpt-6-luna@") {
		log.Fatal("the owner's rule is gpt-6-luna everywhere: use -gen gpt-6-luna@<effort>")
	}
	meter := &Meter{inner: client, budget: *budget, stage: *stage}
	b := &Bench{
		meter: meter, engine: &ai.Engine{Model: meter}, workers: *workers, force: *force,
		platforms: split(*platforms), versions: split(*versions), ideaIDs: split(*ideas), gen: parseGen(*gen), rejudge: *rejudge, prod: parseGen(*prod),
	}
	b.loadDataset()

	ctx := context.Background()
	switch *stage {
	case "gen":
		b.generate(ctx, b.gen, b.selectedIdeas(), nil)
	case "judge":
		b.judgeAll(ctx)
	case "pair":
		b.pairAll(ctx, b.gen)
	case "effort":
		b.modelStage(ctx, split(*efforts), *effortIdeas, parseWinners(*winners))
	case "report":
		b.report()
	case "try":
		b.try(ctx)
	case "all":
		b.generate(ctx, b.gen, b.selectedIdeas(), nil)
		b.judgeAll(ctx)
		b.pairAll(ctx, b.gen)
		b.report() // the ledger is written per call, so the report includes this run
	default:
		log.Fatalf("unknown stage %q", *stage)
	}
	fmt.Printf("\nspend this run: $%.4f (%d calls)\n", meter.Spent(), meter.Calls())
}

func split(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func parseWinners(s string) map[string]string {
	out := map[string]string{}
	for _, kv := range split(s) {
		k, v, _ := strings.Cut(kv, "=")
		out[k] = v
	}
	return out
}

// Bench holds the run state.
type Bench struct {
	meter     *Meter
	engine    *ai.Engine
	workers   int
	force     bool
	rejudge   bool
	prod      GenConfig
	platforms []string
	versions  []string
	ideaIDs   []string
	gen       GenConfig
	dataset   []Idea
}

func (b *Bench) loadDataset() {
	raw, err := os.ReadFile(filepath.Join(benchDir, "dataset.json"))
	if err != nil {
		log.Fatal(err)
	}
	if err := json.Unmarshal(raw, &b.dataset); err != nil {
		log.Fatal(err)
	}
	for i := range b.dataset {
		if err := b.dataset[i].Brief.Normalize(); err != nil {
			log.Fatalf("dataset %s: %v", b.dataset[i].ID, err)
		}
	}
}

func (b *Bench) selectedIdeas() []Idea {
	if len(b.ideaIDs) == 0 {
		return b.dataset
	}
	var out []Idea
	for _, d := range b.dataset {
		for _, id := range b.ideaIDs {
			if d.ID == id {
				out = append(out, d)
			}
		}
	}
	return out
}

func (b *Bench) versionsFor(platform string) []string {
	g, _ := ai.GeneratorFor(platform)
	if len(b.versions) == 0 {
		return g.Versions()
	}
	return b.versions
}

// GenRecord is one cached generation.
type GenRecord struct {
	Idea      string         `json:"idea"`
	Platform  string         `json:"platform"`
	Version   string         `json:"version"`
	Gen       string         `json:"gen"`
	Result    *ai.Result     `json:"result"`
	FirstPass [][]ai.Problem `json:"firstPass"`
	CostUSD   float64        `json:"costUSD"`
	Error     string         `json:"error,omitempty"`
	At        time.Time      `json:"at"`
}

func genPath(platform, version, gen, idea string) string {
	return genPathIn(outDir, platform, version, gen, idea)
}

func genPathIn(root, platform, version, gen, idea string) string {
	return filepath.Join(root, "gen", platform, version, sanitize(gen), idea+".json")
}

func sanitize(s string) string { return strings.NewReplacer("@", "_", "/", "_").Replace(s) }

func readJSON(path string, v any) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(raw, v) == nil
}

func writeJSON(path string, v any) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		log.Fatal(err)
	}
	raw, _ := json.MarshalIndent(v, "", "  ")
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		log.Fatal(err)
	}
}

// generate runs platforms x versions x ideas for one generator config.
// only (platform -> version) restricts the versions per platform.
func (b *Bench) generate(ctx context.Context, gc GenConfig, ideas []Idea, only map[string]string) {
	type job struct {
		idea              Idea
		platform, version string
	}
	var jobs []job
	for _, p := range b.platforms {
		versions := b.versionsFor(p)
		if v, ok := only[p]; ok {
			versions = []string{v}
		}
		for _, v := range versions {
			for _, d := range ideas {
				if !b.force {
					var rec GenRecord
					if readJSON(genPath(p, v, gc.Key(), d.ID), &rec) && rec.Error == "" {
						continue
					}
				}
				jobs = append(jobs, job{d, p, v})
			}
		}
	}
	log.Printf("generate %s: %d jobs", gc.Key(), len(jobs))
	parallel(len(jobs), b.workers, func(i int) {
		j := jobs[i]
		if b.meter.OverBudget() {
			return
		}
		cctx, cancel := context.WithTimeout(ctx, 6*time.Minute)
		defer cancel()
		before := b.meter.Spent()
		// Stream as production does, so the time to the first text is real.
		res, err := b.engine.Stream(cctx, j.platform, j.idea.Brief, ai.Options{Version: j.version, Model: gc.Model, ReasoningEffort: gc.Effort, FactCheckEffort: gc.FactEffort}, func(ai.Event) {})
		rec := GenRecord{Idea: j.idea.ID, Platform: j.platform, Version: j.version, Gen: gc.Key(), Result: res, At: time.Now()}
		if err != nil {
			rec.Error = err.Error()
			log.Printf("  %s/%s/%s: %v", j.platform, j.version, j.idea.ID, err)
		} else {
			for _, v := range res.Variants {
				rec.FirstPass = append(rec.FirstPass, v.Checks.FirstPass)
			}
		}
		rec.CostUSD = b.meter.Spent() - before // approximate under concurrency; exact cost comes from usage
		if res != nil {
			rec.CostUSD = costOf(gc.Model, res.Usage, "")
		}
		writeJSON(genPath(j.platform, j.version, gc.Key(), j.idea.ID), rec)
		if res != nil {
			log.Printf("  %s/%s/%s done (first text %d ms, first variant %d ms, all %d ms, fix=%v)", j.platform, j.version, j.idea.ID, res.FirstTextMs, res.FirstVariantMs, res.LatencyMs, res.FixPass)
		}
	})
}

func latency(r *ai.Result) int64 {
	if r == nil {
		return 0
	}
	return r.LatencyMs
}

func parallel(n, workers int, fn func(i int)) {
	var wg sync.WaitGroup
	ch := make(chan int)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range ch {
				fn(i)
			}
		}()
	}
	for i := 0; i < n; i++ {
		ch <- i
	}
	close(ch)
	wg.Wait()
}

// try prints one generation for a quick look at a prompt.
func (b *Bench) try(ctx context.Context) {
	for _, p := range b.platforms {
		for _, v := range b.versionsFor(p) {
			for _, d := range b.selectedIdeas() {
				res, err := b.engine.Generate(ctx, p, d.Brief, ai.Options{Version: v, Model: b.gen.Model, ReasoningEffort: b.gen.Effort})
				if err != nil {
					fmt.Printf("== %s/%s/%s: %v\n", p, v, d.ID, err)
					continue
				}
				fmt.Printf("\n== %s / %s / %s  (%d ms, fix pass %v, %d calls)\n", p, v, d.ID, res.LatencyMs, res.FixPass, res.Usage.Calls)
				for i, vr := range res.Variants {
					fmt.Printf("\n--- variant %d [%s] passed=%v fixed=%v chars=%d\n", i+1, vr.Angle, vr.Checks.Passed, vr.Checks.Fixed, vr.CharCount)
					if vr.Title != "" {
						fmt.Printf("TITLE: %s\n", vr.Title)
					}
					fmt.Println(vr.Text)
					if vr.FirstComment != "" {
						fmt.Printf("[first comment] %s\n", vr.FirstComment)
					}
					if len(vr.Thread) > 0 {
						fmt.Printf("[thread] %s\n", strings.Join(vr.Thread, "\n         "))
					}
					if vr.AltText != "" {
						fmt.Printf("[alt] %s\n", vr.AltText)
					}
					for _, s := range vr.Subreddits {
						fmt.Printf("[r/%s] %s (fromNotes=%v)\n", s.Name, s.Reason, s.FromNotes)
					}
					for _, pr := range vr.Checks.FirstPass {
						fmt.Printf("  first-pass: %s %s\n", pr.Severity, pr.Message)
					}
					for _, pr := range vr.Checks.Problems {
						fmt.Printf("  final: %s %s\n", pr.Severity, pr.Message)
					}
				}
			}
		}
	}
}

func sortedKeys[M ~map[string]V, V any](m M) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
