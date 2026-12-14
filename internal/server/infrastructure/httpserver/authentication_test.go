package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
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
