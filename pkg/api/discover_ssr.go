package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// X's x-web frontend (the Vite/TanStack SPA that replaced the webpack app for
// some accounts) embeds its relay operation records in the server-rendered
// document. Two shapes appear:
//
//	A: $R[n]={id:"<qid>",name:"<Operation>",variables:...}
//	B: {…,key:"<qid>{escaped json variables}",name:"<Operation>"}
//
// Shape A names the query id; shape B also carries the full variables JSON,
// which matters because x-web operations require the relay feature-flag
// variables (__relay_internal__pv__…). Bundles no longer carry this data, so
// discovery on x-web accounts has to read it from page HTML.
var (
	ssrFormatARe = regexp.MustCompile(`id:"([A-Za-z0-9_-]{8,})",name:"([A-Za-z0-9_]+)"`)
	ssrFormatBRe = regexp.MustCompile(`key:"([A-Za-z0-9_-]+)\{((?:[^"\\]|\\.)*)",name:"([A-Za-z0-9_]+)"`)
)

// ssrRecord is one relay operation record: its query id and, when shape B
// supplied one, the JSON variables template the operation demands.
type ssrRecord struct {
	QueryID   string
	Variables string
}

// parseSSRRecords extracts the operation records from an x-web HTML document.
func parseSSRRecords(page string) map[string]ssrRecord {
	records := map[string]ssrRecord{}
	for _, match := range ssrFormatBRe.FindAllStringSubmatch(page, -1) {
		unescaped := strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(match[2])
		records[match[3]] = ssrRecord{QueryID: match[1], Variables: "{" + unescaped}
	}
	for _, match := range ssrFormatARe.FindAllStringSubmatch(page, -1) {
		if _, exists := records[match[2]]; !exists {
			records[match[2]] = ssrRecord{QueryID: match[1]}
		}
	}
	return records
}

// fetchSSRPage loads an x-web page HTML with the session attached (the
// full, record-carrying variant of the page is only served authenticated).
func (c *WebClient) fetchSSRPage(ctx context.Context, pageURL string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Cookie", fmt.Sprintf("auth_token=%s; ct0=%s", c.authToken, c.ct0))
	req.Header.Set("User-Agent", c.browserUserAgent())
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// webOperation looks up an x-web operation's record, reading the profile page
// of handle (which carries the user and timeline operations) once and caching
// every record it finds for the client's lifetime.
func (c *WebClient) webOperation(ctx context.Context, handle, operation string) (ssrRecord, error) {
	handle = strings.TrimPrefix(strings.TrimSpace(handle), "@")
	if handle == "" {
		return ssrRecord{}, fmt.Errorf("%s needs a profile page, and no handle was available", operation)
	}
	c.ssrMu.Lock()
	if rec, ok := c.ssrRecords[operation]; ok {
		c.ssrMu.Unlock()
		return rec, nil
	}
	c.ssrMu.Unlock()
	page, err := c.fetchSSRPage(ctx, "https://x.com/"+url.PathEscape(handle))
	if err != nil {
		return ssrRecord{}, fmt.Errorf("load x-web profile page for %s: %w", operation, err)
	}
	records := parseSSRRecords(page)
	c.ssrMu.Lock()
	if c.ssrRecords == nil {
		c.ssrRecords = map[string]ssrRecord{}
	}
	for name, rec := range records {
		c.ssrRecords[name] = rec
	}
	c.ssrMu.Unlock()
	if rec, ok := records[operation]; ok {
		return rec, nil
	}
	return ssrRecord{}, fmt.Errorf("no %s record on x.com/%s (scanned %d records)", operation, handle, len(records))
}

// ssrVarsWith applies overrides to a record's variables template and returns
// the result as JSON. A nil override value removes the field.
func ssrVarsWith(rec ssrRecord, overrides map[string]any) (string, error) {
	if rec.Variables == "" {
		return "", fmt.Errorf("operation record carries no variables template")
	}
	decoded := map[string]any{}
	if err := json.Unmarshal([]byte(rec.Variables), &decoded); err != nil {
		return "", fmt.Errorf("decode x-web variables template: %w", err)
	}
	for key, value := range overrides {
		if value == nil {
			delete(decoded, key)
			continue
		}
		decoded[key] = value
	}
	encoded, err := json.Marshal(decoded)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}
