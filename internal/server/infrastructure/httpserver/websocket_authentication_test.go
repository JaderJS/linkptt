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
	result  application.AuthenticateAccessTokenResult
	err     error
	command application.AuthenticateAccessTokenCommand
	calls   int
}

func (f *websocketDeviceAuthenticatorFake) Execute(
	_ context.Context,
	command application.AuthenticateAccessTokenCommand,
) (application.AuthenticateAccessTokenResult, error) {
	f.calls++
	f.command = command
	return f.result, f.err
}

type websocketUserTokenListerFake struct {
	result  application.ListAccessTokensResult
	err     error
	command application.ListAccessTokensCommand
	calls   int
}

func (f *websocketUserTokenListerFake) Execute(
	_ context.Context,
	command application.ListAccessTokensCommand,
) (application.ListAccessTokensResult, error) {
	f.calls++
	f.command = command
	return f.result, f.err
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

	if deviceAuthenticator.calls != 1 ||
		deviceAuthenticator.command.Token != "lptt_device-secret" {
		t.Fatal("device authenticator was not called with the expected token")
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

	if tokenLister.calls != 1 ||
		tokenLister.command.UserID != "user-123" {
		t.Fatal("active access tokens were not loaded for the JWT subject")
	}

	if deviceAuthenticator.calls != 0 {
		t.Fatal("device authenticator must not be called for a JWT")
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
