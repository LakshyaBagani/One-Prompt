package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// The fact check is part of the quality gate: the deterministic checks
// catch invented numbers, links, handles and quotes, and this model pass
// catches the rest (invented results, causes, feelings, habits, people,
// features). Its findings go into the fix pass like any other problem,
// and fixed variants are checked again.

const factCheckSystem = `You check social media drafts against the writer's notes. The notes are the only source of facts.

For each draft, list every claim the notes do not support: an added result, number, name, person, event, feature, date, duration, cause, motive, feeling, habit, plan, lesson or experience. A claim that overstates or changes what the notes say also counts.

These are fine and must not be listed: rewording or summarising what the notes say, the writer's short opinion or reaction, a question to the reader, a call to action, and the platform conventions (hashtags, "link in the first comment").

Quote each unsupported claim briefly. Return an empty list for a draft with none.`

func factCheckSchema() map[string]any {
	item := sObj([]string{"index", "unsupported"}, map[string]any{
		"index":       sInt("draft number, starting at 1"),
		"unsupported": sArr(sStr("a short quote of the unsupported claim and why"), "claims the notes do not support"),
	})
	return sObj([]string{"drafts"}, map[string]any{"drafts": sArr(item, "one entry per draft")})
}

// factCheck returns, for each variant, the claims the notes do not support.
func (e *Engine) factCheck(ctx context.Context, g Generator, vs []Variant, src string, o Options) ([][]string, *Completion, error) {
	var u strings.Builder
	u.WriteString("Notes:\n\"\"\"\n" + strings.TrimSpace(src) + "\n\"\"\"\n")
	for i, v := range vs {
		fmt.Fprintf(&u, "\n=== Draft %d ===\n%s\n", i+1, strings.Join(factProse(g, v), "\n\n"))
	}
	effort := o.FactCheckEffort
	if effort == "" {
		effort = e.FactCheckEffort
	}
	if effort == "" {
		effort = o.ReasoningEffort
	}
	comp, err := e.Model.Complete(ctx, Call{
		System: factCheckSystem, User: u.String(), SchemaName: "factcheck", Schema: factCheckSchema(),
		Model: o.Model, ReasoningEffort: effort, ServiceTier: o.ServiceTier, Purpose: "factcheck", MaxTokens: 3000,
	})
	if err != nil {
		return nil, nil, err
	}
	var out struct {
		Drafts []struct {
			Index       int      `json:"index"`
			Unsupported []string `json:"unsupported"`
		} `json:"drafts"`
	}
	if err := json.Unmarshal([]byte(extractJSON(comp.Text)), &out); err != nil {
		return nil, comp, err
	}
	found := make([][]string, len(vs))
	for _, d := range out.Drafts {
		if d.Index >= 1 && d.Index <= len(vs) {
			for _, c := range d.Unsupported {
				if c = strings.TrimSpace(c); c != "" {
					found[d.Index-1] = append(found[d.Index-1], c)
				}
			}
		}
	}
	return found, comp, nil
}

// factProse is what the model fact check reads: the post itself. Image alt
// text describes an image the checker cannot see, so it is left out (the
// deterministic checks still cover it).
func factProse(g Generator, v Variant) []string {
	var out []string
	for _, p := range nonEmpty(g.Prose(v)) {
		if p != v.AltText {
			out = append(out, p)
		}
	}
	return out
}

func unsupportedProblems(claims []string) []Problem {
	var ps []Problem
	for _, c := range claims {
		ps = append(ps, errorf("fact.unsupported", "Unsupported by the notes: %s. Remove it or say only what the notes say.", c))
	}
	return ps
}

func nonEmpty(ss []string) []string {
	var out []string
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func withoutCode(ps []Problem, code string) []Problem {
	var out []Problem
	for _, p := range ps {
		if p.Code != code {
			out = append(out, p)
		}
	}
	return out
}
