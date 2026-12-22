package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/config"
)

// ancestorClient serves TweetDetail pages keyed by focalTweetId so the walk
// up the chain can be exercised without the network.
func ancestorClient(t *testing.T, pages map[string]map[string]any) *WebClient {
	t.Helper()
	client := NewWebClient(&config.Config{AuthToken: "auth", CT0: "csrf", TweetDetailQID: "detail-qid"})
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		vars := req.URL.Query().Get("variables")
		var decoded map[string]any
		if err := json.Unmarshal([]byte(vars), &decoded); err != nil {
			t.Fatalf("variables: %v", err)
		}
		focal, _ := decoded["focalTweetId"].(string)
		body, ok := pages[focal]
		if !ok {
			return response(http.StatusOK, `{"data":{"threaded_conversation_with_injections_v2":{"instructions":[]}}}`), nil
		}
		raw, _ := json.Marshal(body)
		return response(http.StatusOK, string(raw)), nil
	})}
	return client
}

func tweetDetailPage(id, text, parent string) map[string]any {
	legacy := map[string]any{"full_text": text}
	if parent != "" {
		legacy["in_reply_to_status_id_str"] = parent
	}
	return map[string]any{"data": map[string]any{"threaded_conversation_with_injections_v2": map[string]any{
		"instructions": []any{map[string]any{"entries": []any{
			map[string]any{"content": map[string]any{"itemContent": map[string]any{
				"tweet_results": map[string]any{"result": map[string]any{"rest_id": id, "legacy": legacy}},
			}}},
		}}},
	}}}
}

func TestFetchAncestorsWalksChainRootFirst(t *testing.T) {
	client := ancestorClient(t, map[string]map[string]any{
		"parent":      tweetDetailPage("parent", "the parent", "grandparent"),
		"grandparent": tweetDetailPage("grandparent", "the root", ""),
	})
	focal := TimelinePost{ID: "focal", InReplyToID: "parent"}
	ancestors := client.FetchAncestors(context.Background(), focal, 3)
	if len(ancestors) != 2 {
		t.Fatalf("ancestors = %+v", ancestors)
	}
	if ancestors[0].ID != "grandparent" || ancestors[0].Depth != -2 || ancestors[1].ID != "parent" || ancestors[1].Depth != -1 {
		t.Fatalf("order/depth = %+v", ancestors)
	}
	if ancestors[1].Text != "the parent" {
		t.Fatalf("text = %q", ancestors[1].Text)
	}
}

func TestFetchAncestorsStopsAtMaxDepthAndMissingParent(t *testing.T) {
	client := ancestorClient(t, map[string]map[string]any{
		"p1": tweetDetailPage("p1", "p1", "p2"),
		"p2": tweetDetailPage("p2", "p2", "p3"),
		"p3": tweetDetailPage("p3", "p3", ""),
	})
	// maxDepth=2 leaves the grandparent out.
	ancestors := client.FetchAncestors(context.Background(), TimelinePost{ID: "f", InReplyToID: "p1"}, 2)
	if len(ancestors) != 2 || ancestors[0].ID != "p2" || ancestors[0].Depth != -2 {
		t.Fatalf("depth cap: %+v", ancestors)
	}
	// A parent X no longer returns keeps the part of the chain already found.
	partial := ancestorClient(t, map[string]map[string]any{
		"p1": tweetDetailPage("p1", "p1", "p2"),
		"p2": tweetDetailPage("p2", "p2", "gone"),
	})
	ancestors = partial.FetchAncestors(context.Background(), TimelinePost{ID: "f", InReplyToID: "p1"}, 5)
	if len(ancestors) != 2 || ancestors[1].ID != "p1" || ancestors[0].ID != "p2" {
		t.Fatalf("partial chain: %+v", ancestors)
	}
	// A root post short-circuits with no requests.
	if got := client.FetchAncestors(context.Background(), TimelinePost{ID: "root"}, 3); got != nil {
		t.Fatalf("root should have no ancestors: %+v", got)
	}
}

func TestFetchAncestorsStopsOnCycles(t *testing.T) {
	client := ancestorClient(t, map[string]map[string]any{
		"a": tweetDetailPage("a", "a", "b"),
		"b": tweetDetailPage("b", "b", "a"),
	})
	ancestors := client.FetchAncestors(context.Background(), TimelinePost{ID: "f", InReplyToID: "a"}, 5)
	if len(ancestors) != 2 {
		t.Fatalf("cycle was not stopped: %+v", ancestors)
	}
}

func TestFetchUserPostsCachesClassicDiscoveryFailure(t *testing.T) {
	discoverCalls := 0
	client := NewWebClient(&config.Config{AuthToken: "auth", CT0: "csrf"})
	client.discover = func(context.Context, string, string, string) (string, error) {
		discoverCalls++
		return "", errors.New("scanned 0 bundles")
	}
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "/i/api/graphql/") {
			return response(http.StatusOK, ssrFixtureHTML), nil
		}
		return response(http.StatusOK, webTimelineFixture), nil
	})}
	user := &User{ID: "42", Handle: "alice"}
	for i := 0; i < 3; i++ {
		if _, err := client.FetchUserPosts(context.Background(), user, "", 20); err != nil {
			t.Fatal(err)
		}
	}
	if discoverCalls != 1 {
		t.Fatalf("classic discovery retried %d times; want 1 (failure cached)", discoverCalls)
	}
}
