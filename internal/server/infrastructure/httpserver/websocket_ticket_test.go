package httpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

func TestWebSocketTicketStoreConsumesTicketOnlyOnce(t *testing.T) {
	store := NewWebSocketTicketStore()

	ticket, expiresAt, err := store.Issue(
		"jwt-valid",
		time.Now().UTC().Add(time.Hour),
	)
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}

	if ticket == "" {
		t.Fatal("ticket must not be empty")
	}

	if !expiresAt.After(time.Now()) ||
		expiresAt.After(time.Now().Add(websocketTicketTTL)) {
		t.Fatalf("unexpected ticket expiration: %v", expiresAt)
	}

	token, ok := store.Consume(ticket)
	if !ok {
		t.Fatal("first ticket consumption must succeed")
	}

	if token != "jwt-valid" {
		t.Fatalf("access token = %q, want jwt-valid", token)
	}

	if _, ok := store.Consume(ticket); ok {
		t.Fatal("ticket must not be reusable")
	}
}

func TestWebSocketTicketStoreNeverOutlivesAccessToken(t *testing.T) {
	store := NewWebSocketTicketStore()

	now := time.Now().UTC()
	store.now = func() time.Time {
		return now
	}

	tokenExpiresAt := now.Add(10 * time.Second)

	ticket, expiresAt, err := store.Issue(
		"jwt-valid",
		tokenExpiresAt,
	)
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}

	if !expiresAt.Equal(tokenExpiresAt) {
		t.Fatalf(
			"ticket expires at %v, want access token expiration %v",
			expiresAt,
			tokenExpiresAt,
		)
	}

	now = tokenExpiresAt

	if _, ok := store.Consume(ticket); ok {
		t.Fatal("ticket must not be accepted after access token expiration")
	}
}

func TestWebSocketTicketStoreRejectsExpiredAccessToken(t *testing.T) {
	store := NewWebSocketTicketStore()

	_, _, err := store.Issue(
		"jwt-valid",
		time.Now().UTC().Add(-time.Second),
	)

	if err == nil {
		t.Fatal("expected expired access token to be rejected")
	}
}

func TestWebSocketTicketHandlerIssuesTicketForAuthenticatedUser(t *testing.T) {
	store := NewWebSocketTicketStore()

	handler, err := NewWebSocketTicketHandler(store)
	if err != nil {
		t.Fatalf("create handler: %v", err)
	}

	principal := &authn.Principal{
		Subject:   "user-123",
		ClientID:  "terminal-client",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/websocket-tickets",
		nil,
	)

	request.Header.Set("Authorization", "Bearer jwt-valid")

	ctx := authn.WithPrincipal(request.Context(), principal)
	ctx = application.WithIdentity(ctx, application.Identity{
		UserID: principal.Subject,
	})

	request = request.WithContext(ctx)

	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf(
			"status = %d, want %d; body = %s",
			response.Code,
			http.StatusCreated,
			response.Body.String(),
		)
	}

	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("ticket response must not be cached")
	}

	var result websocketTicketResponse

	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if result.Ticket == "" {
		t.Fatal("response ticket must not be empty")
	}

	token, ok := store.Consume(result.Ticket)
	if !ok {
		t.Fatal("issued ticket must be consumable")
	}

	if token != "jwt-valid" {
		t.Fatalf("stored token = %q, want jwt-valid", token)
	}
}

func TestWebSocketTicketAuthenticationConsumesTicketAndAuthenticatesJWT(
	t *testing.T,
) {
	store := NewWebSocketTicketStore()

	jwtExpiresAt := time.Now().UTC().Add(30 * time.Minute)

	principal := &authn.Principal{
		Subject:   "user-123",
		ClientID:  "terminal-client",
		SessionID: "session-123",
		ExpiresAt: jwtExpiresAt,
	}

	membership, err := domain.NewRoomMembership(
		"room-member-002",
		"user-123",
		"session-123",
		time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}

	membershipLister := &websocketRoomMembershipListerFake{
		memberships: []domain.RoomMembership{membership},
	}

	ticket, _, err := store.Issue(
		"jwt-valid",
		time.Now().UTC().Add(time.Hour),
	)
	if err != nil {
		t.Fatalf("issue ticket: %v", err)
	}

	verifier := websocketAuthVerifierFake{
		principal: principal,
	}

	tokenLister := &websocketUserTokenListerFake{
		result: application.ListAccessTokensResult{
			UserID: "user-123",
			Tokens: []application.AccessTokenListItem{
				{
					ID:      "access-token-001",
					Active:  true,
					RoomIDs: []string{"room-001"},
				},
			},
		},
	}

	registry := NewAccessTokenSessionRegistry()

	middleware, err := RequireWebSocketAuthenticationWithTickets(
		verifier,
		&websocketDeviceAuthenticatorFake{},
		tokenLister,
		registry,
		store,
		membershipLister,
	)
	if err != nil {
		t.Fatalf("create middleware: %v", err)
	}

	nextCalled := false

	next := http.HandlerFunc(func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		nextCalled = true

		identity, ok := application.IdentityFromContext(r.Context())
		if !ok {
			t.Error("application identity missing")
			return
		}

		if identity.UserID != "user-123" {
			t.Errorf("user ID = %q, want user-123", identity.UserID)
		}

		if identity.SessionID != "session-123" {
			t.Errorf(
				"session ID = %q, want session-123",
				identity.SessionID,
			)
		}

		if membershipLister.calls != 1 {
			t.Errorf(
				"membership lookup calls = %d, want 1",
				membershipLister.calls,
			)
		}

		if membershipLister.userID != "user-123" ||
			membershipLister.sessionID != "session-123" {
			t.Error("membership lookup used the wrong identity")
		}

		if !identity.AllowsRoom("room-member-002") {
			t.Error("active room membership must authorize room-member-002")
		}

		deadline, ok := r.Context().Deadline()
		if !ok || !deadline.Equal(jwtExpiresAt) {
			t.Errorf("WebSocket deadline must match JWT expiration")
		}

		if identity.AllowsRoom("room-unauthorized") {
			t.Error("unexpected authorization for another room")
		}

		w.WriteHeader(http.StatusNoContent)
	})

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set(
		"Sec-WebSocket-Protocol",
		websocketTicketSubprotocolPrefix+ticket,
	)

	response := httptest.NewRecorder()

	middleware(next).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf(
			"status = %d, want %d; body = %s",
			response.Code,
			http.StatusNoContent,
			response.Body.String(),
		)
	}

	if !nextCalled {
		t.Fatal("authenticated request must reach the next handler")
	}

	if tokenLister.calls != 2 {
		t.Fatalf(
			"token list calls = %d, want 2",
			tokenLister.calls,
		)
	}

	// O mesmo ticket não pode abrir uma segunda conexão.
	replay := httptest.NewRequest(http.MethodGet, "/ws", nil)
	replay.Header.Set(
		"Sec-WebSocket-Protocol",
		websocketTicketSubprotocolPrefix+ticket,
	)

	replayResponse := httptest.NewRecorder()
	middleware(next).ServeHTTP(replayResponse, replay)

	if replayResponse.Code != http.StatusUnauthorized {
		t.Fatalf(
			"replay status = %d, want %d",
			replayResponse.Code,
			http.StatusUnauthorized,
		)
	}
}
