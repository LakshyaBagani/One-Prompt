package humanize

import (
	"strings"
	"testing"
)

// cases has, for every pattern, text that must trigger it and text that
// must not. TestEveryPatternHasCases keeps the table complete.
var cases = map[string]struct {
	hit  []string
	miss []string
}{
	"not-x-but-y": {
		hit: []string{
			"It's not just a tool, but a whole new way to work.",
			"This is not about speed. It's about trust.",
			"It isn't a rewrite, it's a cleanup.",
			"The job is less about code and more about people.",
			"I left not because of the pay but because of the hours.",
			"No hype. Just results.",
		},
		miss: []string{"We moved the queue to Postgres and cut the bill by half.", "It's not ready yet, so we wait."},
	},
	"closer": {
		hit:  []string{"We fixed the cache.\n\nLet that sink in.", "Shipping weekly made us faster. That changes everything.", "Keep building."},
		miss: []string{"We fixed the cache and the p95 dropped to 80 ms."},
	},
	"fragments": {
		hit:  []string{"No meetings. No slides. No excuses. We just shipped.", "I showed up every. single. day."},
		miss: []string{"It broke. Twice. Then we added a retry with backoff and it held."},
	},
	"deep-saying": {
		hit:  []string{"The real question is whether teams can adapt.", "At its core, hiring is about trust."},
		miss: []string{"The question is whether the team can ship by Friday."},
	},
	"staged-opener": {
		hit: []string{
			"I'm excited to announce our new app.", "Here's the thing: nobody reads docs.", "Big news! We launched.",
			"Look, this is hard.", "The result? A 2x faster build.", "Let's dive into caching.",
		},
		miss: []string{"We launched the app on Monday after six months of work.", "Look at the graph below."},
	},
	"strawman": {
		hit:  []string{"I'm not saying tests are bad.", "Most people think hiring is about skills.", "Don't get me wrong, I like Go."},
		miss: []string{"Tests caught the bug before release."},
	},
	"triad": {
		hit: []string{
			"We focus on innovation, collaboration, and execution.",
			"It is fast, cheap, and simple. The team is small, remote, and happy.",
		},
		miss: []string{"I used Go, Postgres and React for the app. It posts to LinkedIn, Threads and Reddit."},
	},
	"repeated-openings": {
		hit:  []string{"She opened the door. She saw the lock. She left."},
		miss: []string{"She opened the door and saw the lock, then left."},
	},
	"dashes": {
		hit:  []string{"The release — finally — is out.", "It took two weeks – longer than planned.", "We shipped -- at last."},
		miss: []string{"The release is out, finally. See https://example.com/a-b--c for notes.", "A well-known self-hosted tool."},
	},
	"qualifiers": {
		hit:  []string{"This could potentially help."},
		miss: []string{"This may help."},
	},
	"hyphen-pairs": {
		hit:  []string{"The plan is long-term and the report is high-quality."},
		miss: []string{"A long-term plan and a high-quality report."},
	},
	"missing-subject": {
		hit:  []string{"Install it. No config needed."},
		miss: []string{"You do not need a config file."},
	},
	"ai-words": {
		hit:  []string{"This is a game-changer.", "Let's delve into it.", "We unlock new value.", "In today's fast-paced world, speed matters.", "It will elevate your team."},
		miss: []string{"This changed how we deploy.", "The key is in the drawer."},
	},
	"inflated": {
		hit:  []string{"This marks a pivotal moment for the team.", "The future looks bright."},
		miss: []string{"The team moved to weekly releases in March."},
	},
	"vague-link": {
		hit:  []string{"He was associated with the project."},
		miss: []string{"He led the project."},
	},
	"ing-rider": {
		hit:  []string{"We open-sourced the parser, highlighting our commitment to the community."},
		miss: []string{"We open-sourced the parser."},
	},
	"sales": {
		hit:  []string{"A stunning, state-of-the-art dashboard."},
		miss: []string{"A dashboard that shows failed jobs."},
	},
	"borrowed-authority": {
		hit:  []string{"Studies show remote teams ship faster."},
		miss: []string{"Our remote team shipped faster last quarter."},
	},
	"copula-avoidance": {
		hit:  []string{"The repo serves as a template.", "The app boasts 40 screens."},
		miss: []string{"The repo is a template."},
	},
	"bold": {
		hit:  []string{"This is **important**.", "𝗕𝗶𝗴 lesson today."},
		miss: []string{"This is important."},
	},
	"labels": {
		hit:  []string{"Speed: builds take 2 minutes.\nCost: half of before."},
		miss: []string{"Builds take 2 minutes and cost half as much."},
	},
	"headings": {
		hit:  []string{"# My launch\nWe shipped."},
		miss: []string{"We shipped #golang"},
	},
	"emoji": {
		hit:  []string{"We shipped 🚀"},
		miss: []string{"We shipped."},
	},
	"emoji-bullets": {
		hit:  []string{"What I learned:\n✅ Ship early\n✅ Ask users", "Idea → prototype"},
		miss: []string{"What I learned: ship early and ask users."},
	},
	"all-caps": {
		hit:  []string{"This is HUGE for us."},
		miss: []string{"The JSON API now supports HTTPS."},
	},
	"chatbot": {
		hit:  []string{"Here's a post for LinkedIn: we shipped.", "I hope this helps!"},
		miss: []string{"We shipped the fix."},
	},
	"disclaimer": {
		hit:  []string{"As of my last update, the tool is free."},
		miss: []string{"The tool is free."},
	},
	"about-the-post": {
		hit:  []string{"In this post, I'll share three lessons."},
		miss: []string{"Three lessons from the launch."},
	},
}

