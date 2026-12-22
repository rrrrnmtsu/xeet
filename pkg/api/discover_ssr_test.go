package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/melqtx/xeet/pkg/config"
)

// ssrFixtureHTML mimics the x-web profile page: one format-A record (id +
// name, JS variables) and two format-B records (key + escaped variables JSON).
const ssrFixtureHTML = `<!DOCTYPE html><html><body><script>self.__next_f.push([1,"{\"userByScreenNameQuery\":{\"id\":\"gFItwaarqCVk6mXBeVywRA\",\"name\":\"UserByScreenName\"}}"])</script>` +
	`$R[46]={kind:1,requestId:2,key:"-TgDnk4KuUMkQhj6FHIA4A{\"__relay_internal__pv__xclientsfeaturesappviewerisloggedinrelayprovider\":true,\"count\":20,\"cursor\":null,\"screenName\":\"alice\",\"sortByMostLiked\":null}",name:"UserOriginalsTimeline"}` +
	`{kind:2,key:"gFItwaarqCVk6mXBeVywRA{\"__relay_internal__pv__xclientsfeaturesappviewersendmoneyrelayprovider\":false,\"screenName\":\"alice\",\"withIdentity\":true}",name:"UserByScreenName"}</body></html>`

func TestParseSSRRecordsReadsBothShapes(t *testing.T) {
	records := parseSSRRecords(ssrFixtureHTML)
	ub, ok := records["UserByScreenName"]
	if !ok || ub.QueryID != "gFItwaarqCVk6mXBeVywRA" {
		t.Fatalf("UserByScreenName record = %+v (ok=%v)", ub, ok)
	}
	// Format-B variables must decode back into valid JSON despite the JS
	// escaping in the HTML.
	decoded := map[string]any{}
	if err := json.Unmarshal([]byte(ub.Variables), &decoded); err != nil {
		t.Fatalf("format-B variables are not JSON: %v\n%s", err, ub.Variables)
	}
	if decoded["screenName"] != "alice" {
		t.Fatalf("screenName = %v", decoded["screenName"])
	}
	uot := records["UserOriginalsTimeline"]
	if uot.QueryID != "-TgDnk4KuUMkQhj6FHIA4A" {
		t.Fatalf("UserOriginalsTimeline record = %+v", uot)
	}
	// The format-A record without a variables template still resolves.
	nameOnly := parseSSRRecords(`$R[1]={id:"aBcDeFgHiJkLmNoPqRsTuV",name:"SomeOperation",variables:$R[2]={}}`)
	if rec := nameOnly["SomeOperation"]; rec.QueryID != "aBcDeFgHiJkLmNoPqRsTuV" || rec.Variables != "" {
		t.Fatalf("format-A record = %+v", rec)
	}
}

func TestSSRVarsWithAppliesOverrides(t *testing.T) {
	rec := ssrRecord{Variables: `{"screenName":"alice","cursor":null,"count":20,"relay":true}`}
	got, err := ssrVarsWith(rec, map[string]any{"screenName": "bob", "cursor": "CUR"})
	if err != nil {
		t.Fatal(err)
	}
	decoded := map[string]any{}
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded["screenName"] != "bob" || decoded["cursor"] != "CUR" || decoded["relay"] != true {
		t.Fatalf("vars = %v", decoded)
	}
	// A nil override removes the field.
	withoutRelay, err := ssrVarsWith(rec, map[string]any{"relay": nil})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(withoutRelay, "relay") {
		t.Fatalf("nil override kept the field: %s", withoutRelay)
	}
}

func TestParseUserFromPayloadWebShape(t *testing.T) {
	payload := map[string]any{"data": map[string]any{"user_result_by_screen_name": map[string]any{
		"result": map[string]any{
			"__typename": "User",
			"rest_id":    "830196063684349952",
			"core":       map[string]any{"name": "Miyayu", "screen_name": "miyayu_jp"},
			"profile_bio": map[string]any{
				"description": "bio from web",
				"entities": map[string]any{"url": map[string]any{"urls": []any{
					map[string]any{"expanded_url": "https://miyayu.jp/"},
				}}},
			},
			"location":            map[string]any{"location": "Tokyo"},
			"relationship_counts": map[string]any{"followers": float64(5873), "following": float64(4133)},
			"tweet_counts":        map[string]any{"tweets": float64(16070)},
			"verification":        map[string]any{"is_blue_verified": true},
			"privacy":             map[string]any{"protected": false},
		},
	}}}
	user, ok := parseUserFromPayload(payload)
	if !ok {
		t.Fatal("web-shaped user did not parse")
	}
	if user.ID != "830196063684349952" || user.Handle != "miyayu_jp" || user.Name != "Miyayu" ||
		user.Bio != "bio from web" || user.Location != "Tokyo" || user.Website != "https://miyayu.jp/" ||
		user.Followers != 5873 || user.Following != 4133 || user.Tweets != 16070 || !user.Verified {
		t.Fatalf("user = %+v", user)
	}
}

// webTimelineFixture is a trimmed x-web UserOriginalsTimeline response: one
// tweet in the new details/counts shape plus a bottom cursor.
const webTimelineFixture = `{"data":{"user_result_by_screen_name":{"result":{"__typename":"User","id":"VXNlcjox","profile_user_originals_timeline":{"timeline":{"instructions":[{"__typename":"X","entries":[{"entry_id":"tweet-111","content":{"__typename":"TimelineTimelineItem","itemContent":{"__typename":"TimelineTweet","tweet_results":{"result":{"__typename":"Tweet","rest_id":"111","core":{"user_results":{"result":{"core":{"name":"Alice","screen_name":"alice"}}}},"details":{"full_text":"hello from x-web https://t.co/abc","created_at_ms":1797378340000},"counts":{"reply_count":2,"retweet_count":3,"favorite_count":4},"views":{"count":"62"},"url_entities":[{"url":"https://t.co/abc","expanded_url":"https://example.com/x","display_url":"example.com/x"}],"media_entities2":[{"media_url_https":"https://pbs.twimg.com/media/y.jpg","type":"photo","original_info":{"width":100,"height":50}}]}}}}},{"entry_id":"cursor-bottom-1","content":{"__typename":"TimelineTimelineCursor","cursor_type":"Bottom","value":"CURSOR_NEXT"}}]}]}}}}}}`

