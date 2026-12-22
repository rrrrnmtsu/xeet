package api

import (
	"encoding/json"
	"testing"
)

func TestParseQuotedPostClassicShape(t *testing.T) {
	payload := map[string]any{"data": map[string]any{"thread": map[string]any{"instructions": []any{
		map[string]any{"entries": []any{map[string]any{"content": map[string]any{"itemContent": map[string]any{
			"tweet_results": map[string]any{"result": map[string]any{
				"rest_id": "20",
				"legacy":  map[string]any{"full_text": "look at this"},
				"core": map[string]any{"user_results": map[string]any{"result": map[string]any{
					"legacy": map[string]any{"name": "Alice", "screen_name": "alice"},
				}}},
				"quoted_status_result": map[string]any{"result": map[string]any{
					"rest_id": "10",
					"legacy":  map[string]any{"full_text": "quoted &amp; text"},
					"core": map[string]any{"user_results": map[string]any{"result": map[string]any{
						"legacy": map[string]any{"name": "Bob", "screen_name": "bob"},
					}}},
				}},
			}},
		}}}}},
	}}}}
	var decoded any
	raw, _ := json.Marshal(payload)
	_ = json.Unmarshal(raw, &decoded)
	page := parseTimeline(decoded)
	if len(page.Posts) != 1 || page.Posts[0].Quoted == nil {
		t.Fatalf("quoted missing: %+v", page.Posts)
	}
	q := page.Posts[0].Quoted
	if q.ID != "10" || q.Handle != "bob" || q.AuthorName != "Bob" || q.Text != "quoted & text" {
		t.Fatalf("quoted = %+v", q)
	}
}

func TestParseQuotedPostWebShape(t *testing.T) {
	payload := map[string]any{"data": map[string]any{"user_result_by_screen_name": map[string]any{
		"result": map[string]any{"profile_user_originals_timeline": map[string]any{"timeline": map[string]any{
			"instructions": []any{map[string]any{"entries": []any{
				map[string]any{"content": map[string]any{"itemContent": map[string]any{
					"tweet_results": map[string]any{"result": map[string]any{
						"rest_id": "30",
						"details": map[string]any{"full_text": "outer text"},
						"core": map[string]any{"user_results": map[string]any{"result": map[string]any{
							"core": map[string]any{"name": "Carol", "screen_name": "carol"},
						}}},
						"quoted_tweet_results": map[string]any{"result": map[string]any{
							"rest_id": "29",
							"details": map[string]any{"full_text": "inner web text"},
							"core": map[string]any{"user_results": map[string]any{"result": map[string]any{
								"core": map[string]any{"name": "Dave", "screen_name": "dave"},
							}}},
						}},
					}},
				}}},
			}}},
		}}},
	}}}
	raw, _ := json.Marshal(payload)
	var decoded any
	_ = json.Unmarshal(raw, &decoded)
	page := parseTimeline(decoded)
	if len(page.Posts) != 1 || page.Posts[0].Quoted == nil {
		t.Fatalf("quoted missing: %+v", page.Posts)
	}
	q := page.Posts[0].Quoted
	if q.ID != "29" || q.Handle != "dave" || q.AuthorName != "Dave" || q.Text != "inner web text" {
		t.Fatalf("quoted = %+v", q)
	}
}
