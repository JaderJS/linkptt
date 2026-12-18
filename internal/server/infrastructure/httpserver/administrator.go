package httpserver

import (
	"net/http"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/application"
)

// RequireAdministrator permits only authenticated subjects
// included in the global administrator allowlist.
//
// Authentication must run before this middleware.
func RequireAdministrator(
	userIDs []string,
) func(http.Handler) http.Handler {
	administrators := make(map[string]struct{}, len(userIDs))

	for _, userID := range userIDs {
		userID = strings.TrimSpace(userID)

		if userID == "" {
			continue
		}

		administrators[userID] = struct{}{}
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			identity, ok := application.IdentityFromContext(
				r.Context(),
			)

			if !ok {
				writeAPIError(
					w,
					http.StatusUnauthorized,
					"unauthorized",
				)
				return
			}

			if _, allowed := administrators[identity.UserID]; !allowed {
				writeAPIError(
					w,
					http.StatusForbidden,
					"administrator_required",
				)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}
