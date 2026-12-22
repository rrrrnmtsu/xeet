package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

const searchOperation = "SearchTimeline"

// FetchSearchTimeline returns a page of search results for query.
//
// The request is a POST. The GET form required the X-Client-Transaction-Id
// header, whose generator mines its signing state from the webpack chunk map
// on x.com/home; X's x-web rollout stopped serving that map on some accounts'
// pages, and the GET then answers 404. The POST form carries the same query
// and answers 200 without the header (verified December 2026), so search
// degrades to it instead of depending on the generator's fate.
func (c *WebClient) FetchSearchTimeline(ctx context.Context, query, cursor string, count int) (*TimelinePage, error) {
	return c.fetchSearchTimeline(ctx, query, cursor, count, "Top")
}

// FetchSearchLatest is FetchSearchTimeline with X's Latest (chronological)
// ranking instead of the default Top ranking.
func (c *WebClient) FetchSearchLatest(ctx context.Context, query, cursor string, count int) (*TimelinePage, error) {
	return c.fetchSearchTimeline(ctx, query, cursor, count, "Latest")
}

func (c *WebClient) fetchSearchTimeline(ctx context.Context, query, cursor string, count int, product string) (*TimelinePage, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("search query is empty")
	}
	if c.authToken == "" || c.ct0 == "" {
		return nil, fmt.Errorf("no session; run 'xeet auth' first")
	}
	if count <= 0 || count > 100 {
		count = 30
	}
	qid := c.operationQueryID(searchOperation, "", "XEET_SEARCHTIMELINE_QID")
	if qid == "" {
		fresh, discoverErr := c.discoverOperation(ctx, searchOperation)
		if discoverErr != nil {
			return nil, fmt.Errorf("%w: discover %s endpoint: %w", ErrUpstreamChanged, searchOperation, discoverErr)
		}
		qid = fresh
	}

	buildVars := func(count int) map[string]any {
		variables := map[string]any{
			"rawQuery":    query,
			"count":       count,
			"querySource": "typed_query",
			"product":     product,
		}
		if cursor != "" {
			variables["cursor"] = cursor
		}
		return variables
	}

	res, err := c.doSearchOp(ctx, qid, buildVars(count))
	if err != nil {
		return nil, err
	}
	if needsQueryIDRefresh(res) {
		fresh, discoverErr := c.discoverOperation(ctx, searchOperation)
		if discoverErr != nil {
			return nil, fmt.Errorf("%w: %s endpoint changed and discovery failed: %w", ErrUpstreamChanged, searchOperation, discoverErr)
		}
		res, err = c.doSearchOp(ctx, fresh, buildVars(count))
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
		return nil, fmt.Errorf("search API error %d: %s", res.status, truncate(res.body))
	}

	var payload any
	if err := json.Unmarshal(res.body, &payload); err != nil {
		return nil, fmt.Errorf("decode search: %w", err)
	}
	root, ok := payload.(map[string]any)
	if !ok || root["data"] == nil {
		return nil, fmt.Errorf("%w: x returned a malformed search response", ErrUpstreamChanged)
	}
	if err := graphQLError(payload); err != nil {
		return nil, err
	}
	page := parseTimeline(payload)
	return &page, nil
}

// doSearchOp POSTs the search query. Like the timeline reads it is idempotent,
// so transient failures are retried; and like the timeline reads it sends no
// transaction header, which the POST form does not require.
func (c *WebClient) doSearchOp(ctx context.Context, qid string, variables map[string]any) (*httpResult, error) {
	variablesJSON, _ := json.Marshal(variables)
	featuresJSON, _ := json.Marshal(timelineFeatures)
	fieldTogglesJSON, _ := json.Marshal(timelineFieldToggles)
	body := fmt.Sprintf(
		`{"variables":%s,"features":%s,"fieldToggles":%s}`,
		variablesJSON, featuresJSON, fieldTogglesJSON,
	)
	endpoint := fmt.Sprintf("https://x.com/i/api/graphql/%s/SearchTimeline", qid)
	return c.send(ctx, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		c.setHeaders(req)
		return req, nil
	}, true, 20<<20)
}
