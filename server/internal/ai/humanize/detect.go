package humanize

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Options tune detection for one draft.
type Options struct {
	// Source is the writer's own notes. A flagged phrase that already
	// appears there is the writer's voice and is not reported, and dashes
	// are allowed at the rate the notes use them.
	Source string
	// AllowEmoji permits emoji (the user asked for them). Without it any
	// emoji is a finding.
	AllowEmoji bool
	// MaxEmoji caps emoji when they are allowed (0 means 3).
	MaxEmoji int
}

// Finding is one sighting of a pattern.
type Finding struct {
	Pattern string `json:"pattern"`
	Section string `json:"section"`
	Name    string `json:"name"`
	Strong  bool   `json:"strong"`
	Match   string `json:"match"`
	Advice  string `json:"advice"`
}

// String renders the finding for a fix prompt or a log line.
func (f Finding) String() string {
	m := f.Match
	if utf8.RuneCountInString(m) > 90 {
		m = string([]rune(m)[:90]) + "…"
	}
	return fmt.Sprintf("[%s %s] %q: %s", f.Section, f.Name, m, f.Advice)
}

// Detect returns every pattern found in s, at most one finding per
// pattern and matched text.
func Detect(s string, o Options) []Finding {
	t := newText(normalize(s))
	src := strings.ToLower(normalize(o.Source))
	seen := map[string]bool{}
	var out []Finding
	add := func(p *Pattern, match string) {
		match = strings.TrimSpace(match)
		if match == "" {
			return
		}
		key := p.ID + "|" + strings.ToLower(match)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, Finding{Pattern: p.ID, Section: p.Section, Name: p.Name, Strong: p.Strong, Match: match, Advice: p.Advice})
	}
	fromSource := func(match string) bool {
		m := strings.ToLower(strings.TrimSpace(strings.Trim(match, ".,;:!?")))
		return src != "" && m != "" && strings.Contains(src, m)
	}
	for _, p := range Patterns {
		for _, rx := range compiledPhrases[p] {
			for _, m := range rx.FindAllStringSubmatch(t.raw, -1) {
				if !fromSource(m[1]) {
					add(p, m[1])
				}
			}
		}
		for _, rx := range p.Regexps {
			for _, m := range rx.FindAllString(t.raw, -1) {
				if !fromSource(m) {
					add(p, m)
				}
			}
		}
		if p.Check != nil {
			for _, m := range p.Check(t, o) {
				add(p, m)
			}
		}
	}
	return out
}

// Fails applies the skill's weighting: one strong sighting is enough, weak
// patterns need company (two or more weak sightings).
func Fails(fs []Finding) bool {
	weak := 0
	for _, f := range fs {
		if f.Strong {
			return true
		}
		weak++
	}
	return weak >= 2
}

// Instructions renders findings as a numbered list for a fix prompt.
func Instructions(fs []Finding) string {
	var b strings.Builder
	for i, f := range fs {
		fmt.Fprintf(&b, "%d. %s\n", i+1, f.String())
	}
	return b.String()
}

// RewriteSystem is the system prompt of the humanize rewrite pass. It is
// combined with the platform's own rules and the exact problems found.
const RewriteSystem = `You are an editor fixing a social media draft so it reads like the person who wrote the notes, not like a chatbot.

You get the writer's notes, the draft and a numbered list of exact problems. Fix every listed problem and nothing else that already works.

Hard rules:
- Keep the meaning. Keep every fact, name, number, link, product and claim that the draft takes from the notes.
- Do not add any fact, number, statistic, name, quote, result, date or claim that is not in the notes. If a sentence needs a detail you do not have, write a simpler sentence.
- Keep the writer's person (I or we), language and level of formality.
- Rewrite the whole sentence or paragraph around its point instead of swapping single words, so no new pattern appears in its place.
- Keep to the platform limits you are given.`

