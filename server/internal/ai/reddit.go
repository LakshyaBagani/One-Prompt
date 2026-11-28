package ai

import (
	"regexp"
	"strings"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// Reddit: a plain title and a body that read like a community member's
// post (adds value, no marketing tone, discloses self-promotion), plus
// suggested subreddits, flagged as suggestions unless the user named them.

const (
	rdTitleSoft = 150
	rdBodyLimit = 40000
	rdMaxSubs   = 4
)

type redditGen struct{}

func init() { register(redditGen{}) }

func (redditGen) ID() string { return "reddit" }

// Versions: the first is production, chosen by the benchmark.
func (redditGen) Versions() []string { return []string{"plan", "examples", "rules"} }

const rdIntro = `You write Reddit posts for one person, from their rough notes, in their voice. Redditors dislike marketing and spot it at once; a good post reads like a community member sharing something useful or asking a real question.`

const rdRules = `Write the post like this:
- title: plain and specific, ideally under 120 characters (never over 300). It says what the post is about or asks the real question. No clickbait, no emoji, no hashtags, no ALL CAPS, no exclamation marks.
- body: context first, then the specifics from the notes (what was done, how, what happened, what was learned or what help is needed), in a few short paragraphs. Markdown paragraphs are fine, and a short list only when the notes have a list. If the writer is sharing something of their own (a project, shop, event or job), disclose it plainly near the start in words the notes support ("this is my shop", "I'm hosting it", "we're hiring for my team", "I made this"). End by asking for feedback, experiences or answers. No hashtags, no hype, no "check it out", no calls to sign up, no emoji.
- subreddits: 2 to 4 subreddits where the post fits, each with its name (without "r/") and a short reason. Prefer subreddits named in the notes; otherwise choose real, well-known ones that match the topic.
- If a link is given, include it once in the body where it is useful, never in the title.
- angle: 2 to 5 words naming the angle. why: one short line on why it suits Reddit.`

const rdExamples = `One example of the voice wanted (notes, then one variant). Do not copy its wording; match its plainness.

Notes: "built a cli that finds unused env vars in node projects. open source, MIT. made it because our .env had 80 vars and half were dead. looking for feedback on false positives" Links: https://github.com/example/envsweep
title: I built a CLI that finds unused environment variables in Node projects. Looking for feedback on false positives
body: Our .env file had grown to 80 variables and about half of them were no longer used anywhere, so I wrote a small tool to find them. Disclosure: it's my project, open source under MIT.

It scans the project for references to each variable and lists the ones nothing reads.

The part I'm unsure about is false positives, for example variables read dynamically or only in deploy scripts. If you try it on a real project, I'd like to hear what it gets wrong.

https://github.com/example/envsweep
subreddits: [{"name": "node", "reason": "Node tooling"}, {"name": "javascript", "reason": "wider JS audience"}, {"name": "opensource", "reason": "MIT-licensed project looking for feedback"}]`

const rdPlan = `Before writing, fill "plan": every concrete fact in the notes (copied exactly) and who reads this. Use only facts from plan.facts.`

func (redditGen) System(version string) string {
	parts := []string{rdIntro, rdRules}
	switch version {
	case "examples":
		parts = append(parts, rdExamples)
	case "plan":
		parts = append(parts, rdPlan)
	}
	parts = append(parts, noRepeatRule, factRule, humanize.PromptRules(), `Reply with JSON only, matching the schema.`)
	return strings.Join(parts, "\n\n")
}

func (redditGen) Schema(version string) map[string]any {
	sub := sObj([]string{"name", "reason"}, map[string]any{
		"name":   sStr("subreddit name without r/"),
		"reason": sStr("short reason it fits"),
	})
	v := sObj([]string{"title", "body", "subreddits", "angle", "why"}, map[string]any{
		"angle":      sStr("2-5 words naming the angle"),
		"why":        sStr("one short line: why this angle suits Reddit"),
		"title":      sStr("plain, specific title, ideally under 120 characters"),
		"body":       sStr("the post body"),
		"subreddits": sArr(sub, "2 to 4 suggested subreddits"),
	})
	return variantSchema(v, version == "plan")
}

func (redditGen) Angles() []string {
	return []string{
		"experience first: the title says what happened; the body shares it and asks for feedback",
		"question first: the title is the specific question for the community; the body gives the context",
		"write-up first: the title promises a practical takeaway; the body is a write-up others can learn from",
	}
}

func (redditGen) StreamFields() []string { return []string{"title", "body"} }

func (redditGen) Extra(b Brief) string {
	var s string
	if len(b.Subreddits) > 0 {
		s += "The writer plans to post in: r/" + strings.Join(b.Subreddits, ", r/") + ". Fit those communities and list them first.\n"
	}
	if rdSelfPromo(b) {
		s += "This shares the writer's own work: disclose that plainly near the start of the body.\n"
	}
	return s
}

var rdOwnWork = regexp.MustCompile(`(?i)\b(?:i|we)(?:'m| am|'re| are)?\s+(?:built|made|created|launched|launching|started|founded|wrote|shipped|released|open[- ]sourced|hosting|organi[sz]ing|selling)\b|\b(?:my|our) (?:own )?(?:app|product|project|tool|startup|company|shop|business|library|course|book|line|brand|store|workshop)\b|\blaunching my\b`)

var rdDisclosure = regexp.MustCompile(`(?i)\b(?:i|we)(?:'m| am|'re| are|'ve| have)?\s+(?:built|made|created|launched|launching|started|founded|wrote|work on|working on|run|running|develop|maintain|shipped|released|hosting|organi[sz]ing|hiring|selling)\b|\b(?:my|our) own\b|\b(?:my|our) (?:app|product|project|tool|startup|company|shop|business|library|line|brand|store|team|workshop|office)\b|disclosure|i'm the (?:dev|developer|founder|maker|author|organi[sz]er)|i work (?:at|for|on)`)

// rdSelfPromo: promoting or hiring, or notes about the writer's own work.
// An "announce" goal alone (a career update) is not self-promotion.
func rdSelfPromo(b Brief) bool {
	return b.Goal == "promote" || b.Goal == "hire" || rdOwnWork.MatchString(humanizeNormalize(b.Idea))
}

func (redditGen) Parse(raw []byte) ([]Variant, error) {
	ms, err := parseVariants(raw)
	if err != nil {
		return nil, err
	}
	var vs []Variant
	for _, m := range ms {
		v := Variant{Angle: str(m, "angle"), Why: str(m, "why"), Title: str(m, "title"), Body: str(m, "body"), raw: m}
		arr, _ := m["subreddits"].([]any)
		for _, a := range arr {
			if sm, ok := a.(map[string]any); ok {
				v.Subreddits = append(v.Subreddits, Subreddit{Name: str(sm, "name"), Reason: str(sm, "reason")})
			}
		}
		if v.Title == "" && v.Body == "" {
			continue
		}
		vs = append(vs, v)
	}
	return vs, nil
}

func (redditGen) Raw(v Variant) map[string]any {
	var subs []any
	for _, s := range v.Subreddits {
		subs = append(subs, map[string]any{"name": s.Name, "reason": s.Reason})
	}
	if subs == nil {
		subs = []any{}
	}
	return map[string]any{"angle": v.Angle, "why": v.Why, "title": v.Title, "body": v.Body, "subreddits": subs}
}

func (redditGen) Assemble(v *Variant, b Brief) {
	v.Title = strings.TrimSpace(strings.TrimPrefix(strings.Trim(strings.TrimSpace(v.Title), "*#"), "Title:"))
	v.Hook = v.Title
	v.Hashtags = []string{}
	v.Text = strings.TrimSpace(v.Body)
	v.CharCount = Len(v.Text)
	// Clean and label the subreddit suggestions.
	src := strings.ToLower(b.Idea + " " + strings.Join(b.Subreddits, " "))
	var subs []Subreddit
	seen := map[string]bool{}
	add := func(s Subreddit) {
		s.Name = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s.Name), "/"), "r/")
		if !subredditName.MatchString(s.Name) || seen[strings.ToLower(s.Name)] {
			return
		}
		seen[strings.ToLower(s.Name)] = true
		s.FromNotes = strings.Contains(src, strings.ToLower(s.Name))
		s.Suggested = !s.FromNotes
		subs = append(subs, s)
	}
	for _, name := range b.Subreddits {
		add(Subreddit{Name: name, Reason: "named by you"})
	}
	for _, s := range v.Subreddits {
		add(s)
	}
	if len(subs) > rdMaxSubs+len(b.Subreddits) {
		subs = subs[:rdMaxSubs+len(b.Subreddits)]
	}
	v.Subreddits = subs
}

