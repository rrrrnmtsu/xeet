package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// User is the public profile of an X account as UserByScreenName returns it.
type User struct {
	ID        string `json:"id"`
	Handle    string `json:"handle"`
	Name      string `json:"name"`
	Bio       string `json:"bio,omitempty"`
	Location  string `json:"location,omitempty"`
	Website   string `json:"website,omitempty"`
	Followers int    `json:"followers"`
	Following int    `json:"following"`
	Tweets    int    `json:"tweets"`
	Verified  bool   `json:"verified,omitempty"`
	Protected bool   `json:"protected,omitempty"`
}

// FetchUserByScreenName resolves an @handle to its profile via the
// UserByScreenName GraphQL operation.
func (c *WebClient) FetchUserByScreenName(ctx context.Context, handle string) (*User, error) {
	if c.authToken == "" || c.ct0 == "" {
		return nil, fmt.Errorf("no session; run 'xeet auth' first")
	}
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if handle == "" {
		return nil, fmt.Errorf("handle is required")
	}
	var (
		res *httpResult
		err error
	)
	qid := c.operationQueryID("UserByScreenName", "", "XEET_USERBYSCREENNAME_QID")
	if qid == "" {
		fresh, discoverErr := c.discoverOperation(ctx, "UserByScreenName")
		if discoverErr == nil {
			qid = fresh
		} else {
			// x-web accounts no longer ship the webpack bundles classic
			// discovery scans; the operation record lives in the SSR page of
			// any profile instead, together with the variables it demands.
			res, _, err = c.requestWebOperation(ctx, handle, "UserByScreenName", map[string]any{"screenName": handle})
			if err != nil {
				return nil, fmt.Errorf("discover user endpoint: %w (x-web fallback also failed: %v; set XEET_USERBYSCREENNAME_QID to skip discovery)", discoverErr, err)
			}
		}
	}
	if res == nil {
		res, err = c.doUserByScreenName(ctx, qid, handle)
		if err != nil {
			return nil, err
		}
		if needsQueryIDRefresh(res) {
			fresh, discoverErr := c.discoverOperation(ctx, "UserByScreenName")
			if discoverErr != nil {
				return nil, fmt.Errorf("user endpoint changed and discovery failed: %w", discoverErr)
			}
			res, err = c.doUserByScreenName(ctx, fresh, handle)
			if err != nil {
				return nil, err
			}
		}
	}
	if err := statusToError(res.status, res.header); err != nil {
		return nil, err
	}
	if isTransientStatus(res.status) {
		return nil, &ServiceUnavailableError{Status: res.status}
	}
	if res.status != http.StatusOK {
		return nil, fmt.Errorf("user API error %d: %s", res.status, truncate(res.body))
	}
	var payload any
	if err := json.Unmarshal(res.body, &payload); err != nil {
		return nil, fmt.Errorf("decode user: %w", err)
	}
	root, ok := payload.(map[string]any)
	if !ok || root["data"] == nil {
		return nil, fmt.Errorf("%w: x returned a malformed user response", ErrUpstreamChanged)
	}
	if err := graphQLError(payload); err != nil {
		return nil, err
	}
	user, ok := parseUserFromPayload(payload)
	if !ok {
		return nil, fmt.Errorf("user @%s not found", handle)
	}
	return &user, nil
}

// requestWebOperation calls an x-web operation using the query id and
// variables template embedded in handle's profile page. Refreshes the cached
// record once when X rotates the query id.
func (c *WebClient) requestWebOperation(ctx context.Context, handle, operation string, overrides map[string]any) (*httpResult, bool, error) {
	for attempt := 0; attempt < 2; attempt++ {
		rec, err := c.webOperation(ctx, handle, operation)
		if err != nil {
			return nil, false, err
		}
		vars, err := ssrVarsWith(rec, overrides)
		if err != nil {
			return nil, false, err
		}
		res, err := c.doGraphQLVariablesGet(ctx, operation, rec.QueryID, vars)
		if err != nil {
			return nil, false, err
		}
		if attempt == 0 && needsQueryIDRefresh(res) {
			c.ssrMu.Lock()
			delete(c.ssrRecords, operation)
			c.ssrMu.Unlock()
			continue
		}
		return res, attempt > 0, nil
	}
	return nil, false, fmt.Errorf("%s: x-web operation record rejected twice", operation)
}

