package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
)

type accessTokenHandlerTestExecutor struct {
	command application.CreateAccessTokenCommand
	result  application.CreateAccessTokenResult
	err     error
	calls   int
}

type accessTokenHandlerTestLister struct {
	command application.ListAccessTokensCommand
	result  application.ListAccessTokensResult
	err     error
	calls   int
}

func (e *accessTokenHandlerTestLister) Execute(
	ctx context.Context,
	command application.ListAccessTokensCommand,
) (application.ListAccessTokensResult, error) {
	e.calls++
	e.command = command
	return e.result, e.err
}

type accessTokenHandlerTestRevoker struct {
	command application.RevokeAccessTokenCommand
	result  application.RevokeAccessTokenResult
	err     error
	calls   int
}

func (e *accessTokenHandlerTestRevoker) Execute(
	ctx context.Context,
	command application.RevokeAccessTokenCommand,
) (application.RevokeAccessTokenResult, error) {
	e.calls++
	e.command = command
	return e.result, e.err
}

func (e *accessTokenHandlerTestExecutor) Execute(
	ctx context.Context,
	command application.CreateAccessTokenCommand,
) (application.CreateAccessTokenResult, error) {
	e.calls++
	e.command = command

	if e.err != nil {
		return application.CreateAccessTokenResult{}, e.err
	}

	return e.result, nil
}

func newAccessTokenHandlerFixture(
	t *testing.T,
) (*AccessTokenHandler, *accessTokenHandlerTestExecutor) {
	handler, executor, _, _ := newAccessTokenHandlerFullFixture(t)
	return handler, executor
}

func accessTokenAdminRequest(
	method string,
	target string,
	body string,
	userID string,
) *http.Request {
	request := httptest.NewRequest(
		method,
		target,
		strings.NewReader(body),
	)

	ctx := application.WithIdentity(
		request.Context(),
		application.Identity{
			UserID: userID,
		},
	)

	return request.WithContext(ctx)
}

func TestAccessTokenHandlerCreate(t *testing.T) {
	handler, executor := newAccessTokenHandlerFixture(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	expiresAt := "2027-01-18T12:00:00Z"

	body := `{
		"user_id": "terminal-user-001",
		"name": "Terminal recepção",
		"room_ids": ["room-001"],
		"expires_at": "` + expiresAt + `"
	}`

	request := accessTokenAdminRequest(
		http.MethodPost,
		"/api/v1/access-tokens",
		body,
		"admin-001",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf(
			"status = %d, want %d; body: %s",
			response.Code,
			http.StatusCreated,
			response.Body.String(),
		)
	}

	if executor.calls != 1 {
		t.Fatalf("executor calls = %d, want 1", executor.calls)
	}

	if executor.command.UserID != "terminal-user-001" {
		t.Fatalf("UserID = %q", executor.command.UserID)
	}

	if executor.command.Name != "Terminal recepção" {
		t.Fatalf("Name = %q", executor.command.Name)
	}

	if executor.command.CreatedByUserID != "admin-001" {
		t.Fatalf(
			"CreatedByUserID = %q, want admin-001",
			executor.command.CreatedByUserID,
		)
	}

	if len(executor.command.RoomIDs) != 1 ||
		executor.command.RoomIDs[0] != "room-001" {
		t.Fatalf("unexpected room IDs: %v", executor.command.RoomIDs)
	}

	if executor.command.ExpiresAt == nil {
		t.Fatal("expected expiration")
	}

	var result createAccessTokenResponse

	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatalf("decode response: %v", err)
	}

	if result.Token != executor.result.Token {
		t.Fatal("response must contain the generated secret")
	}

	if result.ID != executor.result.ID {
		t.Fatalf("ID = %q", result.ID)
	}

	if result.TokenPrefix != executor.result.TokenPrefix {
		t.Fatalf("TokenPrefix = %q", result.TokenPrefix)
	}

	if response.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("response must not be cached")
	}
}

