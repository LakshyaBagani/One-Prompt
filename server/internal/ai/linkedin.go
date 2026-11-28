package ai

import (
	"fmt"
	"strings"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// LinkedIn: a hook that earns the "…see more" click (the feed shows about
// 200 characters), short paragraphs with white space, one idea, a real
// question or next step at the end, 0-3 hashtags, links moved to the
// first comment, 3,000 characters at most.

const (
	liLimit     = 3000
	liHookLimit = 200
	liMaxTags   = 3
	liComment   = 1250 // LinkedIn comment limit
)

var liLengths = map[string][2]int{"short": {250, 900}, "standard": {800, 1600}, "long": {1500, 2600}}

type linkedin struct{}

func init() { register(linkedin{}) }

func (linkedin) ID() string { return "linkedin" }

// Versions: the first is production, chosen by the benchmark (see
// internal/ai/bench/RESULTS.md).
func (linkedin) Versions() []string { return []string{"rules", "examples", "plan"} }

const liIntro = `You write LinkedIn posts for one person, from their rough notes, in their voice.

How LinkedIn shows a post: the feed shows only the first two or three lines (about 200 characters) before "…see more". Those lines decide whether anyone reads on.`

const liRules = `Write the post like this:
- hook: the first one or two lines, under 200 characters in total. Open with the most specific thing in the notes: a concrete result, a number the notes give, a problem or tension, a decision, or the first moment of a story. It must make sense on its own and make the reader want the next line. Never open with "I'm excited/thrilled/happy/proud to announce/share", "Big news", a definition, a generic question or a quote.
- body: everything after the hook; it continues from the hook and never repeats it. Short paragraphs of one to three short sentences, with a blank line between paragraphs. One clear idea. Use the concrete details from the notes (tools, what broke, what changed, who it is for, how long it took) in plain words. Write in first person when the notes do. No headings, no bold, no "Label: text" lines. A short plain list ("- item") only when the notes really contain a list.
- The last paragraph of the body is either a genuine question the audience can answer from their own experience, or one clear next step (apply, try it, the link in the first comment, message me). Never engagement bait: no "Agree?", "Thoughts?", "Comment YES", "Like if…", "Repost if…", "Tag someone…", "Follow for more".
- hashtags: 0 to 3 specific tags such as "#PostgreSQL" or "#hiring". None is better than generic ones (#Motivation #Success #Innovation). Never put hashtags inside the hook or body.
- firstComment: when links are given, the first comment that holds them, for example "Repo: https://…". LinkedIn shows posts with outside links to fewer people, so links never go in the hook or body (the body may say the link is in the first comment). With no links, an empty string.
- angle: 2 to 5 words naming the angle. why: one short line on why this angle works for this audience.
- charCount: characters in hook + body + hashtags.

Faithfulness comes before length. Do not explain why something happened, what the writer felt, learned, now does or plans, who helped, or what it means for others, unless the notes say it. Do not turn a fact into a bigger one (a fix into "a breakthrough", a talk into "a keynote", a lesson into "everyone should").

Length of hook + body: short about 400-900 characters, standard 900-1,600, long 1,600-2,600, when the notes hold that much material. With thin notes, write a shorter post rather than pad it. Never more than 3,000 with hashtags.
The request names the angle to take; open with a hook that fits it.`

const liExamples = `Two examples of the voice and shape wanted (notes, then one variant). Do not copy their wording or structure; match their plainness and specificity.

Notes: "moved our background jobs from redis to postgres (SKIP LOCKED). took 3 days, mostly retries + making jobs idempotent. one less service to babysit. team of 4. not saying redis is bad, we just didn't need it"
hook: Our background jobs now run on Postgres instead of Redis. That is one less service for a team of four to babysit.
body: The switch took 3 days.

The queue itself was quick to build: workers claim jobs with Postgres's SKIP LOCKED. Most of the time went into retries and making every job safe to run twice.

Redis was never the problem. We just didn't need a separate system for our volume.

If you're on a small team, which piece of infrastructure did you remove last, and how did you know it could go?
hashtags: ["#PostgreSQL", "#Backend"]
firstComment: ""

Notes: "hiring senior frontend eng. react + ts, remote (india timezones). small team, scheduling tool for clinics. we care about accessibility. apply via link" Links: https://example.com/jobs/frontend
hook: We're hiring a senior frontend engineer for our scheduling tool for clinics. React and TypeScript, remote, Indian time zones.
body: We're a small team, so you would work across the whole frontend rather than one corner of it.

We care about accessibility. Experience building accessible React interfaces will count for a lot.

The full role and the application form are in the first comment. If you know someone who would fit, sending this to them would help us a lot.
hashtags: ["#hiring", "#React", "#TypeScript"]
firstComment: "Role and application: https://example.com/jobs/frontend"`

const liPlan = `Before writing, fill "plan": list every concrete fact in the notes (copy numbers and names exactly) and say who reads this and what they get. Then write the variant using only the facts in plan.facts. If plan.facts has no numbers, the posts contain no numbers.`

func (linkedin) System(version string) string {
	parts := []string{liIntro}
	switch version {
	case "examples":
		parts = append(parts, liRules, liExamples)
	case "plan":
		parts = append(parts, liRules, liPlan)
	default:
		parts = append(parts, liRules)
	}
	parts = append(parts, noRepeatRule, factRule, humanize.PromptRules(), `Reply with JSON only, matching the schema.`)
	return strings.Join(parts, "\n\n")
}

func (linkedin) Schema(version string) map[string]any {
	v := sObj([]string{"hook", "body", "hashtags", "firstComment", "angle", "why", "charCount"}, map[string]any{
		"angle":        sStr("2-5 words naming the angle"),
		"why":          sStr("one short line: why this angle works for this audience"),
		"hook":         sStr("first one or two lines, under 200 characters, shown before '…see more'"),
		"body":         sStr("the rest of the post after the hook (never repeat the hook): short paragraphs separated by blank lines, ending with a real question or a next step; no hashtags, no links"),
		"hashtags":     sArr(sStr("one hashtag like #PostgreSQL"), "0 to 3 specific hashtags"),
		"firstComment": sStr("the first comment holding the links, or empty when there are no links"),
		"charCount":    sInt("characters in hook + body + hashtags"),
	})
	return variantSchema(v, version == "plan")
}

func (linkedin) Angles() []string {
	return []string{
		"news first: the first sentence states the outcome or the news itself (what changed, shipped or is being announced)",
		"problem first: the first sentence names the problem, mistake, tension or decision, before saying what happened",
		"detail first: the first sentence is one concrete detail from the notes a reader can picture (a number, a name, a moment), then the story in order",
	}
}

func (linkedin) StreamFields() []string { return []string{"hook", "body"} }

func (linkedin) Extra(b Brief) string {
	r := liLengths[b.Length]
	s := fmt.Sprintf("Length: %s (hook + body about %d-%d characters)\n", b.Length, r[0], r[1])
	if len(b.Links) > 0 {
		s += "Put the links in firstComment only, never in the hook or body.\n"
	}
	return s
}

func (linkedin) Parse(raw []byte) ([]Variant, error) {
	ms, err := parseVariants(raw)
	if err != nil {
		return nil, err
	}
	var vs []Variant
	for _, m := range ms {
		v := Variant{Angle: str(m, "angle"), Why: str(m, "why"), Hook: str(m, "hook"), Body: str(m, "body"),
			Hashtags: strs(m, "hashtags"), FirstComment: str(m, "firstComment"), raw: m}
		if v.Hook == "" && v.Body == "" {
			continue
		}
		vs = append(vs, v)
	}
	return vs, nil
}

func (linkedin) Raw(v Variant) map[string]any {
	return map[string]any{"angle": v.Angle, "why": v.Why, "hook": v.Hook, "body": v.Body,
		"hashtags": toAnySlice(v.Hashtags), "firstComment": v.FirstComment, "charCount": v.CharCount}
}

func (linkedin) Assemble(v *Variant, b Brief) {
	body, tags := splitTrailingTags(v.Body)
	v.Body = body
	v.Hashtags = normalizeTags(append(v.Hashtags, tags...), -1)
	v.Text = joinParts(v.Hook, v.Body, strings.Join(v.Hashtags, " "))
	v.CharCount = Len(v.Text)
}

func joinParts(parts ...string) string {
	var keep []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			keep = append(keep, p)
		}
	}
	return strings.Join(keep, "\n\n")
}

