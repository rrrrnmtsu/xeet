package api

import (
	"fmt"
	"net/url"
	"strings"
)

// ParseStatusTarget accepts a bare post id or a status URL in the shapes the
// web app and share sheets produce, and returns just the numeric id.
func ParseStatusTarget(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw != "" && isAllDigits(raw) {
		return raw, nil
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse %q: %w", raw, err)
	}
	host := strings.ToLower(parsed.Hostname())
	host = strings.TrimPrefix(host, "www.")
	if host != "x.com" && host != "twitter.com" && host != "mobile.x.com" && host != "mobile.twitter.com" {
		return "", fmt.Errorf("%q is not an x.com or twitter.com status URL", raw)
	}
	segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	for i, segment := range segments {
		if segment != "status" && segment != "statuses" {
			continue
		}
		if i+1 >= len(segments) {
			return "", fmt.Errorf("status URL %q has no post id after /status", raw)
		}
		id := segments[i+1]
		if !isAllDigits(id) {
			return "", fmt.Errorf("status URL %q has a non-numeric post id %q", raw, id)
		}
		return id, nil
	}
	return "", fmt.Errorf("status URL %q is missing a /status/<id> segment", raw)
}

func isAllDigits(value string) bool {
	if value == "" {
		return false
	}
	for i := range len(value) {
		if value[i] < '0' || value[i] > '9' {
			return false
		}
	}
	return true
}

// ParseHandleTarget accepts an @handle, a bare handle, or an x.com profile
// URL, and returns the screen name.
func ParseHandleTarget(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("handle is required")
	}
	if strings.Contains(raw, "://") || strings.Contains(raw, "x.com/") || strings.Contains(raw, "twitter.com/") {
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		parsed, err := url.Parse(raw)
		if err != nil {
			return "", fmt.Errorf("parse %q: %w", raw, err)
		}
		host := strings.TrimPrefix(strings.ToLower(parsed.Hostname()), "www.")
		if host != "x.com" && host != "twitter.com" && host != "mobile.x.com" && host != "mobile.twitter.com" {
			return "", fmt.Errorf("%q is not an x.com or twitter.com profile URL", raw)
		}
		segments := strings.FieldsFunc(parsed.Path, func(r rune) bool { return r == '/' })
		for _, segment := range segments {
			if segment == "i" || segment == "home" || segment == "search" || segment == "intent" {
				break
			}
			if segment != "" {
				return strings.TrimPrefix(segment, "@"), nil
			}
		}
		return "", fmt.Errorf("profile URL %q has no handle", raw)
	}
	handle := strings.TrimPrefix(raw, "@")
	if handle == "" {
		return "", fmt.Errorf("handle is required")
	}
	return handle, nil
}