// PromptRules is the anti-AI-writing section included in every
// generation prompt, built from the same data the detectors use.
func PromptRules() string {
	words := PatternByID("ai-words").Phrases
	return `Write like a specific person talking to people they know, not like a chatbot or a marketer. Never use these patterns:
1. Not-X-but-Y contrasts: "not just X, but Y", "It's not X. It's Y.", "less about X, more about Y", "No X. Just Y." State the point directly.
2. One-line closers and dramatic fragments: "Let that sink in.", "Read that again.", "That changes everything.", "Keep building.", rows of one-to-three word sentences, ALL CAPS words. End on a concrete fact or a real question.
3. Sayings that sound deep: "the real question is", "at its core", "the hard truth", "X is the new Y".
4. Staged run-ups: "Here's the thing", "Let's dive in", "Picture this", "Did you know", "The result?", "Big news", "I'm excited/thrilled/happy to announce". Open with the point.
5. Arguing with no one: "I'm not saying", "Don't get me wrong", "Most people think", "Nobody talks about".
6. Rhythmic lists of three ("speed, scale, and simplicity"). Use the number of items the notes actually have.
7. Em dashes (—) and en dashes (–). Use commas, periods, colons or parentheses.
8. Inflated significance and sales talk: "a pivotal moment", "shaping the future", "the future looks bright", "world-class", "stunning".
9. Borrowed authority: "studies show", "experts agree", unless the notes name the source.
10. Markdown: no **bold**, no # headings, no "Label: text" bullet lists, no emoji or arrows as bullets.
11. Chatbot residue: "I hope this helps", "Let me know", "Here's a post".
Banned words: ` + strings.Join(words, ", ") + `.
Vary sentence length. Prefer plain verbs (is, has, built, shipped, broke, fixed).`
}

// --------------------------------------------------------------- text

type text struct {
	raw        string
	paragraphs []string
	sentences  []string
}

var sentenceEnd = regexp.MustCompile(`[.!?]+["')\]]*(?:\s+|$)`)

func newText(s string) *text {
	t := &text{raw: s}
	for _, p := range regexp.MustCompile(`\n\s*\n`).Split(s, -1) {
		if p = strings.TrimSpace(p); p != "" {
			t.paragraphs = append(t.paragraphs, p)
		}
	}
	for _, p := range t.paragraphs {
		for _, line := range strings.Split(p, "\n") {
			t.sentences = append(t.sentences, Sentences(line)...)
		}
	}
	return t
}

// Sentences splits a line into sentences (keeping their punctuation).
func Sentences(line string) []string {
	var out []string
	last := 0
	for _, loc := range sentenceEnd.FindAllStringIndex(line, -1) {
		if s := strings.TrimSpace(line[last:loc[1]]); s != "" {
			out = append(out, s)
		}
		last = loc[1]
	}
	if s := strings.TrimSpace(line[last:]); s != "" {
		out = append(out, s)
	}
	return out
}

func words(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '-') })
}

// ---------------------------------------------------- structural checks

// checkFragments finds three or more consecutive sentences of at most
// three words ("No hype. No fluff. Just code." / "every. single. day.").
func checkFragments(t *text, _ Options) []string {
	var out []string
	run := []string{}
	flush := func() {
		if len(run) >= 3 {
			out = append(out, strings.Join(run, " "))
		}
		run = run[:0]
	}
	for _, s := range t.sentences {
		w := words(s)
		if len(w) >= 1 && len(w) <= 3 && !strings.HasSuffix(s, "?") && !strings.HasPrefix(s, "#") {
			run = append(run, s)
			continue
		}
		flush()
	}
	flush()
	return out
}

var triadRe = regexp.MustCompile(`(?i)\b([a-z][\w'-]*(?: [\w'-]+){0,2}), ([a-z][\w'-]*(?: [\w'-]+){0,2}),? (?:and|or) ([a-z][\w'-]*(?: [\w'-]+){0,2})\b`)
var abstractSuffix = regexp.MustCompile(`(?i)(?:tion|sion|ity|ment|ness|ship|ance|ence|ism)s?$`)

