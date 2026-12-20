package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/eventbus"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/memory"
)

func newRoomAdministratorRouterForTest(
	t *testing.T,
	userID string,
	administratorIDs []string,
	websocketHandler http.Handler,
) http.Handler {
	t.Helper()

	repository := memory.NewRoomRepository()
	clock := testRoomClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}
	bus := eventbus.NewEventBus()
	t.Cleanup(bus.Close)

	createRoom, err := application.NewCreateRoom(
		repository,
		testRoomIDGenerator{id: "room-admin-test"},
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	archiveRoom, err := application.NewArchiveRoom(
		repository,
		repository,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	roomHandler, err := NewRoomHandler(
		createRoom,
		archiveRoom,
		repository,
		clock,
		bus,
	)
	if err != nil {
		t.Fatal(err)
	}

	router, err := NewAuthenticatedRouterWithWebSocketAndOrganizationManagementAndRoomAdministrators(
		roomHandler,
		websocketHandler,
		fakeAccessTokenVerifier{
			principal: &authn.Principal{
				Subject:  userID,
				ClientID: "test-client",
			},
		},
		nil,
		nil,
		administratorIDs,
	)
	if err != nil {
		t.Fatal(err)
	}

	return router
}

func TestAuthenticatedRoomListAllowsAnyAuthenticatedUser(t *testing.T) {
	tests := []struct {
		name             string
		userID           string
		administratorIDs []string
		authorization    string
		wantStatus       int
	}{
		{
			name:             "unauthenticated request",
			userID:           "admin-1",
			administratorIDs: []string{"admin-1"},
			wantStatus:       http.StatusUnauthorized,
		},
		{
			name:             "ordinary authenticated user",
			userID:           "user-1",
			administratorIDs: []string{"admin-1"},
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusOK,
		},
		{
			name:             "configured administrator",
			userID:           "admin-1",
			administratorIDs: []string{"admin-1"},
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusOK,
		},
		{
			name:             "nil administrator allowlist",
			userID:           "user-1",
			administratorIDs: nil,
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusOK,
		},
		{
			name:             "empty administrator allowlist",
			userID:           "user-1",
			administratorIDs: []string{},
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusOK,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := newRoomAdministratorRouterForTest(
				t,
				tt.userID,
				tt.administratorIDs,
				nil,
			)

			request := httptest.NewRequest(
				http.MethodGet,
				"/api/v1/rooms",
				nil,
			)

			if tt.authorization != "" {
				request.Header.Set("Authorization", tt.authorization)
			}

			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf(
					"status = %d, want %d; body: %s",
					response.Code,
					tt.wantStatus,
					response.Body.String(),
				)
			}
		})
	}
}

func TestNonAdministratorCanStillUseAuthenticatedWebSocketRoute(
	t *testing.T,
) {
	websocketHandler := http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			identity, ok := application.IdentityFromContext(r.Context())
			if !ok || identity.UserID != "ordinary-user" {
				http.Error(
					w,
					"authenticated identity missing",
					http.StatusInternalServerError,
				)
				return
			}

			w.WriteHeader(http.StatusNoContent)
		},
	)

	router := newRoomAdministratorRouterForTest(
		t,
		"ordinary-user",
		[]string{"global-admin"},
		websocketHandler,
	)

	request := httptest.NewRequest(http.MethodGet, "/ws", nil)
	request.Header.Set("Authorization", "Bearer valid-token")

	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf(
			"WebSocket handler status = %d, want %d",
			response.Code,
			http.StatusNoContent,
		)
	}
}

func TestRoomCreationRequiresGlobalAdministrator(t *testing.T) {
	tests := []struct {
		name             string
		userID           string
		administratorIDs []string
		authorization    string
		wantStatus       int
	}{
		{
			name:             "unauthenticated request",
			userID:           "admin-1",
			administratorIDs: []string{"admin-1"},
			wantStatus:       http.StatusUnauthorized,
		},
		{
			name:             "ordinary authenticated user",
			userID:           "user-1",
			administratorIDs: []string{"admin-1"},
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusForbidden,
		},
		{
			name:             "configured administrator",
			userID:           "admin-1",
			administratorIDs: []string{"admin-1"},
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusCreated,
		},
		{
			name:             "nil administrator allowlist",
			userID:           "user-1",
			administratorIDs: nil,
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusForbidden,
		},
		{
			name:             "empty administrator allowlist",
			userID:           "user-1",
			administratorIDs: []string{},
			authorization:    "Bearer valid-token",
			wantStatus:       http.StatusForbidden,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := newRoomAdministratorRouterForTest(
				t,
				tt.userID,
				tt.administratorIDs,
				nil,
			)

			request := httptest.NewRequest(
				http.MethodPost,
				"/api/v1/rooms",
				strings.NewReader(
					`{"name":"Sala de teste","description":"Teste de autorização"}`,
				),
			)

			request.Header.Set("Content-Type", "application/json")

			if tt.authorization != "" {
				request.Header.Set("Authorization", tt.authorization)
			}

			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf(
					"status = %d, want %d; body: %s",
					response.Code,
					tt.wantStatus,
					response.Body.String(),
				)
			}
		})
	}
}