func TestParseWebTimelineShape(t *testing.T) {
	var payload any
	if err := json.Unmarshal([]byte(webTimelineFixture), &payload); err != nil {
		t.Fatal(err)
	}
	page := parseTimeline(payload)
	if len(page.Posts) != 1 || page.Posts[0].ID != "111" {
		t.Fatalf("posts = %+v", page.Posts)
	}
	post := page.Posts[0]
	if post.Text != "hello from x-web https://t.co/abc" ||
		post.AuthorName != "Alice" || post.Handle != "alice" ||
		post.LikeCount != 4 || post.RepostCount != 3 || post.ReplyCount != 2 || !post.EngagementKnown ||
		post.ViewCount != "62" || post.CreatedAt.IsZero() {
		t.Fatalf("post = %+v", post)
	}
	if len(post.Media) != 1 || post.Media[0].URL != "https://pbs.twimg.com/media/y.jpg" || post.Media[0].Width != 100 {
		t.Fatalf("media = %+v", post.Media)
	}
	if len(post.Links) != 1 || post.Links[0].Expanded != "https://example.com/x" {
		t.Fatalf("links = %+v", post.Links)
	}
	if page.Cursor != "CURSOR_NEXT" {
		t.Fatalf("cursor = %q", page.Cursor)
	}
}

func webFallbackClient(t *testing.T, handler func(req *http.Request, body string) (*http.Response, error)) *WebClient {
	t.Helper()
	client := NewWebClient(&config.Config{AuthToken: "auth", CT0: "csrf"})
	client.httpClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := ""
		if req.Body != nil {
			raw, _ := io.ReadAll(req.Body)
			body = string(raw)
		}
		return handler(req, body)
	})}
	// Classic discovery fails on x-web accounts; force the SSR fallback.
	client.discover = func(context.Context, string, string, string) (string, error) {
		return "", errors.New("scanned 0 bundles")
	}
	return client
}

func TestFetchUserByScreenNameFallsBackToSSR(t *testing.T) {
	client := webFallbackClient(t, func(req *http.Request, body string) (*http.Response, error) {
		if req.URL.Host == "x.com" && !strings.Contains(req.URL.Path, "/i/api/graphql/") {
			return response(http.StatusOK, ssrFixtureHTML), nil
		}
		if !strings.HasPrefix(req.URL.Path, "/i/api/graphql/gFItwaarqCVk6mXBeVywRA/UserByScreenName") {
			t.Fatalf("unexpected path %q", req.URL.Path)
		}
		if got := req.URL.Query().Get("variables"); !strings.Contains(got, `"screenName":"alice"`) {
			t.Fatalf("variables were not overridden: %s", got)
		}
		return response(http.StatusOK, `{"data":{"user_result_by_screen_name":{"result":{
			"__typename":"User","rest_id":"42","core":{"name":"Alice","screen_name":"alice"},
			"relationship_counts":{"followers":10,"following":2},"tweet_counts":{"tweets":3}
		}}}}`), nil
	})
	user, err := client.FetchUserByScreenName(context.Background(), "@alice")
	if err != nil {
		t.Fatal(err)
	}
	if user.ID != "42" || user.Handle != "alice" || user.Followers != 10 || user.Tweets != 3 {
		t.Fatalf("user = %+v", user)
	}
}

func TestFetchUserPostsFallsBackToWebTimeline(t *testing.T) {
	var graphqlCalls int
	client := webFallbackClient(t, func(req *http.Request, body string) (*http.Response, error) {
		if !strings.Contains(req.URL.Path, "/i/api/graphql/") {
			return response(http.StatusOK, ssrFixtureHTML), nil
		}
		graphqlCalls++
		if !strings.HasPrefix(req.URL.Path, "/i/api/graphql/-TgDnk4KuUMkQhj6FHIA4A/UserOriginalsTimeline") {
			t.Fatalf("unexpected path %q", req.URL.Path)
		}
		vars := req.URL.Query().Get("variables")
		if !strings.Contains(vars, `"screenName":"alice"`) || !strings.Contains(vars, `"__relay_internal__pv__xclientsfeaturesappviewerisloggedinrelayprovider"`) {
			t.Fatalf("variables lost the SSR template or override: %s", vars)
		}
		return response(http.StatusOK, webTimelineFixture), nil
	})
	page, err := client.FetchUserPosts(context.Background(), &User{ID: "42", Handle: "alice"}, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if graphqlCalls != 1 || len(page.Posts) != 1 || page.Cursor != "CURSOR_NEXT" {
		t.Fatalf("calls=%d posts=%d cursor=%q", graphqlCalls, len(page.Posts), page.Cursor)
	}
	// A page fetch reuses the cached record instead of re-reading the profile.
	if _, err := client.FetchUserPosts(context.Background(), &User{ID: "42", Handle: "alice"}, "CURSOR_NEXT", 20); err != nil {
		t.Fatal(err)
	}
	if graphqlCalls != 2 {
		t.Fatalf("graphql calls = %d, want 2 (record cached)", graphqlCalls)
	}
}
