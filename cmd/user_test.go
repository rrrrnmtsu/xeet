package cmd

import (
	"bytes"
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/api"
)

func TestParseHandleTarget(t *testing.T) {
	cases := map[string]string{
		"@alice":                           "alice",
		"alice":                            "alice",
		"https://x.com/alice":              "alice",
		"https://twitter.com/alice/":       "alice",
		"x.com/alice":                      "alice",
		"https://x.com/alice?ref=share":    "alice",
		"https://x.com/alice/with_replies": "alice",
	}
	for raw, want := range cases {
		got, err := parseHandleTarget(raw)
		if err != nil || got != want {
			t.Fatalf("parseHandleTarget(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "@", "https://example.com/alice", "https://x.com/"} {
		if _, err := parseHandleTarget(raw); err == nil {
			t.Fatalf("parseHandleTarget(%q) should fail", raw)
		}
	}
}

func TestPrintUserText(t *testing.T) {
	cmd := userCmd
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.Flags().Lookup("json").Value.Set("false")
	userJSON = false
	profile := &api.User{ID: "1", Handle: "alice", Name: "Alice", Bio: "hello\nthere",
		Followers: 10, Following: 2, Tweets: 3, Verified: true}
	page := &api.TimelinePage{Posts: []api.TimelinePost{{ID: "9", Handle: "alice", Text: "hi"}}}
	if err := printUser(cmd, profile, page); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	for _, want := range []string{"Alice (@alice) ✓", "https://x.com/alice", "  hello", "  there",
		"10 followers · 2 following · 3 posts", "https://x.com/alice/status/9", "hi"} {
		if !strings.Contains(text, want) {
			t.Fatalf("output missing %q:\n%s", want, text)
		}
	}
}
