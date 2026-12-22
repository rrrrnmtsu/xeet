package api

import "testing"

func TestParseUserFromPayloadReadsLegacyAndCoreShapes(t *testing.T) {
	payload := map[string]any{"data": map[string]any{"user": map[string]any{"result": map[string]any{
		"__typename": "User",
		"rest_id":    "42",
		"legacy": map[string]any{
			"screen_name":     "alice",
			"name":            "Alice",
			"description":     "hello",
			"location":        "Tokyo",
			"followers_count": float64(10),
			"friends_count":   float64(2),
			"statuses_count":  float64(3),
			"verified":        true,
		},
	}}}}
	user, ok := parseUserFromPayload(payload)
	if !ok || user.ID != "42" || user.Handle != "alice" || user.Name != "Alice" ||
		user.Bio != "hello" || user.Followers != 10 || user.Following != 2 || user.Tweets != 3 || !user.Verified {
		t.Fatalf("user = %+v", user)
	}

	// Newer responses carry name/screen_name/description under core.
	payload = map[string]any{"data": map[string]any{"user": map[string]any{"result": map[string]any{
		"__typename":       "User",
		"rest_id":          "43",
		"is_blue_verified": true,
		"core": map[string]any{
			"screen_name": "bob",
			"name":        "Bob",
			"description": "from core",
		},
		"legacy": map[string]any{"followers_count": float64(1)},
	}}}}
	user, ok = parseUserFromPayload(payload)
	if !ok || user.Handle != "bob" || user.Name != "Bob" || user.Bio != "from core" || !user.Verified {
		t.Fatalf("core-shaped user = %+v", user)
	}

	if _, ok := parseUserFromPayload(map[string]any{"data": map[string]any{"user": map[string]any{"result": map[string]any{"__typename": "UserUnavailable"}}}}); ok {
		t.Fatal("UserUnavailable should not parse")
	}
}