var rdMarketing = []string{"check it out", "sign up now", "sign up today", "limited time", "don't miss", "act now", "join thousands", "try it free", "get started today", "click the link"}

func (redditGen) Check(v Variant, b Brief) []Problem {
	var ps []Problem
	if v.Title == "" {
		ps = append(ps, errorf("title.missing", "The title is empty."))
	} else if n := Len(v.Title); n > RedditTitleLimit {
		ps = append(ps, errorf("title.limit", "The title is %d characters; Reddit allows %d.", n, RedditTitleLimit))
	} else if n > rdTitleSoft {
		ps = append(ps, warnf("title.length", "The title is %d characters; titles under about 120 read better.", n))
	}
	if strings.Contains(v.Title, "!") || humanize.CountEmoji(v.Title) > 0 {
		ps = append(ps, errorf("title.style", "Remove exclamation marks and emoji from the title."))
	}
	if v.Body == "" {
		ps = append(ps, errorf("body.missing", "The body is empty."))
	}
	if v.CharCount > rdBodyLimit {
		ps = append(ps, errorf("limit", "The body is %d characters; Reddit allows %d.", v.CharCount, rdBodyLimit))
	}
	if tags := inlineTags(v.Title + "\n" + v.Body); len(tags) > 0 {
		ps = append(ps, errorf("hashtags", "Reddit posts do not use hashtags (%s).", strings.Join(tags, " ")))
	}
	if n := humanize.CountEmoji(v.Body); n > 0 {
		ps = append(ps, errorf("emoji", "%d emoji in the body; Reddit posts read better without them.", n))
	}
	low := strings.ToLower(v.Title + "\n" + v.Body)
	for _, m := range rdMarketing {
		if strings.Contains(low, m) {
			ps = append(ps, errorf("marketing", "Marketing phrase %q; Reddit readers treat it as an ad. Say what it is and ask for feedback instead.", m))
		}
	}
	if rdSelfPromo(b) && !rdDisclosure.MatchString(humanizeNormalize(v.Body)) {
		ps = append(ps, errorf("disclosure", "This shares the writer's own work; say so plainly near the start (for example \"I built this\")."))
	}
	if paras := paragraphs(v.Body); len(paras) > 0 && !hasQuestionOrStep(paras[len(paras)-1]) && !strings.Contains(v.Body, "?") {
		ps = append(ps, warnf("ending", "Ask the community for feedback, experiences or answers."))
	}
	if len(v.Subreddits) == 0 {
		ps = append(ps, warnf("subreddits", "No subreddit suggestions."))
	}
	return ps
}

func (redditGen) Enforce(v *Variant, b Brief) {
	src := b.FactSource()
	nb := b
	nb.Emoji = false
	v.Title = strings.ReplaceAll(cleanProse(v.Title, nb, src), "!", ".")
	v.Title = strings.TrimRight(strings.ReplaceAll(v.Title, "..", "."), " ")
	v.Title = Truncate(stripInlineTags(v.Title), RedditTitleLimit)
	v.Body = stripInlineTags(cleanProse(v.Body, nb, src))
	if Len(v.Body) > rdBodyLimit {
		v.Body = fitText(v.Body, rdBodyLimit, Len)
	}
	redditGen{}.Assemble(v, b)
}

func (redditGen) Prose(v Variant) []string { return []string{v.Title, v.Body} }

func (redditGen) Warnings(b Brief) []string {
	return []string{"Subreddit suggestions are suggestions: check each community's rules on self-promotion before posting."}
}