// checkTriads flags rhythmic threes: a list of three abstract nouns
// ("innovation, inspiration, and insights") or two or more threes in one
// draft. A single concrete list of three is left alone.
func checkTriads(t *text, o Options) []string {
	src := strings.ToLower(normalize(o.Source))
	var matches [][]string
	for _, m := range triadRe.FindAllStringSubmatch(t.raw, -1) {
		// A list the writer gave, or of names (LinkedIn, X and Reddit), is
		// a real list, not rhythm.
		fromSource, names := 0, 0
		for _, item := range m[1:4] {
			if src != "" && strings.Contains(src, strings.ToLower(item)) {
				fromSource++
			}
			if r, _ := utf8.DecodeRuneInString(item); unicode.IsUpper(r) {
				names++
			}
		}
		if fromSource >= 2 || names == 3 {
			continue
		}
		matches = append(matches, m)
	}
	var out []string
	for _, m := range matches {
		abstract := 0
		for _, item := range m[1:4] {
			w := words(item)
			if len(w) > 0 && abstractSuffix.MatchString(w[len(w)-1]) {
				abstract++
			}
		}
		if abstract >= 2 {
			out = append(out, m[0])
		}
	}
	if len(out) == 0 && len(matches) >= 2 {
		out = append(out, matches[0][0]+" … "+matches[1][0])
	}
	return out
}

// checkRepeatedOpenings flags three or more consecutive sentences that
// start with the same word.
func checkRepeatedOpenings(t *text, _ Options) []string {
	var out []string
	prev, n, start := "", 0, 0
	for i, s := range t.sentences {
		w := words(s)
		first := ""
		if len(w) > 0 {
			first = strings.ToLower(w[0])
		}
		if first != "" && first == prev {
			n++
		} else {
			if n >= 3 {
				out = append(out, strings.Join(t.sentences[start:start+n], " "))
			}
			prev, n, start = first, 1, i
		}
	}
	if n >= 3 {
		out = append(out, strings.Join(t.sentences[start:start+n], " "))
	}
	return out
}

var dashRe = regexp.MustCompile(`—|–| -- | - `)

// CountDashes counts em dashes, en dashes and spaced hyphens or double
// hyphens used as dashes, outside URLs.
func CountDashes(s string) int {
	s = urlRe.ReplaceAllString(s, "")
	return len(dashRe.FindAllString(s, -1))
}

// AllowedDashes is how many dashes a draft of length n may have, given
// how often the writer's notes use them (none when the notes have none).
func AllowedDashes(source string, n int) int {
	c := CountDashes(source)
	if c == 0 {
		return 0
	}
	l := utf8.RuneCountInString(source)
	if l == 0 {
		return 0
	}
	allowed := c * n / l
	if allowed < 1 {
		allowed = 1
	}
	return allowed
}

var urlRe = regexp.MustCompile(`https?://\S+`)

func checkDashes(t *text, o Options) []string {
	n := CountDashes(t.raw)
	if n == 0 || n <= AllowedDashes(normalize(o.Source), utf8.RuneCountInString(t.raw)) {
		return nil
	}
	var snippets []string
	for _, loc := range dashRe.FindAllStringIndex(urlRe.ReplaceAllString(t.raw, ""), 3) {
		raw := urlRe.ReplaceAllString(t.raw, "")
		a, b := loc[0]-20, loc[1]+20
		if a < 0 {
			a = 0
		}
		if b > len(raw) {
			b = len(raw)
		}
		snippets = append(snippets, strings.ToValidUTF8(raw[a:b], ""))
	}
	return []string{fmt.Sprintf("%d dash(es), e.g. %q", n, strings.Join(snippets, " | "))}
}

// checkUnicodeBold finds "𝗯𝗼𝗹𝗱" letters from the Mathematical
// Alphanumeric Symbols block that LinkedIn posts use for fake bold.
func checkUnicodeBold(t *text, _ Options) []string {
	var run []rune
	for _, r := range t.raw {
		if r >= 0x1D400 && r <= 0x1D7FF {
			run = append(run, r)
		}
	}
	if len(run) > 0 {
		return []string{string(run)}
	}
	return nil
}

var labelRe = regexp.MustCompile(`(?m)^\s*(?:[-*•]\s*)?([A-Z][A-Za-z0-9' ]{1,28}):\s+\S`)

