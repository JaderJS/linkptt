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
	"github.com/JaderJS/linkptt/internal/server/domain"
)

type joinRoomMembershipExecutorFunc func(
	context.Context,
	application.JoinRoomWithPasswordCommand,
) (application.JoinRoomWithPasswordResult, error)

func (f joinRoomMembershipExecutorFunc) Execute(
	ctx context.Context,
	command application.JoinRoomWithPasswordCommand,
) (application.JoinRoomWithPasswordResult, error) {
	return f(ctx, command)
}

type listMyRoomMembershipsExecutorFunc func(
	context.Context,
) ([]domain.RoomMembership, error)

func (f listMyRoomMembershipsExecutorFunc) Execute(
	ctx context.Context,
) ([]domain.RoomMembership, error) {
	return f(ctx)
}

func newRoomMembershipHandlerTest(
	t *testing.T,
	join JoinRoomWithPasswordExecutor,
	list ListMyRoomMembershipsExecutor,
) http.Handler {
	t.Helper()

	handler, err := NewRoomMembershipHandler(join, list)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	return mux
}

func TestNewRoomMembershipHandlerRejectsMissingDependencies(t *testing.T) {
	join := joinRoomMembershipExecutorFunc(
		func(
			context.Context,
			application.JoinRoomWithPasswordCommand,
		) (application.JoinRoomWithPasswordResult, error) {
			return application.JoinRoomWithPasswordResult{}, nil
		},
	)

	list := listMyRoomMembershipsExecutorFunc(
		func(context.Context) ([]domain.RoomMembership, error) {
			return nil, nil
		},
	)

	if _, err := NewRoomMembershipHandler(nil, list); !errors.Is(
		err,
		application.ErrMissingDependency,
	) {
		t.Fatalf("missing join error = %v", err)
	}

	if _, err := NewRoomMembershipHandler(join, nil); !errors.Is(
		err,
		application.ErrMissingDependency,
	) {
		t.Fatalf("missing list error = %v", err)
	}
}

func TestRoomMembershipHandlerJoin(t *testing.T) {
	joinedAt := time.Date(
		2026, time.December, 20,
		10, 0, 0, 0,
		time.UTC,
	)

	var received application.JoinRoomWithPasswordCommand

	join := joinRoomMembershipExecutorFunc(
		func(
			_ context.Context,
			command application.JoinRoomWithPasswordCommand,
		) (application.JoinRoomWithPasswordResult, error) {
			received = command

			membership, err := domain.NewRoomMembership(
				command.RoomID,
				"user-001",
				"session-001",
				joinedAt,
			)
			if err != nil {
				t.Fatal(err)
			}

			return application.JoinRoomWithPasswordResult{
				Membership: membership,
				Created:    true,
			}, nil
		},
	)

	list := listMyRoomMembershipsExecutorFunc(
		func(context.Context) ([]domain.RoomMembership, error) {
			return nil, nil
		},
	)

	handler := newRoomMembershipHandlerTest(t, join, list)

	ctx := application.WithIdentity(
		context.Background(),
		application.Identity{
			UserID:    "user-001",
			SessionID: "session-001",
		},
	)

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/rooms/room-001/join",
		strings.NewReader(`{"password":"  minha senha  "}`),
	).WithContext(ctx)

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

	if received.RoomID != "room-001" {
		t.Fatalf("room ID = %q", received.RoomID)
	}

	if received.Password != "  minha senha  " {
		t.Fatalf("password was modified: %q", received.Password)
	}

	var result joinRoomMembershipResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	if result.RoomID != "room-001" || !result.Created {
		t.Fatalf("unexpected response: %+v", result)
	}

	if !result.JoinedAt.Equal(joinedAt) {
		t.Fatalf("joined_at = %v, want %v", result.JoinedAt, joinedAt)
	}
}

