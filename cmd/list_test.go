package cmd

import "testing"

func TestParseListTarget(t *testing.T) {
	cases := map[string]string{
		"1234567890":                          "1234567890",
		"https://x.com/i/lists/123":           "123",
		"x.com/i/lists/123":                   "123",
		"https://twitter.com/alice/lists/456": "456",
		"https://x.com/i/lists/789?ref=1":     "789",
	}
	for raw, want := range cases {
		got, err := parseListTarget(raw)
		if err != nil || got != want {
			t.Fatalf("parseListTarget(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for _, raw := range []string{"", "https://example.com/i/lists/123", "https://x.com/i/lists/abc", "https://x.com/alice"} {
		if _, err := parseListTarget(raw); err == nil {
			t.Fatalf("parseListTarget(%q) should fail", raw)
		}
	}
}
