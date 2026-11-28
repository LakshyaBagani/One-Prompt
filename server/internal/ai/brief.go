package ai

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// Brief is what the user asks for: their notes plus options. Only the
// notes (and links) are a source of facts.
type Brief struct {
	Idea          string   `json:"idea"`
	Tone          string   `json:"tone"`     // professional | conversational | storytelling | bold
	Audience      string   `json:"audience"` // free text, optional
	Goal          string   `json:"goal"`     // lesson | announce | hire | promote | discussion
	Length        string   `json:"length"`   // short | standard | long
	Emoji         bool     `json:"emoji"`
	Links         []string `json:"links"`
	ImageCount    int      `json:"imageCount"`
	DocumentCount int      `json:"documentCount"`
	Subreddits    []string `json:"subreddits"`
	// AvoidHooks are hooks from earlier variants; a regenerate asks for
	// different ones.
	AvoidHooks []string `json:"avoidHooks"`
}

var (
	Tones   = []string{"professional", "conversational", "storytelling", "bold"}
	Goals   = []string{"lesson", "announce", "hire", "promote", "discussion"}
	Lengths = []string{"short", "standard", "long"}
)

const (
	IdeaLimit = 5000
	maxLinks  = 5
)

// BriefError is invalid input (HTTP 400).
type BriefError struct{ Message string }

func (e *BriefError) Error() string { return e.Message }

var subredditName = regexp.MustCompile(`^[A-Za-z0-9_]{2,21}$`)

// Normalize trims the brief, fills defaults and rejects invalid options.
func (b *Brief) Normalize() error {
	b.Idea = strings.TrimSpace(b.Idea)
	if b.Idea == "" {
		return &BriefError{"Idea is required"}
	}
	if Len(b.Idea) > IdeaLimit {
		return &BriefError{fmt.Sprintf("Idea is too long (max %d characters)", IdeaLimit)}
	}
	var err error
	if b.Tone, err = oneOf("tone", b.Tone, Tones, ""); err != nil {
		return err
	}
	if b.Goal, err = oneOf("goal", b.Goal, Goals, ""); err != nil {
		return err
	}
	if b.Length, err = oneOf("length", b.Length, Lengths, "standard"); err != nil {
		return err
	}
	b.Audience = strings.TrimSpace(b.Audience)
	if Len(b.Audience) > 200 {
		return &BriefError{"Audience is too long (max 200 characters)"}
	}
	// Links pasted into the notes are links to share too.
	var links []string
	all := append([]string{}, b.Links...)
	for _, u := range urlRe.FindAllString(b.Idea, -1) {
		all = append(all, strings.TrimRight(u, ".,);:!?"))
	}
	seen := map[string]bool{}
	for _, l := range all {
		if seen[strings.TrimSpace(l)] {
			continue
		}
		seen[strings.TrimSpace(l)] = true
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		u, err := url.Parse(l)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return &BriefError{fmt.Sprintf("Invalid link %q (use a full http(s) URL)", l)}
		}
		links = append(links, l)
	}
	if len(links) > maxLinks {
		return &BriefError{fmt.Sprintf("At most %d links", maxLinks)}
	}
	b.Links = links
	var subs []string
	for _, s := range b.Subreddits {
		s = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(s), "/"), "r/")
		if s == "" {
			continue
		}
		if !subredditName.MatchString(s) {
			return &BriefError{fmt.Sprintf("Invalid subreddit %q", s)}
		}
		subs = append(subs, s)
	}
	b.Subreddits = subs
	if b.ImageCount < 0 {
		b.ImageCount = 0
	}
	if b.DocumentCount < 0 {
		b.DocumentCount = 0
	}
	if len(b.AvoidHooks) > 6 {
		b.AvoidHooks = b.AvoidHooks[len(b.AvoidHooks)-6:]
	}
	return nil
}

func oneOf(field, v string, allowed []string, def string) (string, error) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return def, nil
	}
	for _, a := range allowed {
		if v == a {
			return v, nil
		}
	}
	return "", &BriefError{fmt.Sprintf("Unsupported %s %q (use one of: %s)", field, v, strings.Join(allowed, ", "))}
}

// FactSource is the text every claim must trace back to.
func (b Brief) FactSource() string {
	return b.Idea + "\n" + strings.Join(b.Links, "\n") + "\n" + strings.Join(b.Subreddits, " ")
}

