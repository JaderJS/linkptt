package httpserver

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/JaderJS/linkptt/internal/server/application"
)

func TestRequireAdministrator(t *testing.T) {
	adminMiddleware := RequireAdministrator(
		[]string{"admin-user-1", "admin-user-2"},
	)

	next := http.HandlerFunc(func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		w.WriteHeader(http.StatusNoContent)
	})

	handler := adminMiddleware(next)

	tests := []struct {
		name       string
		userID     string
		wantStatus int
	}{
		{
			name:       "configured administrator",
			userID:     "admin-user-1",
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "another administrator",
			userID:     "admin-user-2",
			wantStatus: http.StatusNoContent,
		},
		{
			name:       "ordinary user",
			userID:     "regular-user",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "missing identity",
			userID:     "",
			wantStatus: http.StatusUnauthorized,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(
				http.MethodGet,
				"/api/v1/rooms",
				nil,
			)

			if tt.userID != "" {
				ctx := application.WithIdentity(
					context.Background(),
					application.Identity{
						UserID: tt.userID,
					},
				)

				request = request.WithContext(ctx)
			}

			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf(
					"status = %d, want %d",
					response.Code,
					tt.wantStatus,
				)
			}
		})
	}
}

func TestRequireAdministratorEmptyAllowlistDeniesAccess(
	t *testing.T,
) {
	handler := RequireAdministrator(
		[]string{},
	)(http.HandlerFunc(func(
		w http.ResponseWriter,
		r *http.Request,
	) {
		w.WriteHeader(http.StatusNoContent)
	}))

	ctx := application.WithIdentity(
		context.Background(),
		application.Identity{
			UserID: "admin-user-1",
		},
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/rooms",
		nil,
	).WithContext(ctx)

	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusForbidden,
		)
	}
}
