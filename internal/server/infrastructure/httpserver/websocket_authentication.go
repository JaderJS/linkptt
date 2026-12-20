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
//
// O registry deve ser compartilhado com o AccessTokenHandler para
// permitir o cancelamento das sessões durante uma revogação.
func RequireWebSocketAuthentication(
	jwtVerifier AccessTokenVerifier,
	deviceAuthenticator AuthenticateAccessTokenExecutor,
	userAccessTokenLister ListAccessTokensExecutor,
	registries ...*AccessTokenSessionRegistry,
) (func(http.Handler) http.Handler, error) {
	if jwtVerifier == nil ||
		deviceAuthenticator == nil ||
		userAccessTokenLister == nil {
		return nil, errors.New(
			"websocket authentication dependencies are required",
		)
	}

	if len(registries) > 1 {
		return nil, errors.New(
			"only one access token session registry may be provided",
		)
	}

	registry := NewAccessTokenSessionRegistry()

	if len(registries) == 1 {
		if registries[0] == nil {
			return nil, errors.New(
				"access token session registry is required",
			)
		}

		registry = registries[0]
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

			if strings.HasPrefix(rawToken, "lptt_") {
				authenticateDeviceWebSocket(
					w,
					r,
					next,
					rawToken,
					deviceAuthenticator,
					registry,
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
				registry,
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
	registry *AccessTokenSessionRegistry,
) {
	command := application.AuthenticateAccessTokenCommand{
		Token: rawToken,
	}

	// Primeira autenticação: identifica o token e suas permissões.
	result, err := authenticator.Execute(r.Context(), command)
	if err != nil {
		writeWebSocketAuthenticationError(w, err, r.Context())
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

	sessionCtx, cancel := contextWithExpiration(
		r.Context(),
		result.ExpiresAt,
	)

	unregister, err := registry.Register(
		[]string{tokenID},
		cancel,
	)
	if err != nil {
		cancel()
		writeAPIError(
			w,
			http.StatusServiceUnavailable,
			"authentication_unavailable",
		)
		return
	}

	defer func() {
		unregister()
		cancel()
	}()

	// Segunda autenticação: como a sessão já está registrada,
	// qualquer revogação concorrente poderá cancelar seu contexto.
	confirmed, err := authenticator.Execute(sessionCtx, command)
	if err != nil {
		writeWebSocketAuthenticationError(w, err, sessionCtx)
		return
	}

	if sessionCtx.Err() != nil {
		rejectWebSocketAuthentication(w)
		return
	}

	if strings.TrimSpace(confirmed.TokenID) != tokenID ||
		strings.TrimSpace(confirmed.UserID) != userID {
		rejectWebSocketAuthentication(w)
		return
	}

	identity := application.Identity{
		UserID:               userID,
		AccessTokenIDs:       []string{tokenID},
		AllowedRoomIDs:       confirmed.RoomIDs,
		RoomAccessRestricted: true,
	}

	sessionCtx = application.WithIdentity(sessionCtx, identity)

	next.ServeHTTP(
		w,
		r.WithContext(sessionCtx),
	)
}

func authenticateUserWebSocket(
	w http.ResponseWriter,
	r *http.Request,
	next http.Handler,
	rawToken string,
	verifier AccessTokenVerifier,
	tokenLister ListAccessTokensExecutor,
	registry *AccessTokenSessionRegistry,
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

	command := application.ListAccessTokensCommand{
		UserID: principal.Subject,
	}

	// Primeira consulta: constrói o escopo inicial do usuário.
	result, err := tokenLister.Execute(r.Context(), command)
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

	identity.SessionID = strings.TrimSpace(principal.SessionID)

	sessionCtx, cancel := contextWithExpiration(
		r.Context(),
		expiresAt,
	)

	unregister, err := registry.Register(
		identity.AccessTokenIDs,
		cancel,
	)
	if err != nil {
		cancel()
		writeAPIError(
			w,
			http.StatusServiceUnavailable,
			"authentication_unavailable",
		)
		return
	}

	defer func() {
		unregister()
		cancel()
	}()

	// Segunda consulta: confirma que todos os tokens que concederam
	// o escopo inicial continuam ativos depois do registro da sessão.
	confirmed, err := tokenLister.Execute(sessionCtx, command)
	if err != nil {
		writeWebSocketAuthenticationError(w, err, sessionCtx)
		return
	}

	if sessionCtx.Err() != nil {
		rejectWebSocketAuthentication(w)
		return
	}

	if !allAccessTokensRemainActive(
		identity.AccessTokenIDs,
		confirmed.Tokens,
	) {
		rejectWebSocketAuthentication(w)
		return
	}

	sessionCtx = authn.WithPrincipal(sessionCtx, principal)
	sessionCtx = application.WithIdentity(sessionCtx, identity)

	next.ServeHTTP(
		w,
		r.WithContext(sessionCtx),
	)
}

func allAccessTokensRemainActive(
	expectedTokenIDs []string,
	tokens []application.AccessTokenListItem,
) bool {
	active := make(map[string]struct{}, len(tokens))

	for _, token := range tokens {
		if !token.Active {
			continue
		}

		tokenID := strings.TrimSpace(token.ID)
		if tokenID != "" {
			active[tokenID] = struct{}{}
		}
	}

	for _, tokenID := range expectedTokenIDs {
		if _, exists := active[tokenID]; !exists {
			return false
		}
	}

	return true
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
	baseCtx, cancelBase := context.WithCancel(parent)

	if expiresAt == nil {
		return baseCtx, cancelBase
	}

	deadlineCtx, cancelDeadline := context.WithDeadline(
		baseCtx,
		expiresAt.UTC(),
	)

	cancel := func() {
		cancelDeadline()
		cancelBase()
	}

	return deadlineCtx, cancel
}

func writeWebSocketAuthenticationError(
	w http.ResponseWriter,
	err error,
	ctx context.Context,
) {
	if ctx != nil && ctx.Err() != nil {
		rejectWebSocketAuthentication(w)
		return
	}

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