func TestAccessTokenHandlerCreateWithoutExpiration(t *testing.T) {
	handler, executor := newAccessTokenHandlerFixture(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	body := `{
		"user_id": "terminal-user-001",
		"name": "Terminal recepção",
		"room_ids": ["room-001"]
	}`

	request := accessTokenAdminRequest(
		http.MethodPost,
		"/api/v1/access-tokens",
		body,
		"admin-001",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf(
			"status = %d, want %d; body: %s",
			response.Code,
			http.StatusCreated,
			response.Body.String(),
		)
	}

	if executor.command.ExpiresAt != nil {
		t.Fatal("expected no expiration")
	}
}

func TestAccessTokenHandlerCreateRejectsNonAdministrator(t *testing.T) {
	handler, executor := newAccessTokenHandlerFixture(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodPost,
		"/api/v1/access-tokens",
		`{}`,
		"ordinary-user",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusForbidden,
		)
	}

	if executor.calls != 0 {
		t.Fatal("executor must not be called")
	}
}

func TestAccessTokenHandlerCreateRejectsMissingIdentity(t *testing.T) {
	handler, executor := newAccessTokenHandlerFixture(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/access-tokens",
		strings.NewReader(`{}`),
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusUnauthorized,
		)
	}

	if executor.calls != 0 {
		t.Fatal("executor must not be called")
	}
}

