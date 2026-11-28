package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai"
)

// Price is USD per million tokens (OpenAI standard tier, November 2026).
type Price struct{ In, Cached, Out float64 }

// Only gpt-6-luna is used (the owner's rule).
var prices = map[string]Price{
	"gpt-6-luna": {0.10, 0.01, 0.50},
}

func costOf(model string, u ai.Usage, tier string) float64 {
	p, ok := prices[model]
	if !ok {
		log.Printf("no price for model %q; cost counted as 0", model)
		return 0
	}
	c := (float64(u.PromptTokens-u.CachedTokens)*p.In + float64(u.CachedTokens)*p.Cached + float64(u.CompletionTokens)*p.Out) / 1e6
	if tier == "flex" {
		c /= 2
	}
	return c
}

// Meter wraps the real client, prices every call and appends it to the
// spend ledger (out/spend.jsonl) as it happens, so a killed run is still
// accounted for.
type Meter struct {
	inner  ai.Model
	budget float64
	stage  string

	mu    sync.Mutex
	spent float64
	calls int
}

// LedgerEntry is one line of out/spend.jsonl.
type LedgerEntry struct {
	At               time.Time `json:"at"`
	Stage            string    `json:"stage"`
	Model            string    `json:"model"`
	Purpose          string    `json:"purpose"`
	Calls            int       `json:"calls"`
	PromptTokens     int       `json:"promptTokens"`
	CompletionTokens int       `json:"completionTokens"`
	USD              float64   `json:"usd"`
	Note             string    `json:"note,omitempty"`
}

var ledgerMu sync.Mutex

func ledgerPath() string { return filepath.Join(benchDir, "out", "spend.jsonl") }

func appendLedger(e LedgerEntry) {
	ledgerMu.Lock()
	defer ledgerMu.Unlock()
	os.MkdirAll(filepath.Dir(ledgerPath()), 0o755) //nolint:errcheck
	f, err := os.OpenFile(ledgerPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("spend ledger: %v", err)
		return
	}
	defer f.Close()
	raw, _ := json.Marshal(e)
	f.Write(append(raw, '\n')) //nolint:errcheck
}

func (m *Meter) Complete(ctx context.Context, c ai.Call) (*ai.Completion, error) {
	comp, err := m.inner.Complete(ctx, c)
	if err != nil {
		return nil, err
	}
	m.record(c, comp)
	return comp, nil
}

// CompleteStream forwards streaming calls so the bench measures the time
// to the first visible text exactly as production does.
func (m *Meter) CompleteStream(ctx context.Context, c ai.Call, onDelta func(string)) (*ai.Completion, error) {
	sm, ok := m.inner.(ai.Streamer)
	if !ok {
		return m.Complete(ctx, c)
	}
	comp, err := sm.CompleteStream(ctx, c, onDelta)
	if err != nil {
		return nil, err
	}
	m.record(c, comp)
	return comp, nil
}

func (m *Meter) record(c ai.Call, comp *ai.Completion) {
	model := c.Model
	if model == "" {
		model = comp.Model
	}
	cost := costOf(model, comp.Usage, c.ServiceTier)
	m.mu.Lock()
	m.spent += cost
	m.calls++
	m.mu.Unlock()
	appendLedger(LedgerEntry{At: time.Now(), Stage: m.stage, Model: model, Purpose: c.Purpose, Calls: 1,
		PromptTokens: comp.Usage.PromptTokens, CompletionTokens: comp.Usage.CompletionTokens, USD: cost})
}

func (m *Meter) Spent() float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.spent
}

func (m *Meter) Calls() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.calls
}

func (m *Meter) OverBudget() bool { return m.budget > 0 && m.Spent() > m.budget }

// SpendSummary totals the ledger for the report.
type SpendSummary struct {
	TotalUSD float64            `json:"totalUSD"`
	Calls    int                `json:"calls"`
	ByModel  map[string]float64 `json:"byModelUSD"`
	ByStage  map[string]float64 `json:"byStageUSD"`
	Entries  int                `json:"ledgerEntries"`
}

func loadSpend() SpendSummary {
	s := SpendSummary{ByModel: map[string]float64{}, ByStage: map[string]float64{}}
	raw, err := os.ReadFile(ledgerPath())
	if err != nil {
		return s
	}
	for _, line := range strings.Split(string(raw), "\n") {
		var e LedgerEntry
		if strings.TrimSpace(line) == "" || json.Unmarshal([]byte(line), &e) != nil {
			continue
		}
		s.Entries++
		s.TotalUSD += e.USD
		s.Calls += e.Calls
		s.ByModel[e.Model] += e.USD
		s.ByStage[e.Stage] += e.USD
	}
	return s
}
