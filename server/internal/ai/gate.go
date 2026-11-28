package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// ---------------------------------------------------------------- JSON

// extractJSON returns the JSON object in a reply, tolerating code fences
// or text around it (providers without structured outputs).
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	if i, j := strings.Index(s, "{"), strings.LastIndex(s, "}"); i >= 0 && j > i {
		return s[i : j+1]
	}
	return s
}

// ------------------------------------------------------------- schemas

// sObj is a strict object schema. Properties are emitted in the given
// order, because structured output generates keys in schema order: the
// visible text (hook, body) comes first so it can stream to the user.
func sObj(order []string, props map[string]any) map[string]any {
	return map[string]any{"type": "object", "additionalProperties": false, "required": order, "properties": orderedProps{order, props}}
}

// orderedProps marshals a properties map in a fixed key order.
type orderedProps struct {
	keys []string
	vals map[string]any
}

func (o orderedProps) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, _ := json.Marshal(k)
		vb, err := json.Marshal(o.vals[k])
		if err != nil {
			return nil, err
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(vb)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

func sStr(desc string) map[string]any { return map[string]any{"type": "string", "description": desc} }

func sInt(desc string) map[string]any { return map[string]any{"type": "integer", "description": desc} }

func sArr(items map[string]any, desc string) map[string]any {
	return map[string]any{"type": "array", "items": items, "description": desc}
}

func sEnum(desc string, vals ...string) map[string]any {
	return map[string]any{"type": "string", "enum": vals, "description": desc}
}

// variantSchema is the schema of one variant. The "plan" prompt versions
// ask the model to list the facts in the notes before writing.
func variantSchema(variant map[string]any, withPlan bool) map[string]any {
	if !withPlan {
		return variant
	}
	return sObj([]string{"plan", "variant"}, map[string]any{
		"plan": sObj([]string{"facts", "reader"}, map[string]any{
			"facts":  sArr(sStr(""), "every concrete fact in the notes, copied exactly (numbers, names, tools, results); nothing else"),
			"reader": sStr("who reads this and what they get out of it, in one line"),
		}),
		"variant": variant,
	})
}

// parseVariants reads {"variants":[...]}, {"variant":{...}} (plan
// versions) or a bare variant object.
func parseVariants(raw []byte) ([]map[string]any, error) {
	var top map[string]any
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	if arr, ok := top["variants"].([]any); ok {
		var out []map[string]any
		for _, a := range arr {
			if m, ok := a.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out, nil
	}
	if m, ok := top["variant"].(map[string]any); ok {
		return []map[string]any{m}, nil
	}
	return []map[string]any{top}, nil
}

// partialString extracts the (possibly unfinished) string value of key
// from a JSON object that is still being streamed.
func partialString(raw, key string) (string, bool) {
	i := strings.Index(raw, `"`+key+`"`)
	if i < 0 {
		return "", false
	}
	rest := strings.TrimLeft(raw[i+len(key)+2:], " \n\t\r")
	if !strings.HasPrefix(rest, ":") {
		return "", false
	}
	rest = strings.TrimLeft(rest[1:], " \n\t\r")
	if !strings.HasPrefix(rest, `"`) {
		return "", false
	}
	rest = rest[1:]
	var b strings.Builder
	for j := 0; j < len(rest); j++ {
		c := rest[j]
		switch {
		case c == '"':
			return b.String(), true
		case c == '\\':
			if j+1 >= len(rest) {
				return b.String(), true
			}
			j++
			switch rest[j] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'r':
			case 'u':
				if j+4 >= len(rest) {
					return b.String(), true
				}
				var r rune
				if _, err := fmt.Sscanf(rest[j+1:j+5], "%04x", &r); err == nil {
					b.WriteRune(r)
				}
				j += 4
			default:
				b.WriteByte(rest[j])
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), true
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return strings.TrimSpace(s)
}

func strs(m map[string]any, k string) []string {
	arr, _ := m[k].([]any)
	var out []string
	for _, a := range arr {
		if s, ok := a.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, strings.TrimSpace(s))
		}
	}
	return out
}

func toAnySlice(ss []string) []any {
	out := make([]any, 0, len(ss))
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}

// -------------------------------------------------------- fact checks

var (
	numberRe   = regexp.MustCompile(`\d[\d,.]*\d|\d`)
	threadNum  = regexp.MustCompile(`(?m)(?:^|\s)\d{1,2}/\d{1,2}(?:\s|$)`)
	listNum    = regexp.MustCompile(`(?m)^\s*\d{1,2}[.)]\s`)
	hashtagRe  = regexp.MustCompile(`#[\p{L}\p{N}_]+`)
	mentionRe  = regexp.MustCompile(`(?:^|[\s(])@([A-Za-z0-9_]{2,30})`)
	quoteRe    = regexp.MustCompile(`"([^"\n]{12,200})"`)
	spelledNum = map[string]string{
		"one": "1", "two": "2", "three": "3", "four": "4", "five": "5", "six": "6", "seven": "7", "eight": "8", "nine": "9",
		"ten": "10", "eleven": "11", "twelve": "12", "fifteen": "15", "twenty": "20", "thirty": "30", "fifty": "50",
		"hundred": "100", "thousand": "1000", "half": "50", "first": "1", "second": "2", "third": "3", "dozen": "12",
	}
)

// numberSet returns the digit groups in s, plus spelled-out numbers.
func numberSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, m := range numberRe.FindAllString(s, -1) {
		for _, part := range strings.FieldsFunc(m, func(r rune) bool { return r == '.' }) {
			out[strings.ReplaceAll(part, ",", "")] = true
		}
		out[strings.ReplaceAll(m, ",", "")] = true
	}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if d, ok := spelledNum[w]; ok {
			out[d] = true
		}
	}
	return out
}

