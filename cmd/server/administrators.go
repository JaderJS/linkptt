package main

import "strings"

func parseAdministratorUserIDs(raw string) []string {
	seen := make(map[string]struct{})
	ids := make([]string, 0)

	for _, value := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';'
	}) {
		userID := strings.TrimSpace(value)
		if userID == "" {
			continue
		}

		if _, exists := seen[userID]; exists {
			continue
		}
		seen[userID] = struct{}{}
		ids = append(ids, userID)
	}

	return ids
}
