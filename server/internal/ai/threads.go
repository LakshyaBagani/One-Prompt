package ai

import (
	"strings"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// Threads: a conversational post within 500 characters, optionally a
// short chain of follow-up posts, and at most one topic tag (Threads
// supports one tag per post).

const (
	thLimit    = 500
	thMaxTags  = 1
	thMaxChain = 4
)

type threadsGen struct{}

func init() { register(threadsGen{}) }

func (threadsGen) ID() string { return "threads" }

// Versions: the first is production, chosen by the benchmark.
func (threadsGen) Versions() []string { return []string{"plan", "rules", "examples"} }

const thIntro = `You write posts for Threads for one person, from their rough notes, in their voice. Threads reads like a conversation among people who follow each other: casual, direct, a bit personal.`

const thRules = `Write the post like this:
- hook: the first line, which carries the point or the most interesting detail. It should read like the start of something you would tell a friend who works in the same field.
- body: the rest of the post, continuing from the hook without repeating it, in one to three short paragraphs. Contractions and plain words. Hook + body together at most 500 characters including the tag. A question at the end is welcome when it is a real one.
- topicTag: at most one topic tag without the "#" (Threads allows one per post), or an empty string. Prefer none unless a specific topic fits.
- chain: when the notes need more room, 2 to 4 follow-up posts that continue the first one, each at most 500 characters; otherwise an empty list.
- If a link is given, put it once, at the end of the body or the last chain post.
- angle: 2 to 5 words naming the angle. why: one short line on why it works on Threads.
No hashtag lists, no engagement bait, no corporate tone.`

const thExamples = `Two examples of the voice wanted (notes, then one variant). Do not copy their wording; match their plainness.

Notes: "moved background jobs redis -> postgres SKIP LOCKED, 3 days, retries were the hard part, team of 4"
hook: We finally moved our job queue off Redis and onto Postgres.
body: The queue part took an afternoon. Retries and making jobs safe to run twice ate the rest of the 3 days.

For a team of 4, one less thing to keep alive is worth a lot. Anyone else running their queue in Postgres?

Notes: "first conference talk today at pyconf hyderabad, was terrified, 40 people came, slides on observability for small teams"
hook: Gave my first ever conference talk today, at PyConf Hyderabad.
body: I was terrified the whole morning. 40 people turned up to hear me talk about observability for small teams, which still feels unreal.`

const thPlan = `Before writing, fill "plan": every concrete fact in the notes (copied exactly) and who reads this. Use only facts from plan.facts.`

func (threadsGen) System(version string) string {
	parts := []string{thIntro, thRules}
	switch version {
	case "examples":
		parts = append(parts, thExamples)
	case "plan":
		parts = append(parts, thPlan)
	}
	parts = append(parts, noRepeatRule, factRule, humanize.PromptRules(), `Reply with JSON only, matching the schema.`)
	return strings.Join(parts, "\n\n")
}

func (threadsGen) Schema(version string) map[string]any {
	v := sObj([]string{"hook", "body", "topicTag", "chain", "angle", "why"}, map[string]any{
		"angle":    sStr("2-5 words naming the angle"),
		"why":      sStr("one short line: why this angle works on Threads"),
		"hook":     sStr("the first line"),
		"body":     sStr("the rest; hook + body at most 500 characters"),
		"topicTag": sStr("one topic tag without #, or empty"),
		"chain":    sArr(sStr("one follow-up post, at most 500 characters"), "2-4 follow-up posts when needed, otherwise empty"),
	})
	return variantSchema(v, version == "plan")
}

func (threadsGen) Angles() []string {
	return []string{
		"news first: the first line says what happened, casually",
		"detail first: the first line is the moment or detail you would tell a friend first",
		"takeaway first: the first line is the takeaway, and the post ends with a real question to followers",
	}
}

func (threadsGen) StreamFields() []string { return []string{"hook", "body"} }

func (threadsGen) Extra(b Brief) string {
	if Len(b.Idea) > 900 {
		return "The notes are long: add a short chain of follow-up posts.\n"
	}
	return ""
}

func (threadsGen) Parse(raw []byte) ([]Variant, error) {
	ms, err := parseVariants(raw)
	if err != nil {
		return nil, err
	}
	var vs []Variant
	for _, m := range ms {
		v := Variant{Angle: str(m, "angle"), Why: str(m, "why"), Hook: str(m, "hook"), Body: str(m, "body"), Thread: strs(m, "chain"), raw: m}
		if t := str(m, "topicTag"); t != "" {
			v.Hashtags = []string{t}
		}
		if v.Hook == "" && v.Body == "" {
			continue
		}
		vs = append(vs, v)
	}
	return vs, nil
}

func (threadsGen) Raw(v Variant) map[string]any {
	tag := ""
	if len(v.Hashtags) > 0 {
		tag = strings.TrimPrefix(v.Hashtags[0], "#")
	}
	return map[string]any{"angle": v.Angle, "why": v.Why, "hook": v.Hook, "body": v.Body, "topicTag": tag, "chain": toAnySlice(v.Thread)}
}

func (threadsGen) Assemble(v *Variant, b Brief) {
	body, tags := splitTrailingTags(v.Body)
	v.Body = body
	v.Hashtags = normalizeTags(append(v.Hashtags, tags...), -1)
	v.Text = joinParts(v.Hook, v.Body)
	if len(v.Hashtags) > 0 {
		v.Text += " " + strings.Join(v.Hashtags, " ")
	}
	v.CharCount = Len(v.Text)
}

func (threadsGen) Check(v Variant, b Brief) []Problem {
	var ps []Problem
	if v.CharCount > thLimit {
		ps = append(ps, errorf("limit", "The post is %d characters; Threads allows %d.", v.CharCount, thLimit))
	}
	if v.Hook == "" {
		ps = append(ps, errorf("hook.missing", "The first line is empty."))
	}
	ps = append(ps, repetitionProblems(v.Hook, v.Body)...)
	if len(v.Hashtags) > thMaxTags {
		ps = append(ps, errorf("hashtags.count", "%d tags; Threads allows one topic tag per post.", len(v.Hashtags)))
	}
	if tags := inlineTags(v.Hook + "\n" + v.Body); len(tags) > 0 {
		ps = append(ps, errorf("hashtags.inline", "Hashtags inside the text (%s); use at most one topic tag.", strings.Join(tags, " ")))
	}
	if len(v.Thread) > thMaxChain {
		ps = append(ps, errorf("chain.size", "The chain has %d posts; use at most %d.", len(v.Thread), thMaxChain))
	}
	for i, p := range v.Thread {
		if n := Len(p); n > thLimit {
			ps = append(ps, errorf("chain.limit", "Chain post %d is %d characters; each must be at most %d.", i+1, n, thLimit))
		}
	}
	return ps
}

func (threadsGen) Enforce(v *Variant, b Brief) {
	src := b.FactSource()
	v.Hook = plainText(stripInlineTags(cleanProse(v.Hook, b, src)))
	v.Body = plainText(dropRepeatedHook(v.Hook, stripInlineTags(cleanProse(v.Body, b, src))))
	v.Hashtags = normalizeTags(v.Hashtags, thMaxTags)
	if len(v.Thread) > thMaxChain {
		v.Thread = v.Thread[:thMaxChain]
	}
	for i := range v.Thread {
		v.Thread[i] = fitText(cleanProse(v.Thread[i], b, src), thLimit, Len)
	}
	threadsGen{}.Assemble(v, b)
	if v.CharCount > thLimit {
		room := thLimit - Len(v.Hook) - 2 - Len(strings.Join(v.Hashtags, " ")) - 1
		v.Body = fitText(v.Body, room, Len)
		threadsGen{}.Assemble(v, b)
	}
}

func (threadsGen) Prose(v Variant) []string { return append([]string{v.Hook, v.Body}, v.Thread...) }

func (threadsGen) Warnings(Brief) []string { return nil }