// checkLabels flags two or more "Label: text" lines.
func checkLabels(t *text, _ Options) []string {
	m := labelRe.FindAllString(t.raw, -1)
	if len(m) >= 2 {
		return []string{strings.TrimSpace(m[0]) + " … " + strings.TrimSpace(m[1])}
	}
	return nil
}

// IsEmoji reports whether r is a pictographic emoji (not a plain symbol
// such as © or a digit).
func IsEmoji(r rune) bool {
	switch {
	case r >= 0x1F300 && r <= 0x1FAFF, // pictographs, emoticons, transport, supplemental
		r >= 0x2600 && r <= 0x27BF,   // misc symbols, dingbats (✅ ✨ ❤)
		r >= 0x1F1E6 && r <= 0x1F1FF, // flags
		r == 0x2B50, r == 0x2B55, r == 0x2934, r == 0x2935, r == 0x3030, r == 0x303D:
		return true
	}
	return false
}

// CountEmoji counts emoji runes.
func CountEmoji(s string) int {
	n := 0
	for _, r := range s {
		if IsEmoji(r) {
			n++
		}
	}
	return n
}

func checkEmoji(t *text, o Options) []string {
	n := CountEmoji(t.raw)
	if n == 0 {
		return nil
	}
	max := o.MaxEmoji
	if max == 0 {
		max = 3
	}
	if !o.AllowEmoji {
		return []string{fmt.Sprintf("%d emoji", n)}
	}
	if n > max {
		return []string{fmt.Sprintf("%d emoji (at most %d)", n, max)}
	}
	return nil
}

// checkEmojiBullets flags two or more lines that start with an emoji or
// an arrow, and any arrow used as a connector.
func checkEmojiBullets(t *text, _ Options) []string {
	var out []string
	n := 0
	var first string
	for _, line := range strings.Split(t.raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		r, _ := utf8.DecodeRuneInString(line)
		if IsEmoji(r) || r == '→' || r == '➡' || r == '•' && strings.ContainsAny(line, "→") {
			if n == 0 {
				first = line
			}
			n++
		}
	}
	if n >= 2 {
		out = append(out, first)
	}
	if strings.Contains(t.raw, "→") && n < 2 {
		out = append(out, "→")
	}
	return out
}

var (
	capsRe    = regexp.MustCompile(`\b[A-Z]{4,}\b`)
	capsRunRe = regexp.MustCompile(`\b[A-Z]{2,}(?:[ _][A-Z]{2,})+\b`)
)

// Acronyms that are normally written in capitals.
var acronyms = map[string]bool{
	"HTTP": true, "HTTPS": true, "JSON": true, "HTML": true, "REST": true, "GRPC": true, "AWS": true, "GCP": true, "NASA": true,
	"YAML": true, "CORS": true, "OAUTH": true, "UUID": true, "SDK": true, "CICD": true, "GPU": true, "GPUS": true, "LLM": true,
	"LLMS": true, "SAAS": true, "B2B": true, "NEET": true, "JEE": true, "USA": true, "FAQ": true, "ASAP": true, "TODO": true,
	"MVP": true, "API": true, "APIS": true, "SQL": true, "NOSQL": true, "CSV": true, "PDF": true, "IOS": true, "WWDC": true,
}

// checkAllCaps flags words of four or more capitals used for emphasis
// (not acronyms, not words the notes write that way).
func checkAllCaps(t *text, o Options) []string {
	inRun := map[string]bool{} // "SKIP LOCKED", "FOR UPDATE": code or SQL, not emphasis
	for _, run := range capsRunRe.FindAllString(t.raw, -1) {
		for _, w := range strings.FieldsFunc(run, func(r rune) bool { return r == ' ' || r == '_' }) {
			inRun[w] = true
		}
	}
	var out []string
	for _, w := range capsRe.FindAllString(t.raw, -1) {
		if acronyms[w] || inRun[w] || strings.Contains(o.Source, w) {
			continue
		}
		out = append(out, w)
	}
	return out
}
