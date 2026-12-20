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

type setRoomPasswordExecutorFunc func(
	context.Context,
	application.SetRoomPasswordCommand,
) (application.SetRoomPasswordResult, error)

func (f setRoomPasswordExecutorFunc) Execute(
	ctx context.Context,
	command application.SetRoomPasswordCommand,
) (application.SetRoomPasswordResult, error) {
	return f(ctx, command)
}

func newRoomPasswordHandlerTest(
	t *testing.T,
	executor SetRoomPasswordExecutor,
) http.Handler {
	t.Helper()

	handler, err := NewRoomPasswordHandler(executor)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	return mux
}

func TestNewRoomPasswordHandlerRejectsMissingDependency(t *testing.T) {
	_, err := NewRoomPasswordHandler(nil)

	if !errors.Is(err, application.ErrMissingDependency) {
		t.Fatalf("error = %v, want ErrMissingDependency", err)
	}
}

func TestRoomPasswordHandlerSet(t *testing.T) {
	var received application.SetRoomPasswordCommand

	updatedAt := time.Date(
		2026, time.December, 20,
		12, 0, 0, 0,
		time.UTC,
	)

	handler := newRoomPasswordHandlerTest(
		t,
		setRoomPasswordExecutorFunc(
			func(
				_ context.Context,
				command application.SetRoomPasswordCommand,
			) (application.SetRoomPasswordResult, error) {
				received = command

				return application.SetRoomPasswordResult{
					RoomID:    command.RoomID,
					UpdatedAt: updatedAt,
				}, nil
			},
		),
	)

	request := httptest.NewRequest(
		http.MethodPut,
		"/api/v1/rooms/room-001/password",
		strings.NewReader(`{"password":"  minha senha  "}`),
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf(
			"status = %d, want %d; body = %s",
			response.Code,
			http.StatusOK,
			response.Body.String(),
		)
	}

	if received.RoomID != "room-001" {
		t.Fatalf("room ID = %q, want room-001", received.RoomID)
	}

	if received.Password != "  minha senha  " {
		t.Fatalf("password was modified: %q", received.Password)
	}

	var result setRoomPasswordResponse

	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	if result.RoomID != "room-001" {
		t.Fatalf("response room ID = %q", result.RoomID)
	}

	if !result.UpdatedAt.Equal(updatedAt) {
		t.Fatalf("updated_at = %v, want %v", result.UpdatedAt, updatedAt)
	}

	if strings.Contains(response.Body.String(), "minha senha") {
		t.Fatal("response must never contain the password")
	}
}

func TestRoomPasswordHandlerRejectsInvalidJSON(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ""},
		{name: "malformed JSON", body: `{"password":`},
		{name: "unknown field", body: `{"password":"secret","other":true}`},
		{name: "multiple JSON values", body: `{"password":"secret"} {}`},
		{name: "invalid field type", body: `{"password":123}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0

			handler := newRoomPasswordHandlerTest(
				t,
				setRoomPasswordExecutorFunc(
					func(
						context.Context,
						application.SetRoomPasswordCommand,
					) (application.SetRoomPasswordResult, error) {
						calls++
						return application.SetRoomPasswordResult{}, nil
					},
				),
			)

			request := httptest.NewRequest(
				http.MethodPut,
				"/api/v1/rooms/room-001/password",
				strings.NewReader(tt.body),
			)

			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf(
					"status = %d, want %d",
					response.Code,
					http.StatusBadRequest,
				)
			}

			if calls != 0 {
				t.Fatal("invalid request must not execute use case")
			}
		})
	}
}

func TestRoomPasswordHandlerMapsErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "room not found",
			err:        application.ErrRoomNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   "room_not_found",
		},
		{
			name:       "room not joinable",
			err:        application.ErrRoomNotJoinable,
			wantStatus: http.StatusConflict,
			wantCode:   "room_not_joinable",
		},
		{
			name:       "invalid command",
			err:        application.ErrInvalidCommand,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name:       "unexpected error",
			err:        errors.New("database unavailable"),
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal_error",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := newRoomPasswordHandlerTest(
				t,
				setRoomPasswordExecutorFunc(
					func(
						context.Context,
						application.SetRoomPasswordCommand,
					) (application.SetRoomPasswordResult, error) {
						return application.SetRoomPasswordResult{}, tt.err
					},
				),
			)

			request := httptest.NewRequest(
				http.MethodPut,
				"/api/v1/rooms/room-001/password",
				strings.NewReader(`{"password":"secret"}`),
			)

			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			if response.Code != tt.wantStatus {
				t.Fatalf(
					"status = %d, want %d; body = %s",
					response.Code,
					tt.wantStatus,
					response.Body.String(),
				)
			}

			var result errorResponse

			if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
				t.Fatal(err)
			}

			if result.Error != tt.wantCode {
				t.Fatalf("error = %q, want %q", result.Error, tt.wantCode)
			}
		})
	}
}