// factProblems flags numbers, links, handles and quotes that the notes do
// not contain: the deterministic part of "no invented facts".
func factProblems(prose, src string) []Problem {
	var ps []Problem
	clean := threadNum.ReplaceAllString(prose, " ")
	clean = listNum.ReplaceAllString(clean, " ")
	clean = hashtagRe.ReplaceAllString(clean, " ")
	clean = urlRe.ReplaceAllString(clean, " ")
	known := numberSet(src)
	seen := map[string]bool{}
	for _, loc := range numberRe.FindAllStringIndex(clean, -1) {
		m := clean[loc[0]:loc[1]]
		shown := m
		if loc[1] < len(clean) && strings.ContainsRune("%xkK+", rune(clean[loc[1]])) {
			shown += clean[loc[1] : loc[1]+1]
		}
		n := strings.Trim(strings.ReplaceAll(m, ",", ""), ".")
		if n == "" || known[n] || seen[n] {
			continue
		}
		// "3.5" may be written from "3.5"; also accept when every part is known.
		parts := strings.Split(n, ".")
		allKnown := true
		for _, p := range parts {
			if !known[p] {
				allKnown = false
			}
		}
		if allKnown {
			continue
		}
		seen[n] = true
		ps = append(ps, errorf("fact.number", "The number %q is not in the notes. Remove it or use only numbers the notes give.", shown))
	}
	srcLower := strings.ToLower(src)
	for _, u := range urlRe.FindAllString(prose, -1) {
		u = strings.TrimRight(u, ".,);:!?")
		if !strings.Contains(srcLower, strings.ToLower(u)) {
			ps = append(ps, errorf("fact.link", "The link %q is not one the writer gave. Remove it.", u))
		}
	}
	for _, m := range mentionRe.FindAllStringSubmatch(prose, -1) {
		if !strings.Contains(srcLower, "@"+strings.ToLower(m[1])) && !strings.Contains(srcLower, strings.ToLower(m[1])) {
			ps = append(ps, errorf("fact.mention", "The handle @%s is not in the notes. Remove it.", m[1]))
		}
	}
	for _, m := range quoteRe.FindAllStringSubmatch(strings.NewReplacer("“", `"`, "”", `"`).Replace(prose), -1) {
		if len(strings.Fields(m[1])) >= 4 && !strings.Contains(srcLower, strings.ToLower(m[1])) {
			ps = append(ps, errorf("fact.quote", "The quote %q is not in the notes. Do not invent quotes; paraphrase or remove it.", m[1]))
		}
	}
	return ps
}

var urlRe = regexp.MustCompile(`https?://[^\s<>"]+`)

