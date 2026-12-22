package api

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultHomeTimelineQueryID = "lqfNCpeO0wydVAAXAbAU5w"
	// HomeLatestTimeline backs the website's Following tab. The default is a
	// best-effort snapshot; a stale id is rediscovered on first use.
	defaultHomeLatestTimelineQueryID = "U0cdisy7QFIoTfu3-Okw0A"
)

type TimelineMedia struct {
	URL     string `json:"url"`
	Type    string `json:"type,omitempty"`
	AltText string `json:"alt_text,omitempty"`
	Width   int    `json:"width,omitempty"`
	Height  int    `json:"height,omitempty"`
}

type TimelinePost struct {
	ID          string    `json:"id"`
	Text        string    `json:"text"`
	AuthorName  string    `json:"author_name"`
	Handle      string    `json:"handle"`
	CreatedAt   time.Time `json:"created_at"`
	ReplyCount  int       `json:"reply_count"`
	RepostCount int       `json:"repost_count"`
	LikeCount   int       `json:"like_count"`
	// EngagementKnown reports whether X included the reply/repost/like
	// counters for this post at all. A zero count with EngagementKnown false is
	// "not provided", not "nobody reacted"; callers that serialize counts
	// should emit null in that case rather than 0.
	EngagementKnown bool            `json:"engagement_known"`
	ViewCount       string          `json:"view_count,omitempty"`
	MediaCount      int             `json:"media_count"`
	Media           []TimelineMedia `json:"media,omitempty"`
	Liked           bool            `json:"liked"`
	InReplyToID     string          `json:"in_reply_to_id,omitempty"`
	ConversationID  string          `json:"conversation_id,omitempty"`
	// Links carries the t.co → real URL pairs from the post's entities, so
	// callers that reprint the text can hand out readable destinations.
	Links []TimelineLink `json:"links,omitempty"`
	// Quoted is the post this one quote-tweets, when present.
	Quoted *QuotedPost `json:"quoted,omitempty"`
}

type TimelinePage struct {
	Posts  []TimelinePost `json:"posts"`
	Cursor string         `json:"cursor,omitempty"`
}

// QuotedPost is the post a quote tweet embeds, flattened to the fields a
// reader needs to make sense of the quote.
type QuotedPost struct {
	ID         string `json:"id"`
	AuthorName string `json:"author_name"`
	Handle     string `json:"handle"`
	Text       string `json:"text"`
}

// TimelineLink is one URL X shortened to a t.co link inside the post text.
// Expanded is the author's original destination; Media marks the shortenings
// for attachments, which the caller prints separately and should drop from
// the text.
type TimelineLink struct {
	Short    string `json:"short"`
	Expanded string `json:"expanded,omitempty"`
	Display  string `json:"display,omitempty"`
	Media    bool   `json:"media,omitempty"`
}

var timelineFeatures = map[string]bool{
	"rweb_video_screen_enabled":                                               true,
	"rweb_cashtags_enabled":                                                   true,
	"profile_label_improvements_pcf_label_in_post_enabled":                    true,
	"responsive_web_profile_redirect_enabled":                                 false,
	"rweb_tipjar_consumption_enabled":                                         true,
	"verified_phone_label_enabled":                                            false,
	"creator_subscriptions_tweet_preview_api_enabled":                         true,
	"responsive_web_graphql_timeline_navigation_enabled":                      true,
	"responsive_web_graphql_skip_user_profile_image_extensions_enabled":       false,
	"premium_content_api_read_enabled":                                        false,
	"communities_web_enable_tweet_community_results_fetch":                    true,
	"c9s_tweet_anatomy_moderator_badge_enabled":                               true,
	"responsive_web_grok_analyze_button_fetch_trends_enabled":                 false,
	"responsive_web_grok_analyze_post_followups_enabled":                      true,
	"rweb_cashtags_composer_attachment_enabled":                               false,
	"responsive_web_jetfuel_frame":                                            false,
	"responsive_web_grok_share_attachment_enabled":                            true,
	"responsive_web_grok_annotations_enabled":                                 false,
	"articles_preview_enabled":                                                true,
	"responsive_web_edit_tweet_api_enabled":                                   true,
	"rweb_conversational_replies_downvote_enabled":                            false,
	"graphql_is_translatable_rweb_tweet_is_translatable_enabled":              true,
	"view_counts_everywhere_api_enabled":                                      true,
	"longform_notetweets_consumption_enabled":                                 true,
	"responsive_web_twitter_article_tweet_consumption_enabled":                true,
	"content_disclosure_indicator_enabled":                                    true,
	"content_disclosure_ai_generated_indicator_enabled":                       true,
	"responsive_web_grok_show_grok_translated_post":                           false,
	"responsive_web_grok_analysis_button_from_backend":                        true,
	"post_ctas_fetch_enabled":                                                 false,
	"freedom_of_speech_not_reach_fetch_enabled":                               true,
	"standardized_nudges_misinfo":                                             true,
	"tweet_with_visibility_results_prefer_gql_limited_actions_policy_enabled": true,
	"longform_notetweets_rich_text_read_enabled":                              true,
	"longform_notetweets_inline_media_enabled":                                true,
	"responsive_web_grok_image_annotation_enabled":                            true,
	"responsive_web_grok_imagine_annotation_enabled":                          true,
	"responsive_web_grok_community_note_auto_translation_is_enabled":          false,
	"responsive_web_enhance_cards_enabled":                                    false,
}

