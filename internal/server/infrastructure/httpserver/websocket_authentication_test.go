package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

type websocketAuthVerifierFake struct {
	principal *authn.Principal
	err       error
}

func (f websocketAuthVerifierFake) Verify(
	_ context.Context,
	token string,
) (*authn.Principal, error) {
	if token != "jwt-valid" {
		return nil, errors.New("invalid JWT")
	}
	return f.principal, f.err
}

type websocketDeviceAuthenticatorFake struct {
	result    application.AuthenticateAccessTokenResult
	results   []application.AuthenticateAccessTokenResult
	err       error
	command   application.AuthenticateAccessTokenCommand
	calls     int
	onExecute func(int, context.Context)
}

func (f *websocketDeviceAuthenticatorFake) Execute(
	ctx context.Context,
	command application.AuthenticateAccessTokenCommand,
) (application.AuthenticateAccessTokenResult, error) {
	f.calls++
	f.command = command

	if f.onExecute != nil {
		f.onExecute(f.calls, ctx)
	}

	if f.err != nil {
		return application.AuthenticateAccessTokenResult{}, f.err
	}

	if len(f.results) > 0 {
		index := f.calls - 1
		if index >= len(f.results) {
			index = len(f.results) - 1
		}
		return f.results[index], nil
	}

	return f.result, nil
}

type websocketUserTokenListerFake struct {
	result    application.ListAccessTokensResult
	results   []application.ListAccessTokensResult
	err       error
	command   application.ListAccessTokensCommand
	calls     int
	onExecute func(int, context.Context)
}

func (f *websocketUserTokenListerFake) Execute(
	ctx context.Context,
	command application.ListAccessTokensCommand,
) (application.ListAccessTokensResult, error) {
	f.calls++
	f.command = command

	if f.onExecute != nil {
		f.onExecute(f.calls, ctx)
	}

	if f.err != nil {
		return application.ListAccessTokensResult{}, f.err
	}

	// Permite simular resultados diferentes em chamadas sucessivas.
	// É usado para testar a revogação durante a autenticação.
	if len(f.results) > 0 {
		index := f.calls - 1

		if index >= len(f.results) {
			index = len(f.results) - 1
		}

		return f.results[index], nil
	}

	return f.result, nil
}

func TestRequireWebSocketAuthenticationDeviceToken(t *testing.T) {
	expiresAt := time.Now().UTC().Add(time.Hour)

	deviceAuthenticator := &websocketDeviceAuthenticatorFake{
		result: application.AuthenticateAccessTokenResult{
			TokenID:   "device-token-001",
			UserID:    "terminal-user-001",
			RoomIDs:   []string{"room-001", "room-002"},
			ExpiresAt: &expiresAt,
		},
	}

	tokenLister := &websocketUserTokenListerFake{}

	middleware, err := RequireWebSocketAuthentication(
		websocketAuthVerifierFake{},
		deviceAuthenticator,
		tokenLister,
	)
	if err != nil {
		t.Fatal(err)
	}

	handler := middleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			identity, ok := application.IdentityFromContext(r.Context())
			if !ok {
				t.Fatal("identity missing")
			}

			if identity.UserID != "terminal-user-001" {
				t.Errorf("unexpected user ID: %q", identity.UserID)
			}
			if !identity.RoomAccessRestricted {
				t.Error("device identity must have restricted room access")
			}
			if !reflect.DeepEqual(
				identity.AccessTokenIDs,
				[]string{"device-token-001"},
			) {
				t.Errorf("unexpected token IDs: %v", identity.AccessTokenIDs)
			}
			if !reflect.DeepEqual(
				identity.AllowedRoomIDs,
				[]string{"room-001", "room-002"},
			) {
				t.Errorf("unexpected room IDs: %v", identity.AllowedRoomIDs)
			}

			if _, ok := authn.PrincipalFromContext(r.Context()); ok {
				t.Error("device token must not create an Identity JWT principal")
			}

			deadline, ok := r.Context().Deadline()
			if !ok || !deadline.Equal(expiresAt) {
				t.Errorf("unexpected context deadline: %v, present=%v", deadline, ok)
			}

			w.WriteHeader(http.StatusNoContent)
		},
	))

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Authorization", "Bearer lptt_device-secret")

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d; body = %s", response.Code, response.Body.String())
	}

	if deviceAuthenticator.calls != 2 ||
		deviceAuthenticator.command.Token != "lptt_device-secret" {
		t.Fatal("device authenticator must validate the token twice")
	}

	if tokenLister.calls != 0 {
		t.Fatal("JWT token lister must not be called for a device token")
	}
}

