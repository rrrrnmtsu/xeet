package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/api"
)

func TestGetXPostReturnsPostAncestorsAndReplies(t *testing.T) {
	fake := &fakeSession{threads: map[string]*api.ConversationPage{
		"123:": {
			Posts: []api.ConversationPost{
				{TimelinePost: api.TimelinePost{ID: "123", Handle: "alice", Text: "focal"}, Depth: 0},
				{TimelinePost: api.TimelinePost{ID: "124", Handle: "bob", Text: "reply", InReplyToID: "123"}, Depth: 1},
			},
			Ancestors: []api.ConversationPost{
				{TimelinePost: api.TimelinePost{ID: "100", Handle: "carol", Text: "root"}, Depth: -2},
				{TimelinePost: api.TimelinePost{ID: "110", Handle: "dave", Text: "parent"}, Depth: -1},
			},
		},
	}}
	h := newHarness(t, twoAccountStore(), fake, nil)
	result, raw := h.call(ToolGetPost, map[string]any{
		"post_id":    "https://x.com/alice/status/123",
		"account_id": "@alice",
	})
	if result.IsError {
		t.Fatalf("unexpected error result: %s", raw)
	}
	var parsed ThreadResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatalf("decode: %v\n%s", err, raw)
	}
	if parsed.Status != StatusOK || parsed.Post == nil || parsed.Post.ID != "123" {
		t.Fatalf("result = %+v", parsed)
	}
	if len(parsed.Ancestors) != 2 || parsed.Ancestors[0].ID != "100" || parsed.Ancestors[1].ID != "110" {
		t.Fatalf("ancestors = %+v", parsed.Ancestors)
	}
	if len(parsed.Replies) != 1 || parsed.Replies[0].ID != "124" || parsed.Replies[0].Depth != 1 {
		t.Fatalf("replies = %+v", parsed.Replies)
	}
}

func TestGetXPostRejectsNonStatusInput(t *testing.T) {
	h := newHarness(t, twoAccountStore(), &fakeSession{}, nil)
	result, raw := h.call(ToolGetPost, map[string]any{"post_id": "https://example.com/status/1", "account_id": "@alice"})
	if !result.IsError || !strings.Contains(raw, string(CodeInvalidArgument)) {
		t.Fatalf("expected invalid argument failure: %s", raw)
	}
}

func TestGetXPostWalksPagesAndDedupes(t *testing.T) {
	fake := &fakeSession{threads: map[string]*api.ConversationPage{
		"123:": {
			Posts: []api.ConversationPost{
				{TimelinePost: api.TimelinePost{ID: "123", Text: "focal"}, Depth: 0},
				{TimelinePost: api.TimelinePost{ID: "124", Text: "r1"}, Depth: 1},
			},
			Cursor: "next",
		},
		"123:next": {
			Posts: []api.ConversationPost{
				{TimelinePost: api.TimelinePost{ID: "124", Text: "r1"}, Depth: 1},
				{TimelinePost: api.TimelinePost{ID: "125", Text: "r2"}, Depth: 1},
			},
		},
	}}
	h := newHarness(t, twoAccountStore(), fake, nil)
	result, raw := h.call(ToolGetPost, map[string]any{"post_id": "123", "pages": 2, "account_id": "@alice"})
	if result.IsError {
		t.Fatalf("unexpected error: %s", raw)
	}
	var parsed ThreadResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatal(err)
	}
	if len(parsed.Replies) != 2 || parsed.PagesFetched != 2 || parsed.HasMore {
		t.Fatalf("replies=%d pages=%d has_more=%v", len(parsed.Replies), parsed.PagesFetched, parsed.HasMore)
	}
}