var timelineFieldToggles = map[string]bool{
	"withPayments":                false,
	"withAuxiliaryUserLabels":     false,
	"withArticleRichContentState": false,
	"withArticlePlainText":        false,
	"withArticleSummaryText":      false,
	"withArticleVoiceOver":        false,
	"withGrokAnalyze":             false,
	"withDisallowedReplyControls": false,
}

// FetchHomeTimeline retrieves one page of the authenticated For You feed.
func (c *WebClient) FetchHomeTimeline(ctx context.Context, cursor string, count int) (*TimelinePage, error) {
	return c.fetchTimeline(ctx, "HomeTimeline", defaultHomeTimelineQueryID, "XEET_HOMETIMELINE_QID", cursor, count)
}

// FetchFollowingTimeline retrieves one page of the authenticated Following feed.
func (c *WebClient) FetchFollowingTimeline(ctx context.Context, cursor string, count int) (*TimelinePage, error) {
	return c.fetchTimeline(ctx, "HomeLatestTimeline", defaultHomeLatestTimelineQueryID, "XEET_HOMELATESTTIMELINE_QID", cursor, count)
}

func (c *WebClient) fetchTimeline(ctx context.Context, operation, fallback, environment, cursor string, count int) (*TimelinePage, error) {
	return c.fetchTimelineOp(ctx, operation, fallback, environment, count, false, func(count int) map[string]any {
		return timelineVariables(cursor, count)
	})
}

func (c *WebClient) fetchTimelineOp(
	ctx context.Context,
	operation, fallback, environment string,
	count int,
	withTransactionID bool,
	buildVars func(count int) map[string]any,
) (*TimelinePage, error) {
	if c.authToken == "" || c.ct0 == "" {
		return nil, fmt.Errorf("no session; run 'xeet auth' first")
	}
	if count <= 0 || count > 100 {
		count = 30
	}
	qid := c.operationQueryID(operation, fallback, environment)
	if qid == "" {
		fresh, discoverErr := c.discoverOperation(ctx, operation)
		if discoverErr != nil {
			return nil, fmt.Errorf("%w: discover %s endpoint: %w", ErrUpstreamChanged, operation, discoverErr)
		}
		qid = fresh
	}

	res, err := c.doTimelineOp(ctx, operation, qid, buildVars(count), withTransactionID)
	if err != nil {
		return nil, err
	}
	if needsQueryIDRefresh(res) {
		fresh, discoverErr := c.discoverOperation(ctx, operation)
		if discoverErr != nil {
			return nil, fmt.Errorf("%w: %s endpoint changed and discovery failed: %w", ErrUpstreamChanged, operation, discoverErr)
		}
		res, err = c.doTimelineOp(ctx, operation, fresh, buildVars(count), withTransactionID)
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
		return nil, fmt.Errorf("timeline API error %d: %s", res.status, truncate(res.body))
	}

	var payload any
	if err := json.Unmarshal(res.body, &payload); err != nil {
		return nil, fmt.Errorf("decode timeline: %w", err)
	}
	root, ok := payload.(map[string]any)
	if !ok || root["data"] == nil {
		return nil, fmt.Errorf("%w: x returned a malformed timeline response", ErrUpstreamChanged)
	}
	if err := graphQLError(payload); err != nil {
		return nil, err
	}
	page := parseTimeline(payload)
	return &page, nil
}

