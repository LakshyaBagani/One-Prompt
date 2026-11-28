package ai

import (
	"strings"

	"github.com/LakshyaBagani/One-Prompt/server/internal/ai/humanize"
)

// Instagram: a caption whose first line works as the hook before "more"
// (about 125 characters), then the body, then 3-8 relevant hashtags at the
// end or in the first comment, plus alt text for the image. Posting needs
// an image, so the result says so when none is attached.

const (
	igLimit     = 2200
	igHookLimit = 125
	igMinTags   = 3
	igMaxTags   = 8
	igAltLimit  = 250
)

type instagramGen struct{}

func init() { register(instagramGen{}) }

func (instagramGen) ID() string { return "instagram" }

// Versions: the first is production, chosen by the benchmark.
func (instagramGen) Versions() []string { return []string{"examples", "rules", "plan"} }

const igIntro = `You write Instagram captions for one person, from their rough notes, in their voice. The caption goes under an image; the feed shows only the first line (about 125 characters) before "more".`

const igRules = `Write the caption like this:
- hook: the caption's first line, under 125 characters. Specific and concrete, so people tap "more". It can refer to the image only in ways the notes support.
- body: the rest of the caption, continuing from the hook without repeating it: two to four short paragraphs with line breaks, warm and conversational, using the concrete details in the notes. End with a real question or one clear next step. Links in captions are not clickable, so never paste a URL; if a link is given, refer to the place in words the notes support (for example "on the Rawhide Co site" or "registration is open") and do not claim it is in the bio.
- hashtags: 3 to 8 specific, relevant hashtags (a mix of niche and broader topic tags), never spam tags like #like4like or #followforfollow.
- hashtagPlacement: "caption" to put them at the end of the caption, or "firstComment" to post them as the first comment.
- altText: alt text for the image, under 125 characters, describing what the image most likely shows based on the notes, in plain words (for example "Screenshot of a dashboard listing scheduled posts"). Do not invent details the notes do not support.
- angle: 2 to 5 words naming the angle. why: one short line on why it works on Instagram.
No hashtags inside the hook or body, no engagement bait ("double tap if", "tag a friend").`

const igExamples = `Two examples of the voice wanted (notes, then one variant). Do not copy their wording; match their plainness.

Notes: "first conference talk today at pyconf hyderabad, was terrified, 40 people came, slides on observability for small teams" (image attached)
hook: Gave my first conference talk today at PyConf Hyderabad.
body: I was terrified all morning. 40 people came to hear about observability for small teams, which I still can't quite believe.

If you've given your first talk recently, what helped with the nerves?
hashtags: ["#PyConf", "#Python", "#Observability", "#PublicSpeaking", "#DevCommunity"]
altText: "Speaker presenting slides at PyConf Hyderabad"

Notes: "launched my pottery shop online, small batch mugs, glazes I mix myself, ships within india" (image attached)
hook: My pottery shop is finally online, starting with a small batch of mugs.
body: Every glaze on them is one I mixed myself, so no two mugs look quite the same.

They ship anywhere in India, and the shop is open now.
hashtags: ["#HandmadePottery", "#Ceramics", "#PotteryIndia", "#HandmadeMugs", "#SmallBatch"]
altText: "Handmade ceramic mugs with mixed glazes"`

const igPlan = `Before writing, fill "plan": every concrete fact in the notes (copied exactly) and who reads this. Use only facts from plan.facts.`

func (instagramGen) System(version string) string {
	parts := []string{igIntro, igRules}
	switch version {
	case "examples":
		parts = append(parts, igExamples)
	case "plan":
		parts = append(parts, igPlan)
	}
	parts = append(parts, noRepeatRule, factRule, humanize.PromptRules(), `Reply with JSON only, matching the schema.`)
	return strings.Join(parts, "\n\n")
}

func (instagramGen) Schema(version string) map[string]any {
	v := sObj([]string{"hook", "body", "hashtags", "hashtagPlacement", "altText", "angle", "why"}, map[string]any{
		"angle":            sStr("2-5 words naming the angle"),
		"why":              sStr("one short line: why this angle works on Instagram"),
		"hook":             sStr("first line of the caption, under 125 characters"),
		"body":             sStr("rest of the caption, no hashtags"),
		"hashtags":         sArr(sStr("one hashtag like #Ceramics"), "3 to 8 relevant hashtags"),
		"hashtagPlacement": sEnum("where the hashtags go", "caption", "firstComment"),
		"altText":          sStr("alt text for the image, under 125 characters"),
	})
	return variantSchema(v, version == "plan")
}

func (instagramGen) Angles() []string {
	return []string{
		"news first: the first line states the news or result",
		"detail first: the first line is a concrete detail people can picture",
		"story first: the first line starts the story behind it, told in order",
	}
}

func (instagramGen) StreamFields() []string { return []string{"hook", "body"} }

func (instagramGen) Extra(b Brief) string {
	if b.ImageCount == 0 {
		return "No image is attached yet; write the caption anyway and keep the alt text generic.\n"
	}
	return ""
}

