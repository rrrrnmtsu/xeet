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
	qid := c.operationQueryID("UserByScreenName", "", "XEET_USERBYSCREENNAME_QID")
	if qid == "" {
		fresh, err := c.discoverOperation(ctx, "UserByScreenName")
		if err != nil {
			return nil, fmt.Errorf("discover user endpoint: %w (set XEET_USERBYSCREENNAME_QID to skip discovery)", err)
		}
		qid = fresh
	}
	res, err := c.doUserByScreenName(ctx, qid, handle)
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

func (c *WebClient) doUserByScreenName(ctx context.Context, qid, handle string) (*httpResult, error) {
	variables := map[string]any{"screen_name": handle, "withSafetyModeUserFields": true}
	variablesJSON, _ := json.Marshal(variables)
	featuresJSON, _ := json.Marshal(timelineFeatures)
	fieldTogglesJSON, _ := json.Marshal(timelineFieldToggles)
	params := url.Values{}
	params.Set("variables", string(variablesJSON))
	params.Set("features", string(featuresJSON))
	params.Set("fieldToggles", string(fieldTogglesJSON))
	endpoint := fmt.Sprintf("https://x.com/i/api/graphql/%s/UserByScreenName?%s", qid, params.Encode())
	return c.send(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		c.setHeaders(req)
		return req, nil
	}, true, 20<<20)
}

func parseUserFromPayload(payload any) (User, bool) {
	root, _ := payload.(map[string]any)
	data, _ := root["data"].(map[string]any)
	userNode, _ := data["user"].(map[string]any)
	result, _ := userNode["result"].(map[string]any)
	if result == nil {
		return User{}, false
	}
	if typename, _ := result["__typename"].(string); typename == "UserUnavailable" {
		return User{}, false
	}
	user := User{}
	user.ID, _ = result["rest_id"].(string)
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
	user.Location, _ = legacy["location"].(string)
	if user.Location == "" {
		user.Location, _ = core["location"].(string)
	}
	user.Followers = intValue(legacy["followers_count"])
	user.Following = intValue(legacy["friends_count"])
	user.Tweets = intValue(legacy["statuses_count"])
	user.Verified, _ = legacy["verified"].(bool)
	if !user.Verified {
		if verified, ok := result["is_blue_verified"].(bool); ok {
			user.Verified = verified
		}
	}
	user.Protected, _ = legacy["protected"].(bool)
	if website, ok := legacy["entities"].(map[string]any); ok {
		if urls, ok := website["url"].(map[string]any); ok {
			if links, ok := urls["urls"].([]any); ok && len(links) > 0 {
				if first, ok := links[0].(map[string]any); ok {
					user.Website, _ = first["expanded_url"].(string)
				}
			}
		}
	}
	return user, user.ID != "" || user.Handle != ""
}

// FetchUserTweets returns the recent original posts of userID.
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