func timelineVariables(cursor string, count int) map[string]any {
	variables := map[string]any{
		"count":                  count,
		"includePromotedContent": true,
		"latestControlAvailable": true,
		"requestContext":         "launch",
		"seenTweetIds":           []string{},
		"withCommunity":          true,
	}
	if cursor != "" {
		variables["cursor"] = cursor
		variables["requestContext"] = "scroll"
	}
	return variables
}

// Timeline reads are idempotent, so transient failures are retried here; the
// mutation paths deliberately are not.
func (c *WebClient) doTimelineOp(ctx context.Context, operation, qid string, variables map[string]any, withTransactionID bool) (*httpResult, error) {
	variablesJSON, _ := json.Marshal(variables)
	featuresJSON, _ := json.Marshal(timelineFeatures)
	fieldTogglesJSON, _ := json.Marshal(timelineFieldToggles)

	params := url.Values{}
	params.Set("variables", string(variablesJSON))
	params.Set("features", string(featuresJSON))
	params.Set("fieldToggles", string(fieldTogglesJSON))
	endpoint := fmt.Sprintf("https://x.com/i/api/graphql/%s/%s?%s", qid, operation, params.Encode())
	return c.send(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, err
		}
		c.setHeaders(req)
		// The id is derived from the method, path, and current time, so it is
		// minted per attempt rather than once per call: a retry that replays an
		// earlier id is rejected exactly like a request that omits it.
		if withTransactionID && c.transactionID != nil {
			transactionID, err := c.transactionID(ctx, req.Method, req.URL.Path)
			if err != nil {
				// The generator mines its signing state from the webpack chunk
				// map on x.com/home, and X's x-web rollout stopped serving one
				// on some accounts' pages. Reads without the header have been
				// accepted throughout that rollout (verified against search in
				// December 2026), so degrading to headerless beats failing the
				// whole call: if X starts rejecting headerless reads, the
				// response itself will say so as a 404.
				req.Header.Del("X-Client-Transaction-Id")
			} else {
				req.Header.Set("X-Client-Transaction-Id", transactionID)
			}
		}
		return req, nil
	}, true, 20<<20)
}

func parseTimeline(payload any) TimelinePage {
	posts, bottomCursor := parseEntries(payload)
	return TimelinePage{Posts: posts, Cursor: bottomCursor}
}

