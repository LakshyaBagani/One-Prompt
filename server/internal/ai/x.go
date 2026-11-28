package ai

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// X: one punchy standalone post within 280 (weighted: URLs 23, emoji 2),
// plus a numbered thread when the notes hold more than one post can carry.
// At most two hashtags.

const (
	xLimit      = 280
	xMaxTags    = 2
	xMaxThread  = 8
	xLongNotes  = 600 // notes longer than this usually need a thread
	xListedNote = 4   // or this many separate points
)

type xGen struct{}

func init() { register(xGen{}) }

func (xGen) ID() string { return "twitter" }

// Versions: the first is production, chosen by the benchmark.
func (xGen) Versions() []string { return []string{"examples", "rules", "plan"} }

const xIntro = `You write posts for X (Twitter) for one person, from their rough notes, in their voice.`

const xRules = `Write the post like this:
- post: one standalone post that carries the main news on its own, at most 280 characters, counting the hashtags you add (a link counts as 23, an emoji as 2). Lead with the sharpest specific point in the notes: a result, a number the notes give, a clear opinion, a surprising detail. One idea, plain words, short sentences. Line breaks are fine. No hashtags inside the post text.
- hashtags: 0 to 2, only when a specific tag helps people find it (for example "#golang"); usually none. They are added at the end of the post.
- thread: when the notes hold more than one post can carry (several steps, lessons or details), a thread of 3 to 7 posts, each starting with "1/N", "2/N" and so on, each at most 280 characters. Post 1 hooks and stands alone, each post adds one new point, and the last one ends with a question or a next step (with the link, if one was given). When the idea fits in one post, an empty list.
- If a link is given, put it once: at the end of the post if it fits, otherwise in the last thread post.
- angle: 2 to 5 words naming the angle. why: one short line on why it works on X.
No engagement bait ("RT if", "Like if", "Follow for more", "Agree?"). No "🧵" or "A thread:" on its own; post 1 must say something.`

const xExamples = `Two examples of the voice wanted (notes, then one variant's post). Do not copy their wording; match their plainness and specificity.

Notes: "moved background jobs redis -> postgres SKIP LOCKED, 3 days, retries were the hard part, team of 4"
post: Moved our job queue from Redis to Postgres with SKIP LOCKED.

Building the queue was the easy part. Retries and making jobs safe to run twice took most of the 3 days.

One less service for a team of 4 to run.

Notes: "first conference talk today at pyconf hyderabad, was terrified, 40 people came, slides on observability for small teams"
post: Gave my first conference talk today at PyConf Hyderabad, on observability for small teams. I was terrified going in, and 40 people came anyway.`

const xPlan = `Before writing, fill "plan": every concrete fact in the notes (copied exactly) and who reads this. Decide from plan.facts whether the idea fits in one post; if not, write a thread. Use only facts from plan.facts.`

func (xGen) System(version string) string {
	parts := []string{xIntro, xRules}
	switch version {
	case "examples":
		parts = append(parts, xExamples)
	case "plan":
		parts = append(parts, xPlan)
	}
	parts = append(parts, noRepeatRule, factRule, humanize.PromptRules(), `Reply with JSON only, matching the schema.`)
	return strings.Join(parts, "\n\n")
}

func (xGen) Schema(version string) map[string]any {
	v := sObj([]string{"post", "thread", "hashtags", "angle", "why"}, map[string]any{
		"angle":    sStr("2-5 words naming the angle"),
		"why":      sStr("one short line: why this angle works on X"),
		"post":     sStr("one standalone post, at most 280 characters including the hashtags"),
		"hashtags": sArr(sStr("one hashtag like #golang"), "0 to 2 hashtags"),
		"thread":   sArr(sStr("one numbered thread post, at most 280 characters"), "3-7 numbered posts when the idea needs a thread, otherwise empty"),
	})
	return variantSchema(v, version == "plan")
}

func (xGen) Angles() []string {
	return []string{
		"news first: the opening words state the result, number or news",
		"problem first: the opening words name the problem or the surprise",
		"takeaway first: the opening words give the writer's clearest takeaway or opinion, grounded in the notes",
	}
}

func (xGen) StreamFields() []string { return []string{"post"} }

func xNeedsThread(b Brief) bool {
	points := 0
	for _, l := range strings.Split(b.Idea, "\n") {
		if l = strings.TrimSpace(l); strings.HasPrefix(l, "-") || strings.HasPrefix(l, "*") || regexp.MustCompile(`^\d+[.)]`).MatchString(l) {
			points++
		}
	}
	return Len(b.Idea) > xLongNotes || points >= xListedNote
}

func (xGen) Extra(b Brief) string {
	if xNeedsThread(b) {
		return "The notes are long: include a thread as well as the single post.\n"
	}
	return "If the idea fits in one post, leave thread empty.\n"
}

