// Package humanize finds the writing patterns that make text read as
// machine-written and turns them into precise fix instructions.
//
// The rules come from the humanizer skill (Wikipedia's "Signs of AI
// writing"): staging instead of stating (§1-§5), rhythm by rule (§6-§11),
// inflation and borrowed authority (§12-§18), formatting by rule
// (§19-§21) and chat leftovers (§22-§25). Each rule is data: a pattern id,
// the skill section, how strong a sign it is, the advice sent to the
// model, and either phrases, regular expressions or a structural check.
//
// Strong patterns fail a draft on one sighting. Weak ones ("weak alone" in
// the skill) only fail it when at least two weak sightings appear together.
// Anything the writer's own notes already contain is never flagged: their
// words are their voice, not a tell.
package humanize

import (
	"regexp"
	"strings"
)

// Pattern is one detector.
type Pattern struct {
	ID      string
	Section string
	Name    string
	Strong  bool
	Advice  string
	// Phrases match case-insensitively on word boundaries; curly
	// apostrophes are treated as straight ones.
	Phrases []string
	// Regexps are matched as written (add (?i) for case-insensitive).
	Regexps []*regexp.Regexp
	// Check is a structural detector returning the offending snippets.
	Check func(t *text, o Options) []string
}

func re(s string) *regexp.Regexp { return regexp.MustCompile(s) }