func (linkedin) Check(v Variant, b Brief) []Problem {
	var ps []Problem
	if v.CharCount > liLimit {
		ps = append(ps, errorf("limit", "The post is %d characters; LinkedIn allows %d.", v.CharCount, liLimit))
	}
	if v.Hook == "" {
		ps = append(ps, errorf("hook.missing", "The hook is empty."))
	} else if n := Len(v.Hook); n > liHookLimit {
		ps = append(ps, errorf("hook.length", "The hook is %d characters; keep the first one or two lines under %d so they show before \"…see more\".", n, liHookLimit))
	}
	if strings.Count(strings.TrimSpace(v.Hook), "\n") > 1 {
		ps = append(ps, warnf("hook.lines", "The hook runs over more than two lines."))
	}
	if v.Body == "" {
		ps = append(ps, errorf("body.missing", "The body is empty."))
	} else {
		ps = append(ps, repetitionProblems(v.Hook, v.Body)...)
	}
	if len(v.Hashtags) > liMaxTags {
		ps = append(ps, errorf("hashtags.count", "%d hashtags; use at most %d specific ones.", len(v.Hashtags), liMaxTags))
	}
	if tags := inlineTags(v.Hook + "\n" + v.Body); len(tags) > 0 {
		ps = append(ps, errorf("hashtags.inline", "Hashtags inside the text (%s); move them to the hashtags list.", strings.Join(tags, " ")))
	}
	for _, l := range b.Links {
		if strings.Contains(v.Hook+v.Body, l) {
			ps = append(ps, errorf("links.inline", "The link %s is in the post; move it to firstComment (LinkedIn shows posts with outside links to fewer people).", l))
		}
		if !strings.Contains(v.FirstComment, l) {
			ps = append(ps, errorf("links.comment", "firstComment must contain the link %s.", l))
		}
	}
	if Len(v.FirstComment) > liComment {
		ps = append(ps, errorf("comment.length", "The first comment is %d characters; LinkedIn comments allow %d.", Len(v.FirstComment), liComment))
	}
	r := liLengths[b.Length]
	n := Len(joinParts(v.Hook, v.Body))
	// Thin notes make a shorter post: asking for more length then only
	// produces padding or invented detail, so a shortfall is an error only
	// when the notes hold at least the target length of material.
	thin := Len(b.Idea) < r[0]
	switch {
	case n > r[1]*11/10, n < r[0]*6/10 && !thin:
		ps = append(ps, errorf("length.target", "Hook + body is %d characters; a %s post should be about %d-%d.", n, b.Length, r[0], r[1]))
	case n < r[0] || n > r[1]:
		ps = append(ps, warnf("length.target", "Hook + body is %d characters; a %s post is usually %d-%d.", n, b.Length, r[0], r[1]))
	}
	paras := paragraphs(v.Body)
	for _, p := range paras {
		if strings.HasPrefix(p, "- ") || strings.HasPrefix(p, "• ") {
			continue
		}
		sents := len(humanize.Sentences(strings.ReplaceAll(p, "\n", " ")))
		switch {
		case sents > 4 || Len(p) > 450:
			ps = append(ps, errorf("paragraph.long", "A paragraph has %d sentences (%d characters); split it into paragraphs of one to three short sentences.", sents, Len(p)))
		case sents > 3 || Len(p) > 320:
			ps = append(ps, warnf("paragraph.long", "A paragraph has %d sentences; LinkedIn paragraphs read best at one to three.", sents))
		}
	}
	if b.Length != "short" && len(paras) < 3 {
		ps = append(ps, warnf("whitespace", "The body has %d paragraph(s); use short paragraphs with blank lines between them.", len(paras)))
	}
	if len(paras) > 0 && !hasQuestionOrStep(paras[len(paras)-1]) {
		ps = append(ps, warnf("ending", "End with a genuine question or one clear next step."))
	}
	if firstPerson(b.Idea) && !firstPerson(v.Text) {
		ps = append(ps, warnf("voice", "The notes are in first person; write the post in first person too."))
	}
	return ps
}