func (xGen) Parse(raw []byte) ([]Variant, error) {
	ms, err := parseVariants(raw)
	if err != nil {
		return nil, err
	}
	var vs []Variant
	for _, m := range ms {
		v := Variant{Angle: str(m, "angle"), Why: str(m, "why"), Body: str(m, "post"), Hashtags: strs(m, "hashtags"), Thread: strs(m, "thread"), raw: m}
		if v.Body == "" {
			continue
		}
		vs = append(vs, v)
	}
	return vs, nil
}

func (xGen) Raw(v Variant) map[string]any {
	return map[string]any{"angle": v.Angle, "why": v.Why, "post": v.Body, "hashtags": toAnySlice(v.Hashtags), "thread": toAnySlice(v.Thread)}
}

// Assemble: Body holds the post; Hook is its first sentence (display only).
func (xGen) Assemble(v *Variant, b Brief) {
	body, tags := splitTrailingTags(v.Body)
	v.Body = body
	v.Hashtags = normalizeTags(append(v.Hashtags, tags...), -1)
	if s := humanize.Sentences(firstLine(v.Body)); len(s) > 0 {
		v.Hook = s[0]
	}
	v.Text = v.Body
	var missing []string
	for _, t := range v.Hashtags {
		if !strings.Contains(strings.ToLower(v.Body), strings.ToLower(t)) {
			missing = append(missing, t)
		}
	}
	if len(missing) > 0 {
		v.Text = strings.TrimSpace(v.Body) + " " + strings.Join(missing, " ")
	}
	v.CharCount = XLen(v.Text)
}

var threadPrefix = regexp.MustCompile(`^\s*\d{1,2}\s*/\s*\d{1,2}\b\.?\s*`)

func (xGen) Check(v Variant, b Brief) []Problem {
	var ps []Problem
	if v.CharCount > xLimit {
		ps = append(ps, errorf("limit", "The post is %d characters (X counts links as 23 and emoji as 2); the limit is %d.", v.CharCount, xLimit))
	}
	if len(v.Hashtags) > xMaxTags {
		ps = append(ps, errorf("hashtags.count", "%d hashtags; use at most %d.", len(v.Hashtags), xMaxTags))
	}
	if tags := inlineTags(v.Body); len(tags) > 0 {
		ps = append(ps, warnf("hashtags.inline", "Hashtags inside the post (%s); put them in the hashtags list.", strings.Join(tags, " ")))
	}
	if len(v.Thread) > 0 {
		if len(v.Thread) < 2 || len(v.Thread) > xMaxThread {
			ps = append(ps, errorf("thread.size", "The thread has %d posts; use 3 to 7.", len(v.Thread)))
		}
		for i, p := range v.Thread {
			if n := XLen(p); n > xLimit {
				ps = append(ps, errorf("thread.limit", "Thread post %d is %d characters; each must be at most %d.", i+1, n, xLimit))
			}
			if !threadPrefix.MatchString(p) {
				ps = append(ps, warnf("thread.numbering", "Thread post %d does not start with \"%d/%d\".", i+1, i+1, len(v.Thread)))
			}
		}
	} else if xNeedsThread(b) {
		ps = append(ps, warnf("thread.missing", "The notes hold more than one post can carry; add a thread."))
	}
	for _, l := range b.Links {
		if !strings.Contains(v.Text+strings.Join(v.Thread, " "), l) {
			ps = append(ps, warnf("links.missing", "The link %s is not in the post or the thread.", l))
		}
	}
	return ps
}

func (xGen) Enforce(v *Variant, b Brief) {
	src := b.FactSource()
	v.Body = plainText(stripInlineTags(cleanProse(v.Body, b, src)))
	v.Hashtags = normalizeTags(v.Hashtags, xMaxTags)
	for i := range v.Thread {
		v.Thread[i] = cleanProse(v.Thread[i], b, src)
	}
	if len(v.Thread) > xMaxThread {
		v.Thread = v.Thread[:xMaxThread]
	}
	if len(v.Thread) == 1 { // a one-post "thread" is just a post
		v.Thread = nil
	}
	for i := range v.Thread {
		body := threadPrefix.ReplaceAllString(v.Thread[i], "")
		prefix := fmt.Sprintf("%d/%d ", i+1, len(v.Thread))
		v.Thread[i] = prefix + fitText(body, xLimit-XLen(prefix), XLen)
	}
	xGen{}.Assemble(v, b)
	if v.CharCount > xLimit {
		tags := XLen(v.Text) - XLen(v.Body)
		v.Body = fitText(v.Body, xLimit-tags, XLen)
		xGen{}.Assemble(v, b)
		if v.CharCount > xLimit { // drop the hashtags before cutting further
			v.Hashtags = []string{}
			xGen{}.Assemble(v, b)
		}
	}
}

func (xGen) Prose(v Variant) []string { return append([]string{v.Body}, v.Thread...) }

func (xGen) Warnings(Brief) []string { return nil }