// --------------------------------------------------- engagement bait

var baitPhrases = []string{
	"comment yes", "comment below", "comment \"", "comment '", "like if you", "like this post if", "repost if", "share if you",
	"tag someone", "tag a friend", "tag a colleague", "drop a ", "follow me for more", "follow for more", "smash that",
	"who's with me", "type yes", "hit the like", "hit like", "♻️", "repost to help", "save this post", "save this for later",
	"don't forget to like", "let me know in the comments", "sound off in the comments",
}

var baitLastLine = regexp.MustCompile(`(?i)^(?:agree|thoughts|right|yes or no|true or false|am i wrong)\?\s*$`)

func baitProblems(prose, src string) []Problem {
	var ps []Problem
	low := strings.ToLower(humanizeNormalize(prose))
	srcLow := strings.ToLower(src)
	for _, b := range baitPhrases {
		if strings.Contains(low, b) && !strings.Contains(srcLow, b) {
			ps = append(ps, errorf("bait", "Engagement bait %q. End with a genuine question about the topic or one clear next step instead.", strings.TrimSpace(b)))
		}
	}
	for _, line := range strings.Split(prose, "\n") {
		if l := strings.TrimSpace(line); baitLastLine.MatchString(l) {
			ps = append(ps, errorf("bait", "The line %q is engagement bait. Ask a specific question the reader can answer from experience, or give one next step.", l))
		}
	}
	return ps
}

func humanizeNormalize(s string) string {
	return strings.NewReplacer("’", "'", "‘", "'", "“", `"`, "”", `"`).Replace(s)
}

// ------------------------------------------------------------ hashtags

var spamTags = map[string]bool{
	"follow4follow": true, "followforfollow": true, "like4like": true, "likeforlike": true, "f4f": true, "l4l": true,
	"followme": true, "likes": true, "instalike": true, "tagsforlikes": true, "viral": true, "fyp": true, "explorepage": true,
}

// normalizeTags cleans hashtags: one word each, "#" prefix, no duplicates,
// no spam tags, at most max.
func normalizeTags(tags []string, max int) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range tags {
		for _, part := range strings.Fields(t) {
			w := strings.Map(func(r rune) rune {
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
					return r
				}
				return -1
			}, part)
			if w == "" || utf8.RuneCountInString(w) > 40 || spamTags[strings.ToLower(w)] || seen[strings.ToLower(w)] {
				continue
			}
			if allDigits(w) {
				continue
			}
			seen[strings.ToLower(w)] = true
			out = append(out, "#"+w)
		}
	}
	if max >= 0 && len(out) > max {
		out = out[:max]
	}
	if out == nil {
		out = []string{}
	}
	return out
}

func allDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// splitTrailingTags moves a final line made only of hashtags out of text.
func splitTrailingTags(text string) (string, []string) {
	lines := strings.Split(strings.TrimRight(text, "\n "), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if last == "" || strings.TrimSpace(hashtagRe.ReplaceAllString(last, "")) != "" {
		return text, nil
	}
	return strings.TrimSpace(strings.Join(lines[:len(lines)-1], "\n")), hashtagRe.FindAllString(last, -1)
}

func inlineTags(s string) []string { return hashtagRe.FindAllString(s, -1) }

// -------------------------------------------------- deterministic fixes

var (
	boldRe    = regexp.MustCompile(`\*\*([^*\n]+)\*\*|__([^_\n]+)__`)
	headingRe = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	dashFixes = []struct {
		re *regexp.Regexp
		to string
	}{
		{regexp.MustCompile(`\s*—\s*`), ", "},
		{regexp.MustCompile(`(\d)\s*–\s*(\d)`), "$1 to $2"},
		{regexp.MustCompile(`\s*–\s*`), ", "},
		{regexp.MustCompile(` -- `), ", "},
		{regexp.MustCompile(` - `), ", "},
	}
	doubleComma = regexp.MustCompile(`,\s*([,.!?:;])`)
)

// cleanProse removes markdown decoration, and dashes and emoji when they
// are not allowed. It is the last resort after the fix pass.
func cleanProse(s string, b Brief, src string) string {
	s = boldRe.ReplaceAllString(s, "$1$2")
	s = headingRe.ReplaceAllString(s, "")
	if humanize.CountDashes(s) > humanize.AllowedDashes(src, utf8.RuneCountInString(s)) {
		for _, f := range dashFixes {
			s = f.re.ReplaceAllString(s, f.to)
		}
		s = doubleComma.ReplaceAllString(s, "$1")
	}
	if !b.Emoji {
		s = removeEmoji(s)
	}
	return strings.TrimSpace(s)
}

// plainText drops markdown code ticks, which LinkedIn, X, Threads and
// Instagram show literally (Reddit renders them, so it keeps them).
func plainText(s string) string { return strings.ReplaceAll(s, "`", "") }

func removeEmoji(s string) string {
	var b strings.Builder
	for _, r := range s {
		if humanize.IsEmoji(r) || r == '️' || r == '‍' {
			continue
		}
		b.WriteRune(r)
	}
	out := regexp.MustCompile(`[ \t]{2,}`).ReplaceAllString(b.String(), " ")
	return regexp.MustCompile(`(?m)[ \t]+$`).ReplaceAllString(out, "")
}

// removeLinks takes the given links out of s (they move to a comment).
func removeLinks(s string, links []string) string {
	for _, l := range links {
		s = strings.ReplaceAll(s, l, "")
	}
	s = regexp.MustCompile(`[ \t]{2,}`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`\(\s*\)|:\s*$`).ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

// splitHook keeps the leading sentences of hook within limit and moves
// the rest to the start of body.
func splitHook(hook, body string, limit int) (string, string) {
	if Len(hook) <= limit {
		return hook, body
	}
	var keep, rest []string
	n := 0
	for _, s := range humanize.Sentences(strings.ReplaceAll(hook, "\n", " ")) {
		if len(rest) == 0 && n+Len(s)+1 <= limit {
			keep = append(keep, s)
			n += Len(s) + 1
			continue
		}
		rest = append(rest, s)
	}
	if len(keep) == 0 {
		return hook, body
	}
	moved := strings.Join(rest, " ")
	if moved != "" {
		body = strings.TrimSpace(moved + "\n\n" + body)
	}
	return strings.Join(keep, " "), body
}

// fitText shortens s to at most limit units (measured by lenFn) by
// dropping whole sentences from the end, then words.
func fitText(s string, limit int, lenFn func(string) int) string {
	if lenFn(s) <= limit {
		return s
	}
	paras := strings.Split(s, "\n\n")
	for len(paras) > 1 && lenFn(strings.Join(paras, "\n\n")) > limit {
		last := paras[len(paras)-1]
		sents := humanize.Sentences(last)
		if len(sents) > 1 {
			paras[len(paras)-1] = strings.Join(sents[:len(sents)-1], " ")
			continue
		}
		paras = paras[:len(paras)-1]
	}
	out := strings.Join(paras, "\n\n")
	if lenFn(out) <= limit {
		return out
	}
	sents := humanize.Sentences(out)
	for len(sents) > 1 && lenFn(strings.Join(sents, " ")) > limit {
		sents = sents[:len(sents)-1]
	}
	out = strings.Join(sents, " ")
	for lenFn(out) > limit {
		out = Truncate(out, Len(out)-(lenFn(out)-limit)-1)
	}
	return out
}

// ------------------------------------------------------------- lengths

// XLen is X's weighted length: most Latin text counts 1, other scripts
// and emoji count 2, and every URL counts 23.
func XLen(s string) int {
	n := 0
	urls := urlRe.FindAllString(s, -1)
	s = urlRe.ReplaceAllString(s, "")
	for _, r := range s {
		switch {
		case r == '️' || r == '‍':
		case r <= 4351, r >= 8192 && r <= 8205, r >= 8208 && r <= 8223, r >= 8242 && r <= 8247:
			n++
		default:
			n += 2
		}
	}
	return n + 23*len(urls)
}

// paragraphs splits on blank lines.
func paragraphs(s string) []string {
	var out []string
	for _, p := range regexp.MustCompile(`\n\s*\n`).Split(strings.TrimSpace(s), -1) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(l)
}

func hasQuestionOrStep(s string) bool {
	if strings.Contains(s, "?") {
		return true
	}
	low := strings.ToLower(humanizeNormalize(s))
	for _, v := range []string{"apply", "try ", "try it", "read ", "link", "message me", "dm me", "reach out", "sign up", "join", "check out",
		"download", "register", "send me", "email", "reply", "comment", "star ", "install", "book", "grab", "see ", "visit", "subscribe", "watch", "share your", "tell me", "i'd love", "would love"} {
		if strings.Contains(low, v) {
			return true
		}
	}
	return false
}

var firstPersonRe = regexp.MustCompile(`(?i)\b(i|i'm|i've|my|me|we|we're|our|us)\b`)

func firstPerson(s string) bool { return firstPersonRe.MatchString(humanizeNormalize(s)) }

func sortedKeys(m map[string]bool) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// --------------------------------------------------- repetition

var stopwords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an the and or but if of to in on at by for with from as is are was were be been being it its it's this that these those i i'm i've me my we we're our us you your they them their he she his her so than then there here what which who when where how not no do does did have has had will would can could just also about into over after before up out more most very too only all any some our`) {
		stopwords[w] = true
	}
}

// contentWords are the distinct words of s that carry meaning.
func contentWords(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(humanizeNormalize(s)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' }) {
		if !stopwords[w] && len(w) > 1 {
			out[w] = true
		}
	}
	return out
}

// similar reports whether two sentences say mostly the same thing: at
// least 60% of the shorter one's content words (and at least 4 of them)
// appear in the other.
func similar(a, b string) bool { return similarAt(a, b, 0.6) }

func similarAt(a, b string, threshold float64) bool {
	wa, wb := contentWords(a), contentWords(b)
	small, big := wa, wb
	if len(wb) < len(wa) {
		small, big = wb, wa
	}
	if len(small) < 4 {
		return len(small) >= 3 && len(small) == len(big) && overlapCount(small, big) == len(small)
	}
	return float64(overlapCount(small, big))/float64(len(small)) >= threshold
}

func overlapCount(a, b map[string]bool) int {
	n := 0
	for w := range a {
		if b[w] {
			n++
		}
	}
	return n
}

func sentencesOf(s string) []string {
	var out []string
	for _, p := range paragraphs(s) {
		out = append(out, humanize.Sentences(strings.ReplaceAll(p, "\n", " "))...)
	}
	return out
}

// repetitionProblems finds body sentences that restate the hook and body
// sentences that repeat each other.
func repetitionProblems(hook, body string) []Problem {
	var ps []Problem
	// A closing question naturally refers back to the post, so questions
	// are not counted as repetition.
	hs := sentencesOf(hook)
	var bs []string
	for _, s := range sentencesOf(body) {
		if !strings.HasSuffix(strings.TrimSpace(s), "?") {
			bs = append(bs, s)
		}
	}
	for _, b := range bs {
		for _, h := range hs {
			if similar(h, b) {
				ps = append(ps, errorf("body.repeat", "The body repeats the hook: %q. Continue from the hook with something new.", b))
				break
			}
		}
	}
	for i := 0; i < len(bs); i++ {
		for j := i + 1; j < len(bs); j++ {
			if similarAt(bs[i], bs[j], 0.7) {
				ps = append(ps, errorf("body.repeat", "These sentences say the same thing: %q and %q. Keep one.", bs[i], bs[j]))
			}
		}
	}
	return ps
}

// dropRepeatedHook removes body sentences that restate a hook sentence.
func dropRepeatedHook(hook, body string) string {
	hs := sentencesOf(hook)
	var paras []string
	for _, p := range paragraphs(body) {
		var keep []string
		for _, s := range humanize.Sentences(strings.ReplaceAll(p, "\n", " ")) {
			dup := false
			for _, h := range hs {
				if similar(h, s) {
					dup = true
				}
			}
			if !dup {
				keep = append(keep, s)
			}
		}
		if len(keep) > 0 {
			if strings.Contains(p, "\n") && len(keep) == len(humanize.Sentences(strings.ReplaceAll(p, "\n", " "))) {
				paras = append(paras, p) // untouched: keep its line breaks
			} else {
				paras = append(paras, strings.Join(keep, " "))
			}
		}
	}
	return strings.Join(paras, "\n\n")
}