var toneGuide = map[string]string{
	"professional":   "professional: clear, measured and precise; plain words; no slang",
	"conversational": "conversational: like talking to a colleague; contractions and simple words",
	"storytelling":   "storytelling: a small story in time order built around one specific moment from the notes",
	"bold":           "bold: a clear opinion stated plainly and confidently, without hedging and without insulting anyone",
}

var goalGuide = map[string]string{
	"lesson":     "share a lesson: what happened, what the writer learned, what they would do differently",
	"announce":   "announce: what is new, who it is for, what they can do with it",
	"hire":       "hire: the role, the team, what the person would work on and how to apply, using only details in the notes",
	"promote":    "promote: the problem it solves, who it is for, one concrete detail, and a clear next step, with no hype",
	"discussion": "start a discussion: a clear position or question with enough context that people can answer from experience",
}

// render writes the brief as the user message for one variant. The system
// prompt stays identical between calls (so the provider's prompt cache
// applies); everything that varies is here.
func (b Brief) render(platform, angle, extra string) string {
	var s strings.Builder
	s.WriteString("Notes from the writer. This is the only source of facts:\n\"\"\"\n")
	s.WriteString(b.Idea)
	s.WriteString("\n\"\"\"\n\n")
	if len(b.Links) > 0 {
		fmt.Fprintf(&s, "Links to share: %s\n", strings.Join(b.Links, " "))
	} else {
		s.WriteString("Links to share: none\n")
	}
	if b.Audience != "" {
		fmt.Fprintf(&s, "Audience: %s\n", b.Audience)
	}
	if b.Goal != "" {
		fmt.Fprintf(&s, "Goal: %s\n", goalGuide[b.Goal])
	}
	if b.Tone != "" {
		fmt.Fprintf(&s, "Tone: %s\n", toneGuide[b.Tone])
	} else {
		s.WriteString("Tone: match the notes\n")
	}
	if b.Emoji {
		s.WriteString("Emoji: allowed, at most 3, never as bullets\n")
	} else {
		s.WriteString("Emoji: none\n")
	}
	if b.ImageCount > 0 {
		fmt.Fprintf(&s, "Images attached: %d (their content is unknown; do not describe details the notes do not mention)\n", b.ImageCount)
	} else {
		s.WriteString("Images attached: none\n")
	}
	if b.DocumentCount > 0 {
		fmt.Fprintf(&s, "Documents attached: %d\n", b.DocumentCount)
	}
	if extra != "" {
		s.WriteString(extra)
		if !strings.HasSuffix(extra, "\n") {
			s.WriteString("\n")
		}
	}
	if len(b.AvoidHooks) > 0 {
		s.WriteString("Earlier hooks the writer did not pick (use different angles and openings):\n")
		for _, h := range b.AvoidHooks {
			fmt.Fprintf(&s, "- %s\n", h)
		}
	}
	if angle != "" {
		fmt.Fprintf(&s, "\nWrite one %s post. Angle for this variant: %s.", Platforms[platform].Name, angle)
	} else {
		fmt.Fprintf(&s, "\nWrite one %s post.", Platforms[platform].Name)
	}
	return s.String()
}

// factRule is shared by every generator prompt.
// noRepeatRule is shared by every generator prompt: the judge's most
// common complaint in the first benchmark round was a body that restated
// the hook or repeated details.
const noRepeatRule = `Include the main news of the notes (what happened, what is new, the result, the role or the date) and their most concrete details; drop minor details before the main one. Every sentence must add something new: never restate the hook in the body and never repeat a detail already given. If the notes are thin, write a tighter post instead of padding it.`

const factRule = `Facts: every sentence must trace back to the notes. Use only what the notes say. Never invent numbers, percentages, results, metrics, names, customers, companies, dates, durations, quotes, awards or links. If the notes have no numbers, write without numbers. You may add a short opinion or reaction in the writer's voice, but not new facts, and do not add motives, feelings, habits, causes, results, plans or lessons the notes do not state. Reflections such as "it taught me…", "this changed how I think about…" or "now I always…" are added facts unless the notes say them. When in doubt, leave it out: a shorter post with only real details beats a fuller one with invented ones. Keep numbers, names, products and technical terms exactly as in the notes, but write clean prose: expand the notes' shorthand ("w/o" is "without", "tue" is "Tuesday", "ppl" is "people", "bc" is "because") and fix their typos and capitalisation.`