// Patterns is the registry, strongest sections first.
var Patterns = []*Pattern{
	// ------------------------------------------------ A. staging (§1-§5)
	{
		ID: "not-x-but-y", Section: "§1", Name: "Not X but Y contrast", Strong: true,
		Advice: "State the point directly. Drop the negative half unless it corrects something the reader actually believes.",
		Regexps: []*regexp.Regexp{
			re(`(?i)\bnot (?:just|only|merely|simply)\b[^.!?\n]{1,100}?\bbut\b`),
			re(`(?i)\b(?:it|this|that)(?:'s| is| was) not\b[^.!?\n]{1,80}?[.;,:]\s*(?:it|this|that)(?:'s| is| was)\b`),
			re(`(?i)\b(?:it|this|that) (?:isn't|wasn't|doesn't|didn't)\b[^.!?\n]{1,80}?[.;,:]\s*(?:it|this|that)(?:'s| is| was| does| did| means)\b`),
			re(`(?i)\bless about\b[^.!?\n]{1,60}?\bmore about\b`),
			re(`(?i)\bnot because\b[^.!?\n]{1,80}?\bbut because\b`),
			re(`(?i)\bnot (?:a|an|the) \w+(?: \w+){0,3}, but (?:a|an|the)\b`),
			re(`(?i)(?:^|[.!?]\s+)(?:no|not) \w+(?: \w+)?\.\s+(?:just|only|pure) \w+`),
			re(`(?i), not (?:a|an|the) \w+\.?$`),
		},
	},
	{
		ID: "closer", Section: "§2", Name: "One-line closer or moral", Strong: true,
		Advice: "Cut the line that restates or names the point. End on the last concrete fact, or on a real question.",
		Phrases: []string{
			"that's the real win", "that is the real win", "that distinction matters", "read that again", "let that sink in",
			"and that's the point", "that's the whole point", "full stop.", "the message was clear", "it was a lesson in",
			"this shows the importance", "that changes everything", "that makes all the difference", "that's what it's all about",
			"the rest is history", "this is the way", "it's that simple", "simple as that", "end of story", "nothing more, nothing less",
			"that's the magic", "that's the secret", "onwards and upwards", "onward and upward", "keep building", "keep shipping",
			"stay curious", "never stop learning", "the journey continues", "just getting started", "this is just the beginning",
			"the best is yet to come", "and that's okay", "and that's ok", "that's the lesson", "lesson learned.",
		},
	},
	{
		ID: "fragments", Section: "§2", Name: "Row of dramatic fragments", Strong: true,
		Advice:  "Merge the run of one-to-three word sentences into one sentence that makes a specific claim.",
		Regexps: []*regexp.Regexp{re(`\b[a-z]+\. [a-z]+\. [a-z]+\.`)},
		Check:   checkFragments,
	},
	{
		ID: "deep-saying", Section: "§3", Name: "Saying that sounds deep", Strong: true,
		Advice: "Replace the aphorism with the specific claim underneath it.",
		Phrases: []string{
			"the real question is", "at its core", "in reality,", "what really matters", "fundamentally,", "the deeper issue",
			"the heart of the matter", "becomes a trap", "the language of", "the currency of", "the architecture of",
			"the secret sauce", "the uncomfortable truth", "the hard truth", "here's the truth", "the truth is", "the reality is",
			"is the new oil",
		},
	},
	{
		ID: "staged-opener", Section: "§4", Name: "Staged run-up or announcement opener", Strong: true,
		Advice: "Delete the run-up and open with the point itself: the specific fact, number, problem or moment.",
		Phrases: []string{
			"let's dive in", "let's dive into", "dive into", "diving into", "let's explore", "let's break this down", "let's break it down",
			"here's what you need to know", "now let's look at", "without further ado", "heads up", "quick note", "honestly?",
			"here's the thing", "the thing is", "let's be honest", "real talk", "here's the kicker", "here's the twist", "plot twist",
			"spoiler alert", "buckle up", "picture this", "imagine this", "ever wondered", "did you know", "story time", "let me tell you",
			"i'm excited to announce", "i am excited to announce", "excited to announce", "excited to share", "i'm thrilled", "thrilled to",
			"i'm happy to share", "happy to announce", "i'm pleased to", "pleased to announce", "i'm humbled", "humbled to",
			"proud to announce", "big news", "exciting news", "some personal news", "drumroll",
		},
		Regexps: []*regexp.Regexp{
			re(`(?m)(?:^|[.!?]\s+)Look, `),
			re(`(?i)\bthe (?:result|best part|catch|twist|kicker|outcome|secret|answer|lesson|punchline)\?`),
		},
	},
	{
		ID: "strawman", Section: "§5", Name: "Arguing with no one", Strong: true,
		Advice: "Remove the defence against an objection nobody raised; state the claim on its own.",
		Phrases: []string{
			"this isn't about", "this isn't mainly about", "this is not about", "i'm not saying", "to be clear", "don't get me wrong",
			"this is not to say", "you might think", "one might be tempted", "it would be easy to", "a tempting approach",
			"some might say", "most people think", "most people don't realize", "nobody talks about", "no one talks about",
			"what nobody tells you", "what no one tells you",
		},
	},

	// ----------------------------------------- B. rhythm by rule (§6-§11)
	{
		ID: "triad", Section: "§6", Name: "Forced list of three", Strong: true,
		Advice: "Keep only the items that add a distinct idea; use two, or develop the strongest one, instead of a rhythmic three.",
		Check:  checkTriads,
	},
	{
		ID: "repeated-openings", Section: "§7", Name: "Repeated sentence openings",
		Advice: "Merge the sentences or start some with the action instead of the same word.",
		Check:  checkRepeatedOpenings,
	},
	{
		ID: "dashes", Section: "§8", Name: "Em or en dashes", Strong: true,
		Advice: "Replace every em dash (—), en dash (–) and spaced hyphen used as a dash with a comma, period, colon or parentheses.",
		Check:  checkDashes,
	},
	{
		ID: "qualifiers", Section: "§9", Name: "Stacked qualifiers",
		Advice:  "Keep at most one hedge, and only where the notes are actually uncertain.",
		Phrases: []string{"could potentially", "might arguably", "it's also possible", "to be fair", "in some cases it may", "may potentially", "could possibly"},
	},
	{
		ID: "hyphen-pairs", Section: "§10", Name: "Hyphenated pair after the noun",
		Advice:  "Drop the hyphen when the compound comes after the noun (\"the plan is long term\").",
		Regexps: []*regexp.Regexp{re(`(?i)\b(?:is|are|was|were|be|been|feels|seems)\s+(?:high-quality|well-known|well-documented|long-term|real-time|client-facing|data-driven|user-friendly)\b`)},
	},
	{
		ID: "missing-subject", Section: "§11", Name: "Missing subject fragment",
		Advice:  "Say who does what (\"You don't need a config file\").",
		Regexps: []*regexp.Regexp{re(`(?im)(?:^|[.!?]\s+)No [a-z]+(?: [a-z]+)? (?:needed|required)\.`)},
	},

	// ------------------------------------------- C. inflation (§12-§18)
	{
		ID: "ai-words", Section: "§12", Name: "Stock AI or hype word", Strong: true,
		Advice: "Replace the word with a plain one, or with the concrete detail it stands in for.",
		Phrases: []string{
			// the skill's list
			"additionally", "align with", "bolstered", "crucial", "deep dive", "delve", "delves", "delving", "enduring", "enhance",
			"enhances", "enhanced", "enhancing", "garner", "garnered", "highlights the", "highlighting", "interplay", "intricate",
			"intricacies", "key takeaway", "key takeaways", "landscape", "meticulous", "meticulously", "pivotal", "quietly",
			"showcase", "showcases", "showcasing", "showcased", "tapestry", "testament", "underscore", "underscores",
			"underscoring", "valuable", "vibrant",
			// hype words the LinkedIn brief bans
			"game-changer", "game changer", "game-changing", "unlock", "unlocks", "unlocking", "unlocked", "elevate", "elevates",
			"elevating", "in today's fast-paced world", "in today's world", "in today's digital age", "fast-paced", "ever-evolving",
			"ever-changing", "revolutionize", "revolutionizing", "revolutionary", "transformative", "supercharge", "supercharged",
			"seamless", "seamlessly", "leverage", "leveraging", "synergy", "cutting-edge", "next-level", "paradigm", "empower",
			"empowering", "harness", "harnessing", "unleash", "unleashing", "skyrocket", "skyrocketed", "navigate the",
			"navigating the", "realm", "embark", "embarked", "foster", "fostering", "holistic", "world-class", "best-in-class",
			"groundbreaking", "innovative", "thought leader", "move the needle", "low-hanging fruit", "at the end of the day",
			"it's worth noting", "it is worth noting", "furthermore", "moreover", "in conclusion", "impactful", "robust",
		},
	},
	{
		ID: "inflated", Section: "§13", Name: "Inflated significance", Strong: true,
		Advice: "Keep the fact and drop the claim that it marks a turning point or promises a future.",
		Phrases: []string{
			"stands as a testament", "a pivotal moment", "a crucial moment", "plays a key role", "plays a crucial role",
			"plays a vital role", "marking a", "shaping the future", "underscores its importance", "reflects a broader",
			"lasting legacy", "enduring legacy", "setting the stage for", "evolving landscape", "indelible mark",
			"the future looks bright", "exciting times ahead", "a step in the right direction", "more to come", "watch this space",
		},
	},
	{
		ID: "vague-link", Section: "§14", Name: "Vague association",
		Advice:  "Name the actual relationship (built, led, used, joined) if the notes give it.",
		Phrases: []string{"associated with", "in association with", "in connection with"},
	},
	{
		ID: "ing-rider", Section: "§15", Name: "Shallow -ing rider", Strong: true,
		Advice:  "Cut the -ing phrase bolted onto the fact, or make it its own sentence with a concrete claim.",
		Regexps: []*regexp.Regexp{re(`(?i),\s+(?:highlighting|underscoring|emphasizing|ensuring|reflecting|symbolizing|contributing to|cultivating|fostering|encompassing|showcasing|solidifying|cementing|paving the way)\b`)},
	},
	{
		ID: "sales", Section: "§16", Name: "Sales language", Strong: true,
		Advice: "Say what the thing is or does, without advertising adjectives.",
		Phrases: []string{
			"profound", "exemplifies", "commitment to", "natural beauty", "nestled", "in the heart of", "renowned", "diverse array",
			"breathtaking", "must-visit", "stunning", "state-of-the-art", "unparalleled", "unmatched", "second to none", "top-notch",
			"unrivaled", "look no further",
		},
	},
	{
		ID: "borrowed-authority", Section: "§17", Name: "Borrowed authority", Strong: true,
		Advice: "Remove the unnamed experts or studies; only cite a source the notes name.",
		Phrases: []string{
			"experts say", "experts argue", "experts agree", "experts believe", "studies show", "research shows",
			"research suggests", "studies suggest", "according to experts", "industry reports", "observers have", "data shows",
		},
	},
	{
		ID: "copula-avoidance", Section: "§18", Name: "Avoiding is/are/has",
		Advice:  "Use is, are or has.",
		Phrases: []string{"serves as", "stands as", "functions as", "boasts", "acts as a"},
	},

	// ------------------------------------ D. formatting by rule (§19-§21)
	{
		ID: "bold", Section: "§19", Name: "Bold as decoration", Strong: true,
		Advice:  "Remove the markdown or Unicode bold; social posts show the asterisks literally and bold reads as a template.",
		Regexps: []*regexp.Regexp{re(`\*\*[^*\n]{1,80}\*\*`), re(`__[^_\n]{1,80}__`)},
		Check:   checkUnicodeBold,
	},
	{
		ID: "labels", Section: "§19", Name: "Labelled list items",
		Advice: "Turn the \"Label: text\" lines into plain sentences.",
		Check:  checkLabels,
	},
	{
		ID: "headings", Section: "§20", Name: "Markdown heading", Strong: true,
		Advice:  "Remove the # heading; posts are plain text.",
		Regexps: []*regexp.Regexp{re(`(?m)^#{1,6}\s+\S`)},
	},
	{
		ID: "emoji", Section: "§20", Name: "Emoji the writer did not ask for", Strong: true,
		Advice: "Remove the emoji.",
		Check:  checkEmoji,
	},
	{
		ID: "emoji-bullets", Section: "§20", Name: "Emoji or arrows as bullets",
		Advice: "Remove decorative emoji and arrows from line starts; write the items as sentences.",
		Check:  checkEmojiBullets,
	},
	{
		ID: "all-caps", Section: "§2", Name: "ALL CAPS emphasis",
		Advice: "Write the word in normal case.",
		Check:  checkAllCaps,
	},

	// ------------------------------------------ E. leftovers (§22-§25)
	{
		ID: "chatbot", Section: "§22", Name: "Chatbot residue", Strong: true,
		Advice: "Remove the assistant wrapper; keep only the post.",
		Phrases: []string{
			"i hope this helps", "of course!", "certainly!", "great question", "you're absolutely right", "let me know if",
			"feel free to", "here is a post", "here's a post", "here is your", "here's your", "as an ai", "sure!", "absolutely!",
		},
	},
	{
		ID: "disclaimer", Section: "§23", Name: "Knowledge-limit disclaimer", Strong: true,
		Advice:  "Remove the disclaimer and any guess that follows it.",
		Phrases: []string{"as of my last", "my last training", "based on available information", "while specific details", "not publicly available"},
	},
	{
		ID: "about-the-post", Section: "§25", Name: "Writing about the post itself",
		Advice:  "Talk about the subject, not about the post.",
		Phrases: []string{"in this post", "this post will", "in this article", "in the following"},
	},
}

