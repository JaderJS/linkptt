package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	wsadapter "github.com/JaderJS/linkptt/internal/server/adapters/websocket"
	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
	coderws "github.com/coder/websocket"
)

type fakeAccessTokenVerifier struct {
	principal *authn.Principal
	err       error
}

func (f fakeAccessTokenVerifier) Verify(
	_ context.Context,
	token string,
) (*authn.Principal, error) {
	if token != "valid-token" {
		return nil, errors.New("invalid token")
	}

	return f.principal, f.err
}

func TestRequireAuthentication(t *testing.T) {
	principal := &authn.Principal{
		Subject:  "user-123",
		ClientID: "native-client",
	}

	middleware, err := RequireAuthentication(
		fakeAccessTokenVerifier{
			principal: principal,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	next := http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			authenticated, ok := authn.PrincipalFromContext(
				r.Context(),
			)

			if !ok {
				t.Fatal("principal not found in request context")
			}

			if authenticated.Subject != "user-123" {
				t.Errorf(
					"unexpected subject: %s",
					authenticated.Subject,
				)
			}

			w.WriteHeader(http.StatusNoContent)
		},
	)

	handler := middleware(next)

	tests := []struct {
		name       string
		authHeader string
		wantStatus int
	}{
		{
			name:       "missing authorization",
			authHeader: "",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "wrong scheme",
			authHeader: "Basic valid-token",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "invalid token",
			authHeader: "Bearer invalid-token",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "valid token",
			authHeader: "Bearer valid-token",
			wantStatus: http.StatusNoContent,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(
				http.MethodGet,
				"/api/v1/rooms",
				nil,
			)

			if tt.authHeader != "" {
				request.Header.Set(
					"Authorization",
					tt.authHeader,
				)
			}

			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Errorf(
					"unexpected status: got %d, want %d",
					response.Code,
					tt.wantStatus,
				)
			}
		})
	}
}

func TestRequireAuthenticationRejectsNilVerifier(
	t *testing.T,
) {
	_, err := RequireAuthentication(nil)

	if err == nil {
		t.Fatal("expected error for nil verifier")
	}
}

func TestAuthenticatedRouterProtectsWebSocketAndPropagatesPrincipal(
	t *testing.T,
) {
	principal := &authn.Principal{
		Subject:  "user-123",
		ClientID: "native-client",
	}

	sessionHandler := wsadapter.SessionHandlerFunc(
		func(
			ctx context.Context,
			connection *wsadapter.Connection,
		) error {

			identity, ok := application.IdentityFromContext(ctx)

			if !ok || identity.UserID != "user-123" {
				t.Errorf("authenticated application identity was not propagated")
			}

			authenticated, ok := authn.PrincipalFromContext(ctx)
			if !ok {
				return errors.New("authenticated principal missing")
			}

			return connection.Write(
				ctx,
				wsadapter.Message{
					Type:    coderws.MessageText,
					Payload: []byte(authenticated.Subject),
				},
			)
		},
	)

	gateway, err := wsadapter.NewGateway(
		context.Background(),
		sessionHandler,
		wsadapter.GatewayOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}

	router, err := NewAuthenticatedRouterWithWebSocket(
		nil,
		gateway,
		fakeAccessTokenVerifier{
			principal: principal,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(router)
	defer server.Close()

	endpoint := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	// Primeiro: conexão sem autenticação.
	_, response, err := coderws.Dial(ctx, endpoint, nil)

	if err == nil {
		t.Fatal("expected unauthenticated WebSocket connection to fail")
	}

	if response == nil {
		t.Fatal("expected HTTP response from rejected handshake")
	}

	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf(
			"status = %d, want %d",
			response.StatusCode,
			http.StatusUnauthorized,
		)
	}

	if response.Body != nil {
		_ = response.Body.Close()
	}

	// Segundo: conexão autenticada.
	headers := make(http.Header)
	headers.Set("Authorization", "Bearer valid-token")

	conn, _, err := coderws.Dial(
		ctx,
		endpoint,
		&coderws.DialOptions{
			HTTPHeader: headers,
		},
	)
	if err != nil {
		t.Fatalf("authenticated WebSocket dial: %v", err)
	}
	defer conn.CloseNow()

	messageType, payload, err := conn.Read(ctx)
	if err != nil {
		t.Fatalf("read authenticated response: %v", err)
	}

	if messageType != coderws.MessageText {
		t.Fatalf("message type = %v, want text", messageType)
	}

	if string(payload) != principal.Subject {
		t.Fatalf(
			"subject = %q, want %q",
			payload,
			principal.Subject,
		)
	}
}
