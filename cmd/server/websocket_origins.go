package main

import (
	"fmt"
	"net/url"
	"strings"
)

func parseWebSocketOriginPatterns(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)

	if raw == "" {
		return nil, nil
	}

	values := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	})

	patterns := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))

	for _, value := range values {
		candidate := strings.TrimSpace(value)
		if candidate == "" {
			continue
		}

		parsed, err := url.Parse(candidate)
		if err != nil {
			return nil, fmt.Errorf("invalid WebSocket origin %q: %w", candidate, err)
		}

		scheme := strings.ToLower(parsed.Scheme)
		host := strings.ToLower(parsed.Host)

		if (scheme != "http" && scheme != "https") ||
			host == "" ||
			parsed.User != nil ||
			(parsed.Path != "" && parsed.Path != "/") ||
			parsed.RawQuery != "" ||
			parsed.Fragment != "" ||
			strings.ContainsAny(host, "*?[") {
			return nil, fmt.Errorf(
				"invalid WebSocket origin %q: expected an exact HTTP(S) origin without path",
				candidate,
			)
		}

		normalized := scheme + "://" + host

		if _, exists := seen[normalized]; exists {
			continue
		}

		seen[normalized] = struct{}{}
		patterns = append(patterns, normalized)
	}

	return patterns, nil
}