func TestAccessTokenHandlerCreateRejectsInvalidJSON(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "malformed JSON",
			body: `{"user_id":`,
		},
		{
			name: "unknown field",
			body: `{
				"user_id": "user-001",
				"created_by_user_id": "attacker"
			}`,
		},
		{
			name: "trailing JSON",
			body: `{} {}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			handler, executor := newAccessTokenHandlerFixture(t)

			mux := http.NewServeMux()
			handler.RegisterRoutes(mux, []string{"admin-001"})

			request := accessTokenAdminRequest(
				http.MethodPost,
				"/api/v1/access-tokens",
				test.body,
				"admin-001",
			)

			response := httptest.NewRecorder()
			mux.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf(
					"status = %d, want %d",
					response.Code,
					http.StatusBadRequest,
				)
			}

			if executor.calls != 0 {
				t.Fatal("executor must not be called")
			}
		})
	}
}

func TestAccessTokenHandlerCreatePropagatesApplicationError(t *testing.T) {
	handler, executor := newAccessTokenHandlerFixture(t)

	executor.err = errors.New("database unavailable")

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodPost,
		"/api/v1/access-tokens",
		`{
			"user_id": "terminal-user-001",
			"name": "Terminal",
			"room_ids": ["room-001"]
		}`,
		"admin-001",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusInternalServerError,
		)
	}
}

func TestNewAccessTokenHandlerRejectsMissingDependencies(t *testing.T) {
	_, err := NewAccessTokenHandler(nil, nil, nil, nil)

	if !errors.Is(err, application.ErrMissingDependency) {
		t.Fatalf(
			"expected ErrMissingDependency, got %v",
			err,
		)
	}
}
func newAccessTokenHandlerFullFixture(
	t *testing.T,
) (
	*AccessTokenHandler,
	*accessTokenHandlerTestExecutor,
	*accessTokenHandlerTestLister,
	*accessTokenHandlerTestRevoker,
) {
	t.Helper()

	executor := &accessTokenHandlerTestExecutor{
		result: application.CreateAccessTokenResult{
			ID:          "access-token-001",
			UserID:      "terminal-user-001",
			Name:        "Terminal recepção",
			Token:       "lptt_example-secret",
			TokenPrefix: "lptt_example",
			CreatedAt:   time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
			RoomIDs:     []string{"room-001"},
		},
	}

	lister := &accessTokenHandlerTestLister{
		result: application.ListAccessTokensResult{
			UserID: "terminal-user-001",
			Tokens: []application.AccessTokenListItem{
				{
					ID:              "access-token-001",
					UserID:          "terminal-user-001",
					Name:            "Terminal recepção",
					TokenPrefix:     "lptt_example",
					CreatedByUserID: "admin-001",
					CreatedAt:       time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
					RoomIDs:         []string{"room-001"},
					Active:          true,
				},
			},
		},
	}

	revoker := &accessTokenHandlerTestRevoker{
		result: application.RevokeAccessTokenResult{
			TokenID: "access-token-001",
		},
	}

	// Registro compartilhado pelas sessões simuladas neste teste.
	sessionRegistry := NewAccessTokenSessionRegistry()

	handler, err := NewAccessTokenHandler(
		executor,
		lister,
		revoker,
		sessionRegistry,
	)
	if err != nil {
		t.Fatal(err)
	}

	return handler, executor, lister, revoker
}

func TestAccessTokenHandlerListByUser(t *testing.T) {
	handler, _, lister, _ := newAccessTokenHandlerFullFixture(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodGet,
		"/api/v1/users/terminal-user-001/access-tokens",
		"",
		"admin-001",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	if lister.calls != 1 || lister.command.UserID != "terminal-user-001" {
		t.Fatal("unexpected list executor invocation")
	}

	var result listAccessTokensResponse
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}

	if len(result.Tokens) != 1 {
		t.Fatalf("tokens = %d, want 1", len(result.Tokens))
	}

	if strings.Contains(response.Body.String(), `"token":`) {
		t.Fatal("list response must never expose the complete token")
	}
}

func TestAccessTokenHandlerListByUserReturnsEmptyArray(t *testing.T) {
	handler, _, lister, _ := newAccessTokenHandlerFullFixture(t)
	lister.result.Tokens = nil

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodGet,
		"/api/v1/users/terminal-user-001/access-tokens",
		"",
		"admin-001",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}

	if !strings.Contains(response.Body.String(), `"tokens":[]`) {
		t.Fatalf("expected empty array, got: %s", response.Body.String())
	}
}

func TestAccessTokenHandlerListByUserRejectsNonAdministrator(t *testing.T) {
	handler, _, lister, _ := newAccessTokenHandlerFullFixture(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodGet,
		"/api/v1/users/terminal-user-001/access-tokens",
		"",
		"ordinary-user",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", response.Code)
	}

	if lister.calls != 0 {
		t.Fatal("list executor must not be called")
	}
}

func TestAccessTokenHandlerRevoke(t *testing.T) {
	handler, _, _, revoker := newAccessTokenHandlerFullFixture(t)

	sessionCtx, cancelSession := context.WithCancel(context.Background())
	defer cancelSession()

	unregister, err := handler.sessionRegistry.Register(
		[]string{"access-token-001"},
		cancelSession,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodDelete,
		"/api/v1/access-tokens/access-token-001",
		"",
		"admin-001",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	if revoker.calls != 1 ||
		revoker.command.TokenID != "access-token-001" {
		t.Fatal("unexpected revoke executor invocation")
	}

	if !errors.Is(sessionCtx.Err(), context.Canceled) {
		t.Fatal("revoked access token session was not canceled")
	}
}

func TestAccessTokenHandlerRevokeReturnsNotFound(t *testing.T) {
	handler, _, _, revoker := newAccessTokenHandlerFullFixture(t)
	revoker.err = application.ErrAccessTokenNotFound

	sessionCtx, cancelSession := context.WithCancel(context.Background())
	defer cancelSession()

	unregister, err := handler.sessionRegistry.Register(
		[]string{"unknown-token"},
		cancelSession,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodDelete,
		"/api/v1/access-tokens/unknown-token",
		"",
		"admin-001",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", response.Code)
	}
	if sessionCtx.Err() != nil {
		t.Fatal("session must not be canceled when revocation fails")
	}
}

func TestAccessTokenHandlerRevokeRejectsNonAdministrator(t *testing.T) {
	handler, _, _, revoker := newAccessTokenHandlerFullFixture(t)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux, []string{"admin-001"})

	request := accessTokenAdminRequest(
		http.MethodDelete,
		"/api/v1/access-tokens/access-token-001",
		"",
		"ordinary-user",
	)

	response := httptest.NewRecorder()
	mux.ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", response.Code)
	}

	if revoker.calls != 0 {
		t.Fatal("revoke executor must not be called")
	}
}
