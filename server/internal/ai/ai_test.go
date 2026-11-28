package ai

import (
	"strings"
	"testing"
)

func TestTruncateRespectsUTF16Limit(t *testing.T) {
	s := strings.Repeat("hello world ", 50) + "😀😀"
	for _, limit := range []int{10, 50, 280} {
		out := Truncate(s, limit)
		if Len(out) > limit || !strings.HasSuffix(out, "…") {
			t.Errorf("Truncate(%d) = %q (len %d)", limit, out, Len(out))
		}
	}
	if Truncate("short", 280) != "short" {
		t.Error("short text must be unchanged")
	}
	emoji := strings.Repeat("😀", 200)
	if out := Truncate(emoji, 280); Len(out) > 280 {
		t.Errorf("emoji truncation len %d", Len(out))
	}
}

func TestSplitRedditDraft(t *testing.T) {
	for in, want := range map[string][2]string{
		"# Why Go?\n\nBody text":     {"Why Go?", "Body text"},
		"**Title: Hello**\nBody":     {"Hello", "Body"},
		"Just a title":               {"Just a title", ""},
		"  Title  \n\n\n  Body  \n ": {"Title", "Body"},
	} {
		title, body := SplitRedditDraft(in)
		if title != want[0] || body != want[1] {
			t.Errorf("Split(%q) = %q, %q", in, title, body)
		}
	}
}

func TestCleanStripsPlatformPrefix(t *testing.T) {
	if got := clean("LinkedIn: Big news"); got != "Big news" {
		t.Errorf("clean = %q", got)
	}
	if got := clean("# Heading\nrest"); got != "Heading\nrest" {
		t.Errorf("clean = %q", got)
	}
}

func TestProviderSelection(t *testing.T) {
	if (&Client{cfg: Config{OpenAIKey: "k"}}).ProviderName() != "openai" {
		t.Error("OpenAI only")
	}
	if (&Client{cfg: Config{OpenRouterKey: "k", OpenAIKey: "k"}}).ProviderName() != "openrouter" {
		t.Error("OpenRouter is preferred when its key is set")
	}
	if (&Client{}).Configured() {
		t.Error("no keys means not configured")
	}
}