// doGraphQLVariablesGet issues a classic variables-in-query GraphQL GET with
// a caller-supplied variables JSON string.
func (c *WebClient) doGraphQLVariablesGet(ctx context.Context, operation, qid, variablesJSON string) (*httpResult, error) {
	featuresJSON, _ := json.Marshal(timelineFeatures)
	fieldTogglesJSON, _ := json.Marshal(timelineFieldToggles)
	params := url.Values{}
	params.Set("variables", variablesJSON)
	params.Set("features", string(featuresJSON))
	params.Set("fieldToggles", string(fieldTogglesJSON))
	endpoint := fmt.Sprintf("https://x.com/i/api/graphql/%s/%s?%s", qid, operation, params.Encode())
	return c.send(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		c.setHeaders(req)
		return req, nil
	}, true, 20<<20)
}

func (c *WebClient) doUserByScreenName(ctx context.Context, qid, handle string) (*httpResult, error) {
	variablesJSON, _ := json.Marshal(map[string]any{"screen_name": handle, "withSafetyModeUserFields": true})
	return c.doGraphQLVariablesGet(ctx, "UserByScreenName", qid, string(variablesJSON))
}

// parseUserFromPayload reads a user from both response shapes: classic
// (data.user.result with legacy counts) and x-web
// (data.user_result_by_screen_name.result with core/profile_bio and nested
// relationship_counts/tweet_counts/verification objects).
func parseUserFromPayload(payload any) (User, bool) {
	root, _ := payload.(map[string]any)
	data, _ := root["data"].(map[string]any)
	userNode, _ := data["user"].(map[string]any)
	result, _ := userNode["result"].(map[string]any)
	if result == nil {
		if node, _ := data["user_result_by_screen_name"].(map[string]any); node != nil {
			result, _ = node["result"].(map[string]any)
		}
	}
	if result == nil {
		return User{}, false
	}
	if typename, _ := result["__typename"].(string); typename == "UserUnavailable" {
		return User{}, false
	}
	user := User{}
	user.ID, _ = result["rest_id"].(string)
	if user.ID == "" {
		user.ID, _ = result["rest_id"].(string)
	}
	legacy, _ := result["legacy"].(map[string]any)
	core, _ := result["core"].(map[string]any)
	user.Handle, _ = legacy["screen_name"].(string)
	if user.Handle == "" {
		user.Handle, _ = core["screen_name"].(string)
	}
	user.Name, _ = legacy["name"].(string)
	if user.Name == "" {
		user.Name, _ = core["name"].(string)
	}
	user.Bio, _ = legacy["description"].(string)
	if user.Bio == "" {
		user.Bio, _ = core["description"].(string)
	}
	if bio, ok := result["profile_bio"].(map[string]any); ok && user.Bio == "" {
		user.Bio, _ = bio["description"].(string)
	}
	// Classic shape carries location as a string; x-web wraps it in an object.
	user.Location, _ = legacy["location"].(string)
	if user.Location == "" {
		user.Location, _ = core["location"].(string)
	}
	if loc, ok := result["location"].(map[string]any); ok && user.Location == "" {
		user.Location, _ = loc["location"].(string)
	}
	user.Followers = intValue(legacy["followers_count"])
	user.Following = intValue(legacy["friends_count"])
	user.Tweets = intValue(legacy["statuses_count"])
	if counts, ok := result["relationship_counts"].(map[string]any); ok {
		if user.Followers == 0 {
			user.Followers = intValue(counts["followers"])
		}
		if user.Following == 0 {
			user.Following = intValue(counts["following"])
		}
	}
	if counts, ok := result["tweet_counts"].(map[string]any); ok && user.Tweets == 0 {
		user.Tweets = intValue(counts["tweets"])
	}
	user.Verified, _ = legacy["verified"].(bool)
	if !user.Verified {
		if verified, ok := result["is_blue_verified"].(bool); ok {
			user.Verified = verified
		}
	}
	if verification, ok := result["verification"].(map[string]any); ok && !user.Verified {
		user.Verified, _ = verification["is_blue_verified"].(bool)
	}
	user.Protected, _ = legacy["protected"].(bool)
	if privacy, ok := result["privacy"].(map[string]any); ok && !user.Protected {
		user.Protected, _ = privacy["protected"].(bool)
	}
	user.Website = websiteFromEntities(legacy["entities"])
	if user.Website == "" {
		if bio, ok := result["profile_bio"].(map[string]any); ok {
			user.Website = websiteFromEntities(bio["entities"])
		}
	}
	return user, user.ID != "" || user.Handle != ""
}