func (instagramGen) Parse(raw []byte) ([]Variant, error) {
	ms, err := parseVariants(raw)
	if err != nil {
		return nil, err
	}
	var vs []Variant
	for _, m := range ms {
		v := Variant{Angle: str(m, "angle"), Why: str(m, "why"), Hook: str(m, "hook"), Body: str(m, "body"), Hashtags: strs(m, "hashtags"),
			HashtagPlacement: str(m, "hashtagPlacement"), AltText: str(m, "altText"), raw: m}
		if v.Hook == "" && v.Body == "" {
			continue
		}
		vs = append(vs, v)
	}
	return vs, nil
}

func (instagramGen) Raw(v Variant) map[string]any {
	return map[string]any{"angle": v.Angle, "why": v.Why, "hook": v.Hook, "body": v.Body, "hashtags": toAnySlice(v.Hashtags),
		"hashtagPlacement": v.HashtagPlacement, "altText": v.AltText}
}

func (instagramGen) Assemble(v *Variant, b Brief) {
	body, tags := splitTrailingTags(v.Body)
	v.Body = body
	v.Hashtags = normalizeTags(append(v.Hashtags, tags...), -1)
	if v.HashtagPlacement != "firstComment" {
		v.HashtagPlacement = "caption"
	}
	tagLine := strings.Join(v.Hashtags, " ")
	if v.HashtagPlacement == "caption" {
		v.Text = joinParts(v.Hook, v.Body, tagLine)
		v.FirstComment = ""
	} else {
		v.Text = joinParts(v.Hook, v.Body)
		v.FirstComment = tagLine
	}
	v.CharCount = Len(v.Text)
}

func (instagramGen) Check(v Variant, b Brief) []Problem {
	var ps []Problem
	if v.CharCount > igLimit {
		ps = append(ps, errorf("limit", "The caption is %d characters; Instagram allows %d.", v.CharCount, igLimit))
	}
	if v.Hook == "" {
		ps = append(ps, errorf("hook.missing", "The first line is empty."))
	} else if n := Len(firstLine(v.Hook)); n > igHookLimit {
		ps = append(ps, errorf("hook.length", "The first line is %d characters; keep it under %d so it shows before \"more\".", n, igHookLimit))
	}
	ps = append(ps, repetitionProblems(v.Hook, v.Body)...)
	if n := len(v.Hashtags); n < igMinTags || n > igMaxTags {
		ps = append(ps, errorf("hashtags.count", "%d hashtags; use 3 to 8 relevant ones.", n))
	}
	if tags := inlineTags(v.Hook + "\n" + v.Body); len(tags) > 0 {
		ps = append(ps, errorf("hashtags.inline", "Hashtags inside the caption text (%s); put them in the hashtags list.", strings.Join(tags, " ")))
	}
	if v.AltText == "" {
		ps = append(ps, errorf("alt.missing", "Alt text for the image is missing."))
	} else if Len(v.AltText) > igAltLimit {
		ps = append(ps, errorf("alt.length", "The alt text is %d characters; keep it under 125.", Len(v.AltText)))
	}
	if urlRe.MatchString(v.Hook + v.Body) {
		ps = append(ps, errorf("links.caption", "Remove the URL from the caption; Instagram captions do not make links clickable."))
	}
	if paras := paragraphs(v.Body); len(paras) > 0 && !hasQuestionOrStep(paras[len(paras)-1]) {
		ps = append(ps, warnf("ending", "End with a real question or one clear next step."))
	}
	return ps
}

func (instagramGen) Enforce(v *Variant, b Brief) {
	src := b.FactSource()
	v.Hook = plainText(stripInlineTags(cleanProse(v.Hook, b, src)))
	v.Body = plainText(dropRepeatedHook(v.Hook, stripInlineTags(cleanProse(v.Body, b, src))))
	v.AltText = Truncate(cleanProse(v.AltText, Brief{}, src), igAltLimit)
	v.Hashtags = normalizeTags(v.Hashtags, igMaxTags)
	v.Hook, v.Body = splitHook(v.Hook, v.Body, igHookLimit)
	instagramGen{}.Assemble(v, b)
	if v.CharCount > igLimit {
		tags := 0
		if v.HashtagPlacement == "caption" {
			tags = Len(strings.Join(v.Hashtags, " ")) + 2
		}
		v.Body = fitText(v.Body, igLimit-Len(v.Hook)-2-tags, Len)
		instagramGen{}.Assemble(v, b)
	}
}

func (instagramGen) Prose(v Variant) []string { return []string{v.Hook, v.Body, v.AltText} }

func (instagramGen) Warnings(b Brief) []string {
	var w []string
	if b.ImageCount == 0 {
		w = append(w, "Instagram needs at least one image (JPEG) to publish. Attach one before posting.")
	}
	if len(b.Links) > 0 {
		w = append(w, "Links in Instagram captions are not clickable. Put the link in your bio or a story if you want people to find it.")
	}
	return w
}