func TestRequireWebSocketAuthenticationJWTBuildsRestrictedScope(t *testing.T) {
	firstExpiration := time.Now().UTC().Add(2 * time.Hour)
	secondExpiration := time.Now().UTC().Add(time.Hour)

	verifier := websocketAuthVerifierFake{
		principal: &authn.Principal{
			Subject:  "user-123",
			ClientID: "dashboard",
		},
	}

	tokenLister := &websocketUserTokenListerFake{
		result: application.ListAccessTokensResult{
			UserID: "user-123",
			Tokens: []application.AccessTokenListItem{
				{
					ID:        "token-b",
					Active:    true,
					RoomIDs:   []string{"room-b", "room-shared"},
					ExpiresAt: &firstExpiration,
				},
				{
					ID:        "token-a",
					Active:    true,
					RoomIDs:   []string{"room-a", "room-shared"},
					ExpiresAt: &secondExpiration,
				},
				{
					ID:      "token-revoked",
					Active:  false,
					RoomIDs: []string{"room-secret"},
				},
			},
		},
	}

	deviceAuthenticator := &websocketDeviceAuthenticatorFake{}

	middleware, err := RequireWebSocketAuthentication(
		verifier,
		deviceAuthenticator,
		tokenLister,
	)
	if err != nil {
		t.Fatal(err)
	}

	handler := middleware(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			identity, ok := application.IdentityFromContext(r.Context())
			if !ok {
				t.Fatal("identity missing")
			}

			if identity.UserID != "user-123" {
				t.Errorf("unexpected user ID: %q", identity.UserID)
			}
			if !identity.RoomAccessRestricted {
				t.Error("JWT identity must have restricted room access")
			}

			wantTokens := []string{"token-a", "token-b"}
			if !reflect.DeepEqual(identity.AccessTokenIDs, wantTokens) {
				t.Errorf("token IDs = %v, want %v", identity.AccessTokenIDs, wantTokens)
			}

			wantRooms := []string{"room-a", "room-b", "room-shared"}
			if !reflect.DeepEqual(identity.AllowedRoomIDs, wantRooms) {
				t.Errorf("room IDs = %v, want %v", identity.AllowedRoomIDs, wantRooms)
			}

			if _, ok := authn.PrincipalFromContext(r.Context()); !ok {
				t.Error("JWT principal missing")
			}

			deadline, ok := r.Context().Deadline()
			if !ok || !deadline.Equal(secondExpiration) {
				t.Errorf("unexpected context deadline: %v, present=%v", deadline, ok)
			}

			w.WriteHeader(http.StatusNoContent)
		},
	))

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Authorization", "Bearer jwt-valid")

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d; body = %s", response.Code, response.Body.String())
	}

	if tokenLister.calls != 2 ||
		tokenLister.command.UserID != "user-123" {
		t.Fatal("active access tokens must be checked twice for the JWT subject")
	}
}

func TestBuildUserWebSocketIdentityWithoutActiveTokens(t *testing.T) {
	identity, expiresAt, err := buildUserWebSocketIdentity(
		"user-123",
		[]application.AccessTokenListItem{
			{
				ID:      "revoked-token",
				Active:  false,
				RoomIDs: []string{"room-001"},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if !identity.RoomAccessRestricted {
		t.Fatal("identity must remain restricted")
	}
	if len(identity.AllowedRoomIDs) != 0 {
		t.Fatalf("unexpected rooms: %v", identity.AllowedRoomIDs)
	}
	if len(identity.AccessTokenIDs) != 0 {
		t.Fatalf("unexpected tokens: %v", identity.AccessTokenIDs)
	}
	if expiresAt != nil {
		t.Fatal("expected no expiration")
	}
}

func TestRequireWebSocketAuthenticationRejectsInvalidDeviceToken(t *testing.T) {
	deviceAuthenticator := &websocketDeviceAuthenticatorFake{
		err: application.ErrInvalidAccessTokenCredential,
	}

	middleware, err := RequireWebSocketAuthentication(
		websocketAuthVerifierFake{},
		deviceAuthenticator,
		&websocketUserTokenListerFake{},
	)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Authorization", "Bearer lptt_invalid")

	response := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(
		http.ResponseWriter,
		*http.Request,
	) {
		t.Fatal("next handler must not be called")
	})).ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusUnauthorized)
	}
}

func TestRequireWebSocketAuthenticationReturnsUnavailableOnTokenListError(t *testing.T) {
	tokenLister := &websocketUserTokenListerFake{
		err: errors.New("database unavailable"),
	}

	middleware, err := RequireWebSocketAuthentication(
		websocketAuthVerifierFake{
			principal: &authn.Principal{
				Subject: "user-123",
			},
		},
		&websocketDeviceAuthenticatorFake{},
		tokenLister,
	)
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Authorization", "Bearer jwt-valid")

	response := httptest.NewRecorder()
	middleware(http.HandlerFunc(func(
		http.ResponseWriter,
		*http.Request,
	) {
		t.Fatal("next handler must not be called")
	})).ServeHTTP(response, request)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
}