// This deliberately duplicates parseConversation's walker instead of sharing
// it: conversation.go changes frequently upstream, and coupling the two would
// make rebases costlier without changing conversation behavior.
func parseEntries(payload any) (posts []TimelinePost, bottomCursor string) {
	seen := map[string]bool{}

	parseItemContent := func(raw any) {
		item, ok := raw.(map[string]any)
		if !ok {
			return
		}
		if post, ok := parseTimelineItem(item); ok && !seen[post.ID] {
			seen[post.ID] = true
			posts = append(posts, post)
		}
	}

	parseCursor := func(item map[string]any) {
		cursorType, _ := item["cursorType"].(string)
		if cursorType == "" {
			cursorType, _ = item["cursor_type"].(string) // x-web SSE shape
		}
		kind := strings.ToLower(cursorType)
		if kind == "bottom" || strings.Contains(kind, "showmore") {
			if value, _ := item["value"].(string); value != "" {
				bottomCursor = value
			}
		}
	}

	parseEntry := func(raw any) {
		entry, ok := raw.(map[string]any)
		if !ok {
			return
		}
		content, _ := entry["content"].(map[string]any)
		if content == nil {
			content = entry
		}
		parseCursor(content)
		if item, ok := content["itemContent"].(map[string]any); ok {
			parseCursor(item)
			parseItemContent(item)
		}
		if items, ok := content["items"].([]any); ok {
			for _, rawItem := range items {
				moduleItem, _ := rawItem.(map[string]any)
				item, _ := moduleItem["item"].(map[string]any)
				if item == nil {
					item = moduleItem
				}
				if itemContent, ok := item["itemContent"].(map[string]any); ok {
					parseCursor(itemContent)
					parseItemContent(itemContent)
				}
			}
		}
	}

	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if entries, ok := value["entries"].([]any); ok {
				for _, entry := range entries {
					parseEntry(entry)
				}
				return
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(payload)
	return posts, bottomCursor
}

func parseTimelineItem(item map[string]any) (TimelinePost, bool) {
	if _, promoted := item["promoted_metadata"]; promoted {
		return TimelinePost{}, false
	}
	tweetResults, _ := item["tweet_results"].(map[string]any)
	result, _ := tweetResults["result"].(map[string]any)
	if nested, ok := result["tweet"].(map[string]any); ok {
		result = nested
	}
	id, _ := result["rest_id"].(string)
	legacy, _ := result["legacy"].(map[string]any)
	// x-web tweet results moved the text into details.full_text and the
	// counters into counts; older responses still carry legacy.
	details, _ := result["details"].(map[string]any)
	counts, _ := result["counts"].(map[string]any)
	text, _ := legacy["full_text"].(string)
	if text == "" {
		text, _ = details["full_text"].(string)
	}
	if note, ok := result["note_tweet"].(map[string]any); ok {
		if noteResults, ok := note["note_tweet_results"].(map[string]any); ok {
			if noteResult, ok := noteResults["result"].(map[string]any); ok {
				if longText, ok := noteResult["text"].(string); ok && longText != "" {
					text = longText
				}
			}
		}
	}
	if id == "" || text == "" {
		return TimelinePost{}, false
	}
	text = html.UnescapeString(text)

	post := TimelinePost{ID: id, Text: text}
	post.ReplyCount = intValue(legacy["reply_count"])
	post.RepostCount = intValue(legacy["retweet_count"])
	post.LikeCount = intValue(legacy["favorite_count"])
	if _, ok := legacy["reply_count"]; !ok {
		post.ReplyCount = intValue(counts["reply_count"])
		post.RepostCount = intValue(counts["retweet_count"])
		post.LikeCount = intValue(counts["favorite_count"])
	}
	_, hasReplies := legacy["reply_count"]
	_, hasReposts := legacy["retweet_count"]
	_, hasLikes := legacy["favorite_count"]
	if len(counts) > 0 {
		hasReplies = hasReplies || counts["reply_count"] != nil
		hasReposts = hasReposts || counts["retweet_count"] != nil
		hasLikes = hasLikes || counts["favorite_count"] != nil
	}
	post.EngagementKnown = hasReplies || hasReposts || hasLikes
	post.Liked, _ = legacy["favorited"].(bool)
	post.InReplyToID, _ = legacy["in_reply_to_status_id_str"].(string)
	post.ConversationID, _ = legacy["conversation_id_str"].(string)
	if created, _ := legacy["created_at"].(string); created != "" {
		post.CreatedAt, _ = time.Parse("Mon Jan 02 15:04:05 -0700 2006", created)
	}
	if post.CreatedAt.IsZero() {
		if createdMs := intValue(details["created_at_ms"]); createdMs > 0 {
			post.CreatedAt = time.UnixMilli(int64(createdMs)).UTC()
		}
	}
	if entities, ok := legacy["extended_entities"].(map[string]any); ok {
		if media, ok := entities["media"].([]any); ok {
			for _, raw := range media {
				item, _ := raw.(map[string]any)
				url, _ := item["media_url_https"].(string)
				if url == "" {
					url, _ = item["media_url"].(string)
				}
				if url == "" {
					continue
				}
				entry := TimelineMedia{URL: url}
				entry.Type, _ = item["type"].(string)
				entry.AltText, _ = item["ext_alt_text"].(string)
				if original, ok := item["original_info"].(map[string]any); ok {
					entry.Width = intValue(original["width"])
					entry.Height = intValue(original["height"])
				}
				post.Media = append(post.Media, entry)
			}
			post.MediaCount = len(post.Media)
		}
	}
	if len(post.Media) == 0 {
		if mediaList, ok := result["media_entities2"].([]any); ok {
			for _, raw := range mediaList {
				item, _ := raw.(map[string]any)
				url, _ := item["media_url_https"].(string)
				if url == "" {
					continue
				}
				entry := TimelineMedia{URL: url}
				entry.Type, _ = item["type"].(string)
				entry.AltText, _ = item["ext_alt_text"].(string)
				if original, ok := item["original_info"].(map[string]any); ok {
					entry.Width = intValue(original["width"])
					entry.Height = intValue(original["height"])
				}
				post.Media = append(post.Media, entry)
			}
			post.MediaCount = len(post.Media)
		}
	}
	if views, ok := result["views"].(map[string]any); ok {
		post.ViewCount, _ = views["count"].(string)
	}
	// x-web carries link entities at the tweet root instead of legacy.entities.
	if len(post.Links) == 0 {
		if urlEntities, ok := result["url_entities"].([]any); ok {
			for _, raw := range urlEntities {
				item, _ := raw.(map[string]any)
				short, _ := item["url"].(string)
				expanded, _ := item["expanded_url"].(string)
				if short == "" || expanded == "" {
					continue
				}
				display, _ := item["display_url"].(string)
				post.Links = append(post.Links, TimelineLink{Short: short, Expanded: expanded, Display: display})
			}
		}
	}
	if entities, ok := legacy["entities"].(map[string]any); ok {
		if urls, ok := entities["urls"].([]any); ok {
			for _, raw := range urls {
				item, _ := raw.(map[string]any)
				short, _ := item["url"].(string)
				expanded, _ := item["expanded_url"].(string)
				if short == "" || expanded == "" {
					continue
				}
				display, _ := item["display_url"].(string)
				post.Links = append(post.Links, TimelineLink{Short: short, Expanded: expanded, Display: display})
			}
		}
	}
	if extendedEntities, ok := legacy["extended_entities"].(map[string]any); ok {
		if media, ok := extendedEntities["media"].([]any); ok {
			for _, raw := range media {
				item, _ := raw.(map[string]any)
				// X embeds one t.co link per attachment in the text and lists
				// the attachment itself separately. Record the pair so callers
				// can drop the redundant shortening instead of printing it.
				short, _ := item["url"].(string)
				mediaURL, _ := item["media_url_https"].(string)
				if short == "" || mediaURL == "" {
					continue
				}
				post.Links = append(post.Links, TimelineLink{Short: short, Expanded: mediaURL, Display: "media", Media: true})
			}
		}
	}

	core, _ := result["core"].(map[string]any)
	userResults, _ := core["user_results"].(map[string]any)
	user, _ := userResults["result"].(map[string]any)
	userCore, _ := user["core"].(map[string]any)
	userLegacy, _ := user["legacy"].(map[string]any)
	post.AuthorName, _ = userCore["name"].(string)
	post.Handle, _ = userCore["screen_name"].(string)
	if post.AuthorName == "" {
		post.AuthorName, _ = userLegacy["name"].(string)
	}
	if post.Handle == "" {
		post.Handle, _ = userLegacy["screen_name"].(string)
	}
	post.Quoted = parseQuotedPost(result)
	return post, true
}

// parseQuotedPost reads the embedded quoted tweet from either response shape:
// classic nests it under quoted_status_result, x-web under
// quoted_tweet_results; the inner tweet uses the same classic/x-web split
// the outer parser handles.
func parseQuotedPost(result map[string]any) *QuotedPost {
	var quoted map[string]any
	for _, key := range []string{"quoted_status_result", "quoted_tweet_results"} {
		if node, ok := result[key].(map[string]any); ok {
			quoted = node
			break
		}
	}
	if quoted == nil {
		return nil
	}
	inner, _ := quoted["result"].(map[string]any)
	if inner == nil {
		return nil
	}
	if nested, ok := inner["tweet"].(map[string]any); ok {
		inner = nested
	}
	id, _ := inner["rest_id"].(string)
	legacy, _ := inner["legacy"].(map[string]any)
	details, _ := inner["details"].(map[string]any)
	text, _ := legacy["full_text"].(string)
	if text == "" {
		text, _ = details["full_text"].(string)
	}
	if note, ok := inner["note_tweet"].(map[string]any); ok {
		if noteResults, ok := note["note_tweet_results"].(map[string]any); ok {
			if noteResult, ok := noteResults["result"].(map[string]any); ok {
				if longText, ok := noteResult["text"].(string); ok && longText != "" {
					text = longText
				}
			}
		}
	}
	if id == "" && text == "" {
		return nil
	}
	quotedPost := &QuotedPost{ID: id, Text: html.UnescapeString(text)}
	innerCore, _ := inner["core"].(map[string]any)
	innerUsers, _ := innerCore["user_results"].(map[string]any)
	innerUser, _ := innerUsers["result"].(map[string]any)
	innerUserCore, _ := innerUser["core"].(map[string]any)
	innerUserLegacy, _ := innerUser["legacy"].(map[string]any)
	quotedPost.AuthorName, _ = innerUserCore["name"].(string)
	quotedPost.Handle, _ = innerUserCore["screen_name"].(string)
	if quotedPost.AuthorName == "" {
		quotedPost.AuthorName, _ = innerUserLegacy["name"].(string)
	}
	if quotedPost.Handle == "" {
		quotedPost.Handle, _ = innerUserLegacy["screen_name"].(string)
	}
	return quotedPost
}

func intValue(value any) int {
	switch number := value.(type) {
	case float64:
		return int(number)
	case json.Number:
		result, _ := number.Int64()
		return int(result)
	}
	return 0
}