func websiteFromEntities(raw any) string {
	entities, _ := raw.(map[string]any)
	urlNode, _ := entities["url"].(map[string]any)
	links, _ := urlNode["urls"].([]any)
	if len(links) == 0 {
		return ""
	}
	first, _ := links[0].(map[string]any)
	website, _ := first["expanded_url"].(string)
	return website
}

// FetchUserTweets returns the recent original posts of userID via the classic
// UserTweets operation.
func (c *WebClient) FetchUserTweets(ctx context.Context, userID, cursor string, count int) (*TimelinePage, error) {
	if strings.TrimSpace(userID) == "" {
		return nil, fmt.Errorf("user id is required")
	}
	return c.fetchTimelineOp(ctx, "UserTweets", "", "XEET_USERTWEETS_QID", count, false,
		func(count int) map[string]any {
			variables := map[string]any{
				"userId":                                 userID,
				"count":                                  count,
				"includePromotedContent":                 false,
				"withQuickPromoteEligibilityTweetFields": true,
				"withVoice":                              true,
			}
			if cursor != "" {
				variables["cursor"] = cursor
			}
			return variables
		})
}

// FetchUserPosts returns a user's recent posts, picking the operation the
// session can actually use: classic UserTweets when its qid is known or
// discoverable, otherwise the x-web UserOriginalsTimeline record carried by
// the user's profile page.
func (c *WebClient) FetchUserPosts(ctx context.Context, user *User, cursor string, count int) (*TimelinePage, error) {
	if user == nil {
		return nil, fmt.Errorf("user is required")
	}
	classicQID := c.operationQueryID("UserTweets", "", "XEET_USERTWEETS_QID")
	if classicQID == "" && !c.classicUserTweetsUnavailable {
		if fresh, err := c.discoverOperation(ctx, "UserTweets"); err == nil {
			classicQID = fresh
		} else {
			c.classicUserTweetsUnavailable = true
		}
	}
	if classicQID != "" {
		page, err := c.FetchUserTweets(ctx, user.ID, cursor, count)
		if err == nil {
			return page, nil
		}
		if user.Handle == "" {
			return nil, err
		}
	}
	if user.Handle == "" {
		return nil, fmt.Errorf("x-web user timeline needs the profile handle; the classic UserTweets operation was not available")
	}
	overrides := map[string]any{"screenName": user.Handle}
	if cursor != "" {
		overrides["cursor"] = cursor
	} else {
		overrides["cursor"] = nil
	}
	res, _, err := c.requestWebOperation(ctx, user.Handle, "UserOriginalsTimeline", overrides)
	if err != nil {
		return nil, err
	}
	if err := statusToError(res.status, res.header); err != nil {
		return nil, err
	}
	if isTransientStatus(res.status) {
		return nil, &ServiceUnavailableError{Status: res.status}
	}
	if res.status != http.StatusOK {
		return nil, fmt.Errorf("user timeline API error %d: %s", res.status, truncate(res.body))
	}
	var payload any
	if err := json.Unmarshal(res.body, &payload); err != nil {
		return nil, fmt.Errorf("decode user timeline: %w", err)
	}
	root, ok := payload.(map[string]any)
	if !ok || root["data"] == nil {
		return nil, fmt.Errorf("%w: x returned a malformed user timeline response", ErrUpstreamChanged)
	}
	if err := graphQLError(payload); err != nil {
		return nil, err
	}
	page := parseTimeline(payload)
	return &page, nil
}