func has(fs []Finding, id string) bool {
	for _, f := range fs {
		if f.Pattern == id {
			return true
		}
	}
	return false
}

func TestEveryPatternHasCases(t *testing.T) {
	for _, p := range Patterns {
		c, ok := cases[p.ID]
		if !ok || len(c.hit) == 0 || len(c.miss) == 0 {
			t.Errorf("pattern %s has no hit/miss cases", p.ID)
		}
	}
	for id := range cases {
		if PatternByID(id) == nil {
			t.Errorf("case for unknown pattern %s", id)
		}
	}
}

func TestDetectors(t *testing.T) {
	for id, c := range cases {
		for _, s := range c.hit {
			if fs := Detect(s, Options{}); !has(fs, id) {
				t.Errorf("%s: not detected in %q (got %v)", id, s, fs)
			}
		}
		for _, s := range c.miss {
			if fs := Detect(s, Options{}); has(fs, id) {
				t.Errorf("%s: false positive in %q: %v", id, s, fs)
			}
		}
	}
}

func TestCleanPostHasNoFindings(t *testing.T) {
	post := `We moved our job queue from Redis to Postgres last week.

The reason was boring. Two systems meant two backups, two dashboards and two sets of alerts, and the Redis box kept running out of memory during big imports.

Postgres with SKIP LOCKED handles our 40 jobs a second without trouble. The migration took three days, most of it spent on retries.

If you run a small team, would you make the same trade?`
	if fs := Detect(post, Options{Source: "redis to postgres queue, 40 jobs/sec, 3 days"}); len(fs) != 0 {
		t.Fatalf("clean post flagged: %v", fs)
	}
}

func TestSourceWordsAreAllowed(t *testing.T) {
	draft := "Our robust retry logic is a game-changer for imports."
	if fs := Detect(draft, Options{}); !has(fs, "ai-words") {
		t.Fatal("robust/game-changer should be flagged without a source")
	}
	if fs := Detect(draft, Options{Source: "notes: robust retry logic, honestly a game-changer"}); has(fs, "ai-words") {
		t.Fatalf("words from the writer's notes must not be flagged: %v", fs)
	}
}

func TestDashesFollowTheWritersRate(t *testing.T) {
	draft := "We shipped — finally. The team — all four of us — celebrated."
	if fs := Detect(draft, Options{}); !has(fs, "dashes") {
		t.Fatal("dashes must be flagged when the notes have none")
	}
	src := strings.Repeat("I write with dashes — a lot — like this. ", 3)
	if fs := Detect("We shipped — finally.", Options{Source: src}); has(fs, "dashes") {
		t.Fatalf("one dash is fine when the writer uses them: %v", fs)
	}
	if CountDashes("see https://a.com/x-y--z and a-b") != 0 {
		t.Fatal("hyphens and URLs are not dashes")
	}
}

func TestEmojiOptions(t *testing.T) {
	if fs := Detect("Shipped 🎉", Options{AllowEmoji: true}); has(fs, "emoji") {
		t.Fatal("one emoji is fine when allowed")
	}
	if fs := Detect("🎉🎉🎉🎉 shipped", Options{AllowEmoji: true}); !has(fs, "emoji") {
		t.Fatal("more than three emoji must be flagged")
	}
	if CountEmoji("ok © 2026 ✅🚀") != 2 {
		t.Fatalf("CountEmoji = %d", CountEmoji("ok © 2026 ✅🚀"))
	}
}

func TestTriadsFromTheNotesAreReal(t *testing.T) {
	draft := "We cover planning, testing, and deployment. Then monitoring, alerting, and paging."
	if fs := Detect(draft, Options{}); !has(fs, "triad") {
		t.Fatal("two rhythmic threes must be flagged")
	}
	if fs := Detect(draft, Options{Source: "workshop covers planning, testing, deployment, monitoring, alerting, paging"}); has(fs, "triad") {
		t.Fatalf("lists the writer gave are not forced triads: %v", fs)
	}
}

func TestCurlyApostrophes(t *testing.T) {
	if fs := Detect("Here\u2019s the thing: it works.", Options{}); !has(fs, "staged-opener") {
		t.Fatal("curly apostrophes must match straight-quote phrases")
	}
}

func TestFailsWeighting(t *testing.T) {
	strong := Finding{Pattern: "not-x-but-y", Strong: true}
	weak := Finding{Pattern: "qualifiers"}
	if Fails(nil) || Fails([]Finding{weak}) {
		t.Fatal("no findings or one weak finding must pass")
	}
	if !Fails([]Finding{strong}) || !Fails([]Finding{weak, weak}) {
		t.Fatal("one strong or two weak findings must fail")
	}
}

func TestInstructionsAndPromptRules(t *testing.T) {
	fs := Detect("It's not just a tool, but a movement — truly a game-changer.", Options{})
	ins := Instructions(fs)
	for _, want := range []string{"1. [§1 Not X but Y contrast]", "§8", "game-changer"} {
		if !strings.Contains(ins, want) {
			t.Errorf("instructions missing %q:\n%s", want, ins)
		}
	}
	rules := PromptRules()
	if !strings.Contains(rules, "game-changer") || !strings.Contains(rules, "Em dashes") {
		t.Fatal("prompt rules must list the banned words and the dash rule")
	}
}