// ------------------------------------------------------------- helpers

var apostrophes = strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`)

// normalize folds curly quotes so phrases written with straight quotes match.
func normalize(s string) string { return apostrophes.Replace(s) }

func isWord(b byte) bool {
	return b == '_' || b == '\'' || (b >= '0' && b <= '9') || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// phraseRegexp builds a case-insensitive matcher with word boundaries on
// the sides of the phrase that start or end with a word character.
func phraseRegexp(p string) *regexp.Regexp {
	q := regexp.QuoteMeta(p)
	q = strings.ReplaceAll(q, " ", `\s+`)
	if isWord(p[0]) {
		q = `(?:^|[^\w'])` + "(" + q
	} else {
		q = "(" + q
	}
	q += ")"
	if isWord(p[len(p)-1]) {
		q += `(?:$|[^\w'-])`
	}
	return regexp.MustCompile(`(?i)` + q)
}

var compiledPhrases = map[*Pattern][]*regexp.Regexp{}

func init() {
	for _, p := range Patterns {
		for _, ph := range p.Phrases {
			compiledPhrases[p] = append(compiledPhrases[p], phraseRegexp(normalize(ph)))
		}
	}
}

// BannedPhrases lists every phrase-based strong pattern, for prompts.
func BannedPhrases() []string {
	var out []string
	for _, p := range Patterns {
		if p.Strong && p.ID != "staged-opener" {
			out = append(out, p.Phrases...)
		}
	}
	return out
}

// PatternByID returns the registered pattern, or nil.
func PatternByID(id string) *Pattern {
	for _, p := range Patterns {
		if p.ID == id {
			return p
		}
	}
	return nil
}