func TestRequireWebSocketAuthenticationRejectsMissingDependencies(t *testing.T) {
	_, err := RequireWebSocketAuthentication(
		nil,
		&websocketDeviceAuthenticatorFake{},
		&websocketUserTokenListerFake{},
	)
	if err == nil {
		t.Fatal("expected missing dependency error")
	}
}

func TestDeviceSessionIsCanceledWhenTokenIsRevokedDuringAuthentication(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	deviceAuthenticator := &websocketDeviceAuthenticatorFake{
		result: application.AuthenticateAccessTokenResult{
			TokenID: "device-token-001",
			UserID:  "terminal-user-001",
			RoomIDs: []string{"room-001"},
		},
	}

	// Simula uma revogação depois que o primeiro teste de credencial
	// aconteceu e a sessão já foi registrada.
	deviceAuthenticator.onExecute = func(
		call int,
		_ context.Context,
	) {
		if call == 2 {
			registry.CancelSessions("device-token-001")
		}
	}

	middleware, err := RequireWebSocketAuthentication(
		websocketAuthVerifierFake{},
		deviceAuthenticator,
		&websocketUserTokenListerFake{},
		registry,
	)
	if err != nil {
		t.Fatal(err)
	}

	nextCalled := false

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set(
		"Authorization",
		"Bearer lptt_device-secret",
	)

	response := httptest.NewRecorder()

	middleware(http.HandlerFunc(func(
		http.ResponseWriter,
		*http.Request,
	) {
		nextCalled = true
	})).ServeHTTP(response, request)

	if nextCalled {
		t.Fatal("revoked device session must not reach the WebSocket gateway")
	}

	if response.Code != http.StatusUnauthorized {
		t.Fatalf(
			"status = %d, want %d; body = %s",
			response.Code,
			http.StatusUnauthorized,
			response.Body.String(),
		)
	}

	if deviceAuthenticator.calls != 2 {
		t.Fatalf(
			"authentication calls = %d, want 2",
			deviceAuthenticator.calls,
		)
	}
}

func TestRequireWebSocketAuthenticationRejectsNilSessionRegistry(
	t *testing.T,
) {
	_, err := RequireWebSocketAuthentication(
		websocketAuthVerifierFake{},
		&websocketDeviceAuthenticatorFake{},
		&websocketUserTokenListerFake{},
		nil,
	)

	if err == nil {
		t.Fatal("expected nil session registry error")
	}
}

func TestJWTSessionRejectsTokenRevokedDuringRegistration(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	expiresAt := time.Now().UTC().Add(time.Hour)

	activeResult := application.ListAccessTokensResult{
		UserID: "user-123",
		Tokens: []application.AccessTokenListItem{
			{
				ID:        "token-a",
				Active:    true,
				RoomIDs:   []string{"room-a"},
				ExpiresAt: &expiresAt,
			},
		},
	}

	revokedResult := application.ListAccessTokensResult{
		UserID: "user-123",
		Tokens: []application.AccessTokenListItem{
			{
				ID:      "token-a",
				Active:  false,
				RoomIDs: []string{"room-a"},
			},
		},
	}

	tokenLister := &websocketUserTokenListerFake{
		results: []application.ListAccessTokensResult{
			activeResult,
			revokedResult,
		},
	}

	middleware, err := RequireWebSocketAuthentication(
		websocketAuthVerifierFake{
			principal: &authn.Principal{
				Subject:  "user-123",
				ClientID: "dashboard",
			},
		},
		&websocketDeviceAuthenticatorFake{},
		tokenLister,
		registry,
	)
	if err != nil {
		t.Fatal(err)
	}

	nextCalled := false

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Authorization", "Bearer jwt-valid")

	response := httptest.NewRecorder()

	middleware(http.HandlerFunc(func(
		http.ResponseWriter,
		*http.Request,
	) {
		nextCalled = true
	})).ServeHTTP(response, request)

	if nextCalled {
		t.Fatal("JWT session must not continue with a revoked token")
	}

	if response.Code != http.StatusUnauthorized {
		t.Fatalf(
			"status = %d, want %d; body = %s",
			response.Code,
			http.StatusUnauthorized,
			response.Body.String(),
		)
	}

	if tokenLister.calls != 2 {
		t.Fatalf("token list calls = %d, want 2", tokenLister.calls)
	}

	registry.mu.Lock()
	defer registry.mu.Unlock()

	if len(registry.sessions) != 0 {
		t.Fatalf(
			"revoked session remained registered: %v",
			registry.sessions,
		)
	}
}

type websocketRoomMembershipListerFake struct {
	memberships []domain.RoomMembership
	userID      string
	sessionID   string
	calls       int
	err         error
}

func (f *websocketRoomMembershipListerFake) ListActiveByUserSession(
	_ context.Context,
	userID string,
	sessionID string,
) ([]domain.RoomMembership, error) {
	f.calls++
	f.userID = userID
	f.sessionID = sessionID

	if f.err != nil {
		return nil, f.err
	}

	return f.memberships, nil
}