func (linkedin) Enforce(v *Variant, b Brief) {
	src := b.FactSource()
	v.Hook = plainText(cleanProse(v.Hook, b, src))
	v.Body = plainText(cleanProse(v.Body, b, src))
	v.FirstComment = cleanProse(v.FirstComment, b, src)
	if len(b.Links) > 0 {
		v.Hook = removeLinks(v.Hook, b.Links)
		v.Body = removeLinks(v.Body, b.Links)
		for _, l := range b.Links {
			if !strings.Contains(v.FirstComment, l) {
				v.FirstComment = strings.TrimSpace(v.FirstComment + "\n" + l)
			}
		}
	}
	v.Hook = stripInlineTags(v.Hook)
	v.Body = dropRepeatedHook(v.Hook, stripInlineTags(v.Body))
	v.Hashtags = normalizeTags(v.Hashtags, liMaxTags)
	v.Hook, v.Body = splitHook(v.Hook, v.Body, liHookLimit)
	v.FirstComment = Truncate(v.FirstComment, liComment)
	linkedin{}.Assemble(v, b)
	if v.CharCount > liLimit {
		room := liLimit - Len(v.Hook) - Len(strings.Join(v.Hashtags, " ")) - 4
		v.Body = fitText(v.Body, room, Len)
		linkedin{}.Assemble(v, b)
	}
}

// stripInlineTags turns "#Word" inside prose into "Word".
func stripInlineTags(s string) string {
	return hashtagRe.ReplaceAllStringFunc(s, func(t string) string { return t[1:] })
}

func (linkedin) Prose(v Variant) []string { return []string{v.Hook, v.Body, v.FirstComment} }

func (linkedin) Warnings(Brief) []string { return nil }
