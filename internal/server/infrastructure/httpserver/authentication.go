package httpserver

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

type AccessTokenVerifier interface {
	Verify(
		ctx context.Context,
		rawToken string,
	) (*authn.Principal, error)
}

func RequireAuthentication(
	verifier AccessTokenVerifier,
) (func(http.Handler) http.Handler, error) {
	if verifier == nil {
		return nil, errors.New(
			"access token verifier is required",
		)
	}

	middleware := func(next http.Handler) http.Handler {
		return http.HandlerFunc(
			func(w http.ResponseWriter, r *http.Request) {
				parts := strings.Fields(
					r.Header.Get("Authorization"),
				)

				if len(parts) != 2 ||
					!strings.EqualFold(parts[0], "Bearer") {
					w.Header().Set(
						"WWW-Authenticate",
						`Bearer realm="linkptt"`,
					)

					writeAPIError(
						w,
						http.StatusUnauthorized,
						"unauthorized",
					)
					return
				}

				principal, err := verifier.Verify(
					r.Context(),
					parts[1],
				)

				if err != nil || principal == nil {
					w.Header().Set(
						"WWW-Authenticate",
						`Bearer realm="linkptt", error="invalid_token"`,
					)

					writeAPIError(
						w,
						http.StatusUnauthorized,
						"unauthorized",
					)
					return
				}

				ctx := authn.WithPrincipal(
					r.Context(),
					principal,
				)

				ctx = application.WithIdentity(ctx, application.Identity{
					UserID:    principal.Subject,
					SessionID: principal.SessionID,
				})

				next.ServeHTTP(
					w,
					r.WithContext(ctx),
				)
			},
		)
	}

	return middleware, nil
}