func TestGetXPostEmptyWhenPostMissing(t *testing.T) {
	fake := &fakeSession{threads: map[string]*api.ConversationPage{"123:": {}}}
	h := newHarness(t, twoAccountStore(), fake, nil)
	result, raw := h.call(ToolGetPost, map[string]any{"post_id": "123", "account_id": "@alice"})
	if result.IsError {
		t.Fatalf("missing post should be empty, not error: %s", raw)
	}
	var parsed ThreadResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Status != StatusEmpty || parsed.Post != nil {
		t.Fatalf("status=%q post=%v", parsed.Status, parsed.Post)
	}
}

var _ = context.Background

func TestGetXPostNextCursorRoundTrip(t *testing.T) {
	fake := &fakeSession{threads: map[string]*api.ConversationPage{
		"123:": {
			Posts:  []api.ConversationPost{{TimelinePost: api.TimelinePost{ID: "123", Text: "focal"}, Depth: 0}},
			Cursor: "CUR1",
		},
		"123:CUR1": {
			Posts: []api.ConversationPost{{TimelinePost: api.TimelinePost{ID: "125", Text: "r2"}, Depth: 1}},
		},
	}}
	h := newHarness(t, twoAccountStore(), fake, nil)
	_, raw := h.call(ToolGetPost, map[string]any{"post_id": "123", "account_id": "@alice"})
	var first ThreadResult
	if err := json.Unmarshal([]byte(raw), &first); err != nil {
		t.Fatal(err)
	}
	if !first.HasMore || first.NextCursor == nil {
		t.Fatalf("first call: has_more=%v cursor=%v", first.HasMore, first.NextCursor)
	}
	_, raw = h.call(ToolGetPost, map[string]any{"post_id": "123", "account_id": "@alice", "cursor": *first.NextCursor})
	var second ThreadResult
	if err := json.Unmarshal([]byte(raw), &second); err != nil {
		t.Fatal(err)
	}
	if second.Status != StatusOK || len(second.Replies) != 1 || second.Replies[0].ID != "125" || second.HasMore {
		t.Fatalf("second call: %+v", second)
	}
	// A cursor issued for another post is rejected.
	result, raw := h.call(ToolGetPost, map[string]any{"post_id": "999", "account_id": "@alice", "cursor": *first.NextCursor})
	if !result.IsError {
		t.Fatalf("foreign cursor was accepted: %s", raw)
	}
}

func TestGetXUserReturnsProfileAndPosts(t *testing.T) {
	fake := &fakeSession{
		users: map[string]*api.User{"alice": {ID: "42", Handle: "alice", Name: "Alice", Bio: "hi", Followers: 10}},
		userPosts: map[string]page{
			"alice:": {posts: []api.TimelinePost{
				{ID: "1", Handle: "alice", Text: "p1"},
				{ID: "2", Handle: "alice", Text: "p2"},
			}, cursor: "NEXT"},
		},
	}
	h := newHarness(t, twoAccountStore(), fake, nil)
	result, raw := h.call(ToolGetUser, map[string]any{"handle": "https://x.com/alice", "account_id": "@alice", "limit": 1})
	if result.IsError {
		t.Fatalf("unexpected error: %s", raw)
	}
	var parsed UserResult
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Status != StatusOK || parsed.User == nil || parsed.User.Handle != "alice" || parsed.User.Followers != 10 {
		t.Fatalf("result = %+v", parsed)
	}
	if len(parsed.Posts) != 1 || parsed.Posts[0].ID != "1" || !parsed.HasMore || parsed.NextCursor == nil {
		t.Fatalf("posts=%+v has_more=%v cursor=%v", parsed.Posts, parsed.HasMore, parsed.NextCursor)
	}
}

func TestGetXUserRejectsBadHandle(t *testing.T) {
	h := newHarness(t, twoAccountStore(), &fakeSession{}, nil)
	result, raw := h.call(ToolGetUser, map[string]any{"handle": "https://example.com/alice", "account_id": "@alice"})
	if !result.IsError || !strings.Contains(raw, string(CodeInvalidArgument)) {
		t.Fatalf("expected invalid argument failure: %s", raw)
	}
}