func TestRoomMembershipHandlerJoinAllowsEmptyBody(t *testing.T) {
	calls := 0

	join := joinRoomMembershipExecutorFunc(
		func(
			_ context.Context,
			command application.JoinRoomWithPasswordCommand,
		) (application.JoinRoomWithPasswordResult, error) {
			calls++

			if command.Password != "" {
				t.Fatalf("password = %q, want empty", command.Password)
			}

			membership, err := domain.NewRoomMembership(
				command.RoomID,
				"user-001",
				"session-001",
				time.Now().UTC(),
			)
			if err != nil {
				t.Fatal(err)
			}

			return application.JoinRoomWithPasswordResult{
				Membership: membership,
				Created:    true,
			}, nil
		},
	)

	handler := newRoomMembershipHandlerTest(
		t,
		join,
		listMyRoomMembershipsExecutorFunc(
			func(context.Context) ([]domain.RoomMembership, error) {
				return nil, nil
			},
		),
	)

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/rooms/room-001/join",
		nil,
	).WithContext(application.WithIdentity(
		context.Background(),
		application.Identity{
			UserID:    "user-001",
			SessionID: "session-001",
		},
	))

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}

	if calls != 1 {
		t.Fatalf("join calls = %d, want 1", calls)
	}
}

func TestRoomMembershipHandlerJoinMapsErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "invalid password",
			err:        application.ErrInvalidRoomPassword,
			wantStatus: http.StatusForbidden,
			wantCode:   "invalid_room_password",
		},
		{
			name:       "kicked membership",
			err:        application.ErrRoomMembershipKicked,
			wantStatus: http.StatusForbidden,
			wantCode:   "room_membership_kicked",
		},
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
			name:       "session required",
			err:        application.ErrRoomMembershipSessionRequired,
			wantStatus: http.StatusForbidden,
			wantCode:   "session_required",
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
			handler := newRoomMembershipHandlerTest(
				t,
				joinRoomMembershipExecutorFunc(
					func(
						context.Context,
						application.JoinRoomWithPasswordCommand,
					) (application.JoinRoomWithPasswordResult, error) {
						return application.JoinRoomWithPasswordResult{}, tt.err
					},
				),
				listMyRoomMembershipsExecutorFunc(
					func(context.Context) ([]domain.RoomMembership, error) {
						return nil, nil
					},
				),
			)

			request := httptest.NewRequest(
				http.MethodPost,
				"/api/v1/rooms/room-001/join",
				nil,
			).WithContext(application.WithIdentity(
				context.Background(),
				application.Identity{
					UserID:    "user-001",
					SessionID: "session-001",
				},
			))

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

func TestRoomMembershipHandlerList(t *testing.T) {
	joinedAt := time.Date(
		2026, time.December, 20,
		10, 0, 0, 0,
		time.UTC,
	)

	membership, err := domain.NewRoomMembership(
		"room-001",
		"user-001",
		"session-001",
		joinedAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	handler := newRoomMembershipHandlerTest(
		t,
		joinRoomMembershipExecutorFunc(
			func(
				context.Context,
				application.JoinRoomWithPasswordCommand,
			) (application.JoinRoomWithPasswordResult, error) {
				return application.JoinRoomWithPasswordResult{}, nil
			},
		),
		listMyRoomMembershipsExecutorFunc(
			func(context.Context) ([]domain.RoomMembership, error) {
				return []domain.RoomMembership{membership}, nil
			},
		),
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/me/room-memberships",
		nil,
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf(
			"status = %d, body = %s",
			response.Code,
			response.Body.String(),
		)
	}

	var result []roomMembershipResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	if len(result) != 1 || result[0].RoomID != "room-001" {
		t.Fatalf("unexpected result: %+v", result)
	}

	if !result[0].JoinedAt.Equal(joinedAt) {
		t.Fatalf("joined_at = %v, want %v", result[0].JoinedAt, joinedAt)
	}
}

func TestRoomMembershipHandlerListReturnsEmptyArray(t *testing.T) {
	handler := newRoomMembershipHandlerTest(
		t,
		joinRoomMembershipExecutorFunc(
			func(
				context.Context,
				application.JoinRoomWithPasswordCommand,
			) (application.JoinRoomWithPasswordResult, error) {
				return application.JoinRoomWithPasswordResult{}, nil
			},
		),
		listMyRoomMembershipsExecutorFunc(
			func(context.Context) ([]domain.RoomMembership, error) {
				return nil, nil
			},
		),
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(
		response,
		httptest.NewRequest(
			http.MethodGet,
			"/api/v1/me/room-memberships",
			nil,
		),
	)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d", response.Code)
	}

	var result []roomMembershipResponse
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	if result == nil || len(result) != 0 {
		t.Fatalf("expected empty array, got %#v", result)
	}
}
