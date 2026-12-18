package httpserver

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

type AuthenticateAccessTokenExecutor interface {
	Execute(
		ctx context.Context,
		command application.AuthenticateAccessTokenCommand,
	) (application.AuthenticateAccessTokenResult, error)
}

// RequireWebSocketAuthentication aceita JWT do Identity ou um token
// de dispositivo LinkPTT. A identidade resultante sempre possui
// escopo restrito de salas.
func RequireWebSocketAuthentication(
	jwtVerifier AccessTokenVerifier,
	deviceAuthenticator AuthenticateAccessTokenExecutor,
	userAccessTokenLister ListAccessTokensExecutor,
) (func(http.Handler) http.Handler, error) {
	if jwtVerifier == nil ||
		deviceAuthenticator == nil ||
		userAccessTokenLister == nil {
		return nil, errors.New(
			"websocket authentication dependencies are required",
		)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			parts := strings.Fields(
				r.Header.Get("Authorization"),
			)

			if len(parts) != 2 ||
				!strings.EqualFold(parts[0], "Bearer") {
				rejectWebSocketAuthentication(w)
				return
			}

			rawToken := parts[1]

			// Tokens de dispositivo possuem prefixo próprio.
			if strings.HasPrefix(rawToken, "lptt_") {
				authenticateDeviceWebSocket(
					w,
					r,
					next,
					rawToken,
					deviceAuthenticator,
				)
				return
			}

			authenticateUserWebSocket(
				w,
				r,
				next,
				rawToken,
				jwtVerifier,
				userAccessTokenLister,
			)
		})
	}, nil
}

func authenticateDeviceWebSocket(
	w http.ResponseWriter,
	r *http.Request,
	next http.Handler,
	rawToken string,
	authenticator AuthenticateAccessTokenExecutor,
) {
	result, err := authenticator.Execute(
		r.Context(),
		application.AuthenticateAccessTokenCommand{
			Token: rawToken,
		},
	)
	if err != nil {
		if errors.Is(
			err,
			application.ErrInvalidAccessTokenCredential,
		) {
			rejectWebSocketAuthentication(w)
			return
		}

		writeAPIError(
			w,
			http.StatusServiceUnavailable,
			"authentication_unavailable",
		)
		return
	}

	tokenID := strings.TrimSpace(result.TokenID)
	userID := strings.TrimSpace(result.UserID)

	if tokenID == "" || userID == "" {
		writeAPIError(
			w,
			http.StatusServiceUnavailable,
			"authentication_unavailable",
		)
		return
	}

	identity := application.Identity{
		UserID:               userID,
		AccessTokenIDs:       []string{tokenID},
		AllowedRoomIDs:       result.RoomIDs,
		RoomAccessRestricted: true,
	}

	ctx, cancel := contextWithExpiration(
		r.Context(),
		result.ExpiresAt,
	)
	defer cancel()

	ctx = application.WithIdentity(ctx, identity)

	next.ServeHTTP(
		w,
		r.WithContext(ctx),
	)
}

func authenticateUserWebSocket(
	w http.ResponseWriter,
	r *http.Request,
	next http.Handler,
	rawToken string,
	verifier AccessTokenVerifier,
	tokenLister ListAccessTokensExecutor,
) {
	principal, err := verifier.Verify(
		r.Context(),
		rawToken,
	)
	if err != nil ||
		principal == nil ||
		strings.TrimSpace(principal.Subject) == "" {
		rejectWebSocketAuthentication(w)
		return
	}

	result, err := tokenLister.Execute(
		r.Context(),
		application.ListAccessTokensCommand{
			UserID: principal.Subject,
		},
	)
	if err != nil {
		writeAPIError(
			w,
			http.StatusServiceUnavailable,
			"authentication_unavailable",
		)
		return
	}

	identity, expiresAt, err := buildUserWebSocketIdentity(
		principal.Subject,
		result.Tokens,
	)
	if err != nil {
		writeAPIError(
			w,
			http.StatusServiceUnavailable,
			"authentication_unavailable",
		)
		return
	}

	ctx, cancel := contextWithExpiration(
		r.Context(),
		expiresAt,
	)
	defer cancel()

	ctx = authn.WithPrincipal(ctx, principal)
	ctx = application.WithIdentity(ctx, identity)

	next.ServeHTTP(
		w,
		r.WithContext(ctx),
	)
}

func buildUserWebSocketIdentity(
	userID string,
	tokens []application.AccessTokenListItem,
) (application.Identity, *time.Time, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return application.Identity{}, nil, errors.New(
			"websocket identity has no user ID",
		)
	}

	tokenIDs := make(map[string]struct{})
	roomIDs := make(map[string]struct{})

	var earliestExpiration *time.Time

	for _, token := range tokens {
		// Tokens revogados ou expirados não concedem escopo.
		if !token.Active {
			continue
		}

		tokenID := strings.TrimSpace(token.ID)
		if tokenID == "" {
			return application.Identity{}, nil, errors.New(
				"active access token has no ID",
			)
		}

		tokenIDs[tokenID] = struct{}{}

		for _, roomID := range token.RoomIDs {
			roomID = strings.TrimSpace(roomID)
			if roomID != "" {
				roomIDs[roomID] = struct{}{}
			}
		}

		// Encerramos a sessão na primeira expiração de qualquer
		// concessão ativa. O cliente poderá reconectar e receber
		// o escopo atualizado.
		if token.ExpiresAt != nil {
			expiration := token.ExpiresAt.UTC()

			if earliestExpiration == nil ||
				expiration.Before(*earliestExpiration) {
				value := expiration
				earliestExpiration = &value
			}
		}
	}

	accessTokenIDs := make([]string, 0, len(tokenIDs))
	for tokenID := range tokenIDs {
		accessTokenIDs = append(accessTokenIDs, tokenID)
	}
	sort.Strings(accessTokenIDs)

	allowedRoomIDs := make([]string, 0, len(roomIDs))
	for roomID := range roomIDs {
		allowedRoomIDs = append(allowedRoomIDs, roomID)
	}
	sort.Strings(allowedRoomIDs)

	return application.Identity{
		UserID:               userID,
		AccessTokenIDs:       accessTokenIDs,
		AllowedRoomIDs:       allowedRoomIDs,
		RoomAccessRestricted: true,
	}, earliestExpiration, nil
}

func contextWithExpiration(
	parent context.Context,
	expiresAt *time.Time,
) (context.Context, context.CancelFunc) {
	if expiresAt == nil {
		return parent, func() {}
	}

	return context.WithDeadline(
		parent,
		expiresAt.UTC(),
	)
}

func rejectWebSocketAuthentication(w http.ResponseWriter) {
	w.Header().Set(
		"WWW-Authenticate",
		`Bearer realm="linkptt", error="invalid_token"`,
	)

	writeAPIError(
		w,
		http.StatusUnauthorized,
		"unauthorized",
	)
}
