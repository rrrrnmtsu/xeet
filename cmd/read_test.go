package cmd

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/melqtx/xeet/pkg/api"
)

func TestParseStatusTarget(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"1234567890", "1234567890"},
		{"  1234567890  ", "1234567890"},
		{"https://x.com/alice/status/123", "123"},
		{"https://twitter.com/alice/status/123", "123"},
		{"x.com/alice/status/123", "123"},
		{"https://mobile.twitter.com/alice/status/123", "123"},
		{"https://x.com/i/web/status/123", "123"},
		{"https://x.com/i/status/123", "123"},
		{"https://x.com/alice/status/123?ref=share&s=09", "123"},
		{"https://x.com/alice/status/123#m", "123"},
		{"https://x.com/alice/status/123/photo/1", "123"},
	}
	for _, tc := range cases {
		got, err := parseStatusTarget(tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("parseStatusTarget(%q) = %q, %v; want %q", tc.raw, got, err, tc.want)
		}
	}
}

func TestParseStatusTargetRejects(t *testing.T) {
	for _, raw := range []string{
		"https://example.com/status/123",
		"https://x.com/alice",
		"https://x.com/alice/status/abc",
		"https://x.com/alice/status/",
	} {
		if _, err := parseStatusTarget(raw); err == nil {
			t.Fatalf("parseStatusTarget(%q) should have failed", raw)
		}
	}
}

func TestPrintPostTextShape(t *testing.T) {
	post := api.TimelinePost{
		ID: "123", Handle: "alice", AuthorName: "Alice",
		Text: "hello\nworld", CreatedAt: time.Date(2026, 12, 20, 15, 4, 0, 0, time.UTC),
		LikeCount: 12, RepostCount: 3, ReplyCount: 4, ViewCount: "1,234", EngagementKnown: true,
		Media: []api.TimelineMedia{{URL: "https://pbs.twimg.com/media/x.jpg", Type: "photo", AltText: "a cat"}},
	}
	var out bytes.Buffer
	printPostText(&out, post, 0, "")
	text := out.String()
	for _, want := range []string{
		"Alice (@alice)",
		"2026-12-20 15:04",
		"https://x.com/alice/status/123",
		"hello\n  world",
		"[photo https://pbs.twimg.com/media/x.jpg — alt: a cat]",
		"♡ 12 · 3 reposts · 4 replies · 1,234 views",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("render missing %q:\n%s", want, text)
		}
	}
}

func TestPrintPostTextReplyIndent(t *testing.T) {
	reply := api.TimelinePost{ID: "124", Handle: "bob", AuthorName: "Bob", Text: "a reply", InReplyToID: "123"}
	var out bytes.Buffer
	printPostText(&out, reply, 1, "↳ ")
	if !strings.Contains(out.String(), "  ↳ Bob (@bob)") {
		t.Fatalf("reply not indented under its parent:\n%s", out.String())
	}
}

func TestFetchConversationDedupesPages(t *testing.T) {
	pageOf := func(ids ...string) *api.ConversationPage {
		page := &api.ConversationPage{}
		for _, id := range ids {
			page.Posts = append(page.Posts, api.ConversationPost{TimelinePost: api.TimelinePost{ID: id}})
		}
		if len(ids) < 3 {
			page.Cursor = "next"
		}
		return page
	}
	pages := []*api.ConversationPage{pageOf("1", "2"), pageOf("2", "3"), pageOf("3")}
	var client stubConversationClient
	client.pages = pages
	conversation, err := fetchConversation(t.Context(), &client, "1", 5)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, post := range conversation.Posts {
		ids = append(ids, post.ID)
	}
	if strings.Join(ids, ",") != "1,2,3" {
		t.Fatalf("conversation posts %v, want [1 2 3] with repeats dropped", ids)
	}
}

// stubConversationClient replays canned pages and records what the walker
// asked for.
type stubConversationClient struct {
	pages []*api.ConversationPage
	calls []string
}

func (s *stubConversationClient) FetchTweetDetail(_ context.Context, tweetID, cursor string, count int) (*api.ConversationPage, error) {
	s.calls = append(s.calls, cursor)
	if len(s.pages) == 0 {
		return &api.ConversationPage{}, nil
	}
	page := s.pages[0]
	s.pages = s.pages[1:]
	return page, nil
}

func TestSearchUpToStopsAtLimitAndCursor(t *testing.T) {
	page := func(ids ...string) *api.TimelinePage {
		result := &api.TimelinePage{}
		for _, id := range ids {
			result.Posts = append(result.Posts, api.TimelinePost{ID: id})
		}
		result.Cursor = "next"
		return result
	}
	client := stubSearchClient{pages: []*api.TimelinePage{
		page("1", "2", "3"), page("3", "4", "5"),
	}}
	results, err := searchUpTo(t.Context(), &client, "q", 5, 5, false)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, post := range results.Posts {
		ids = append(ids, post.ID)
	}
	if strings.Join(ids, ",") != "1,2,3,4,5" {
		t.Fatalf("results %v, want deduped [1 2 3 4 5]", ids)
	}
	// Two pages served five unique posts; no third page needed.
	if len(client.calls) != 2 {
		t.Fatalf("%d page fetches, want 2", len(client.calls))
	}
}

// stubSearchClient replays canned search pages.
type stubSearchClient struct {
	pages []*api.TimelinePage
	calls []string
}

func (s *stubSearchClient) FetchSearchTimeline(_ context.Context, _, cursor string, _ int) (*api.TimelinePage, error) {
	s.calls = append(s.calls, "top:"+cursor)
	if len(s.pages) == 0 {
		return &api.TimelinePage{}, nil
	}
	page := s.pages[0]
	s.pages = s.pages[1:]
	return page, nil
}

func (s *stubSearchClient) FetchSearchLatest(_ context.Context, _, cursor string, _ int) (*api.TimelinePage, error) {
	s.calls = append(s.calls, "latest:"+cursor)
	if len(s.pages) == 0 {
		return &api.TimelinePage{}, nil
	}
	page := s.pages[0]
	s.pages = s.pages[1:]
	return page, nil
}

func TestPrintPostTextShowsQuoted(t *testing.T) {
	post := api.TimelinePost{ID: "2", Handle: "alice", AuthorName: "Alice", Text: "look at this",
		Quoted: &api.QuotedPost{ID: "1", Handle: "bob", AuthorName: "Bob", Text: "quoted\n text"}}
	var out bytes.Buffer
	printPostText(&out, post, 0, "")
	if !strings.Contains(out.String(), "↪ quoting @bob: quoted text") {
		t.Fatalf("quoted context missing:\n%s", out.String())
	}
}
