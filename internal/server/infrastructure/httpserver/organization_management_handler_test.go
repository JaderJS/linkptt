package httpserver

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

// Cada tipo implementa uma interface diferente.
// Go não permite sobrecarregar métodos Execute.

type addMemberExecutorSpy func(
	context.Context,
	application.AddOrganizationMemberCommand,
) error

func (s addMemberExecutorSpy) Execute(
	ctx context.Context,
	command application.AddOrganizationMemberCommand,
) error {
	return s(ctx, command)
}

type changeMemberRoleExecutorSpy func(
	context.Context,
	application.ChangeOrganizationMemberRoleCommand,
) error

func (s changeMemberRoleExecutorSpy) Execute(
	ctx context.Context,
	command application.ChangeOrganizationMemberRoleCommand,
) error {
	return s(ctx, command)
}

type setMemberStatusExecutorSpy func(
	context.Context,
	application.SetOrganizationMemberStatusCommand,
) error

func (s setMemberStatusExecutorSpy) Execute(
	ctx context.Context,
	command application.SetOrganizationMemberStatusCommand,
) error {
	return s(ctx, command)
}

type removeMemberExecutorSpy func(
	context.Context,
	application.RemoveOrganizationMemberCommand,
) error

func (s removeMemberExecutorSpy) Execute(
	ctx context.Context,
	command application.RemoveOrganizationMemberCommand,
) error {
	return s(ctx, command)
}

type transferOwnershipExecutorSpy func(
	context.Context,
	application.TransferOrganizationOwnershipCommand,
) error

func (s transferOwnershipExecutorSpy) Execute(
	ctx context.Context,
	command application.TransferOrganizationOwnershipCommand,
) error {
	return s(ctx, command)
}

type suspendOrganizationExecutorSpy func(
	context.Context,
	application.SuspendOrganizationCommand,
) error

func (s suspendOrganizationExecutorSpy) Execute(
	ctx context.Context,
	command application.SuspendOrganizationCommand,
) error {
	return s(ctx, command)
}

type reactivateOrganizationExecutorSpy func(
	context.Context,
	application.ReactivateOrganizationCommand,
) error

func (s reactivateOrganizationExecutorSpy) Execute(
	ctx context.Context,
	command application.ReactivateOrganizationCommand,
) error {
	return s(ctx, command)
}

func newNoopOrganizationManagementHandler() *OrganizationManagementHandler {
	return NewOrganizationManagementHandler(
		addMemberExecutorSpy(func(context.Context, application.AddOrganizationMemberCommand) error {
			return nil
		}),
		changeMemberRoleExecutorSpy(func(context.Context, application.ChangeOrganizationMemberRoleCommand) error {
			return nil
		}),
		setMemberStatusExecutorSpy(func(context.Context, application.SetOrganizationMemberStatusCommand) error {
			return nil
		}),
		removeMemberExecutorSpy(func(context.Context, application.RemoveOrganizationMemberCommand) error {
			return nil
		}),
		transferOwnershipExecutorSpy(func(context.Context, application.TransferOrganizationOwnershipCommand) error {
			return nil
		}),
		suspendOrganizationExecutorSpy(func(context.Context, application.SuspendOrganizationCommand) error {
			return nil
		}),
		reactivateOrganizationExecutorSpy(func(context.Context, application.ReactivateOrganizationCommand) error {
			return nil
		}),
	)
}

func TestOrganizationManagementHandlerRoutesAndCommands(t *testing.T) {
	var (
		addCommand        application.AddOrganizationMemberCommand
		changeRoleCommand application.ChangeOrganizationMemberRoleCommand
		setStatusCommand  application.SetOrganizationMemberStatusCommand
		removeCommand     application.RemoveOrganizationMemberCommand
		transferCommand   application.TransferOrganizationOwnershipCommand
		suspendCommand    application.SuspendOrganizationCommand
		reactivateCommand application.ReactivateOrganizationCommand
	)

	handler := NewOrganizationManagementHandler(
		addMemberExecutorSpy(func(
			_ context.Context,
			command application.AddOrganizationMemberCommand,
		) error {
			addCommand = command
			return nil
		}),
		changeMemberRoleExecutorSpy(func(
			_ context.Context,
			command application.ChangeOrganizationMemberRoleCommand,
		) error {
			changeRoleCommand = command
			return nil
		}),
		setMemberStatusExecutorSpy(func(
			_ context.Context,
			command application.SetOrganizationMemberStatusCommand,
		) error {
			setStatusCommand = command
			return nil
		}),
		removeMemberExecutorSpy(func(
			_ context.Context,
			command application.RemoveOrganizationMemberCommand,
		) error {
			removeCommand = command
			return nil
		}),
		transferOwnershipExecutorSpy(func(
			_ context.Context,
			command application.TransferOrganizationOwnershipCommand,
		) error {
			transferCommand = command
			return nil
		}),
		suspendOrganizationExecutorSpy(func(
			_ context.Context,
			command application.SuspendOrganizationCommand,
		) error {
			suspendCommand = command
			return nil
		}),
		reactivateOrganizationExecutorSpy(func(
			_ context.Context,
			command application.ReactivateOrganizationCommand,
		) error {
			reactivateCommand = command
			return nil
		}),
	)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	tests := []struct {
		name   string
		method string
		path   string
		body   string
		verify func(*testing.T)
	}{
		{
			name:   "add_member",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/members",
			body:   `{"user_id":"user-456","role":"operator"}`,
			verify: func(t *testing.T) {
				want := application.AddOrganizationMemberCommand{
					OrganizationID: "org-123",
					UserID:         "user-456",
					Role:           domain.OrganizationRole("operator"),
				}
				if addCommand != want {
					t.Fatalf("got %+v, want %+v", addCommand, want)
				}
			},
		},
		{
			name:   "change_member_role",
			method: http.MethodPatch,
			path:   "/api/v1/organizations/org-123/members/user-456/role",
			body:   `{"role":"viewer"}`,
			verify: func(t *testing.T) {
				want := application.ChangeOrganizationMemberRoleCommand{
					OrganizationID: "org-123",
					UserID:         "user-456",
					Role:           domain.OrganizationRole("viewer"),
				}
				if changeRoleCommand != want {
					t.Fatalf("got %+v, want %+v", changeRoleCommand, want)
				}
			},
		},
		{
			name:   "set_member_status",
			method: http.MethodPatch,
			path:   "/api/v1/organizations/org-123/members/user-456/status",
			body:   `{"status":"suspended"}`,
			verify: func(t *testing.T) {
				want := application.SetOrganizationMemberStatusCommand{
					OrganizationID: "org-123",
					UserID:         "user-456",
					Status:         domain.OrganizationMemberStatus("suspended"),
				}
				if setStatusCommand != want {
					t.Fatalf("got %+v, want %+v", setStatusCommand, want)
				}
			},
		},
		{
			name:   "remove_member",
			method: http.MethodDelete,
			path:   "/api/v1/organizations/org-123/members/user-456",
			verify: func(t *testing.T) {
				want := application.RemoveOrganizationMemberCommand{
					OrganizationID: "org-123",
					UserID:         "user-456",
				}
				if removeCommand != want {
					t.Fatalf("got %+v, want %+v", removeCommand, want)
				}
			},
		},
		{
			name:   "transfer_ownership",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/transfer-ownership",
			body:   `{"new_owner_user_id":"user-789"}`,
			verify: func(t *testing.T) {
				want := application.TransferOrganizationOwnershipCommand{
					OrganizationID: "org-123",
					NewOwnerUserID: "user-789",
				}
				if transferCommand != want {
					t.Fatalf("got %+v, want %+v", transferCommand, want)
				}
			},
		},
		{
			name:   "suspend_organization",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/suspend",
			verify: func(t *testing.T) {
				want := application.SuspendOrganizationCommand{
					OrganizationID: "org-123",
				}
				if suspendCommand != want {
					t.Fatalf("got %+v, want %+v", suspendCommand, want)
				}
			},
		},
		{
			name:   "reactivate_organization",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/reactivate",
			verify: func(t *testing.T) {
				want := application.ReactivateOrganizationCommand{
					OrganizationID: "org-123",
				}
				if reactivateCommand != want {
					t.Fatalf("got %+v, want %+v", reactivateCommand, want)
				}
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(
				test.method,
				test.path,
				strings.NewReader(test.body),
			)
			response := httptest.NewRecorder()

			mux.ServeHTTP(response, request)

			if response.Code != http.StatusNoContent {
				t.Fatalf(
					"got status %d, want %d; body: %s",
					response.Code,
					http.StatusNoContent,
					response.Body.String(),
				)
			}

			test.verify(t)
		})
	}
}

func TestOrganizationManagementHandlerRejectsInvalidJSON(t *testing.T) {
	called := false

	handler := NewOrganizationManagementHandler(
		addMemberExecutorSpy(func(
			context.Context,
			application.AddOrganizationMemberCommand,
		) error {
			called = true
			return nil
		}),
		newNoopOrganizationManagementHandler().changeMemberRole,
		newNoopOrganizationManagementHandler().setMemberStatus,
		newNoopOrganizationManagementHandler().removeMember,
		newNoopOrganizationManagementHandler().transferOwnership,
		newNoopOrganizationManagementHandler().suspend,
		newNoopOrganizationManagementHandler().reactivate,
	)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	tests := []struct {
		name string
		body string
	}{
		{name: "empty_body", body: ""},
		{name: "malformed_json", body: `{`},
		{name: "unknown_field", body: `{"user_id":"user-456","role":"operator","extra":true}`},
		{name: "multiple_json_values", body: `{"user_id":"user-456","role":"operator"}{}`},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			called = false

			request := httptest.NewRequest(
				http.MethodPost,
				"/api/v1/organizations/org-123/members",
				strings.NewReader(test.body),
			)
			response := httptest.NewRecorder()

			mux.ServeHTTP(response, request)

			if response.Code != http.StatusBadRequest {
				t.Fatalf("got status %d, want %d", response.Code, http.StatusBadRequest)
			}

			if called {
				t.Fatal("use case was executed with invalid JSON")
			}
		})
	}
}

func TestOrganizationManagementHandlerMapsExecutionError(t *testing.T) {
	handler := NewOrganizationManagementHandler(
		addMemberExecutorSpy(func(
			context.Context,
			application.AddOrganizationMemberCommand,
		) error {
			return errors.New("database failure")
		}),
		newNoopOrganizationManagementHandler().changeMemberRole,
		newNoopOrganizationManagementHandler().setMemberStatus,
		newNoopOrganizationManagementHandler().removeMember,
		newNoopOrganizationManagementHandler().transferOwnership,
		newNoopOrganizationManagementHandler().suspend,
		newNoopOrganizationManagementHandler().reactivate,
	)

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/organizations/org-123/members",
		strings.NewReader(`{"user_id":"user-456","role":"operator"}`),
	)
	response := httptest.NewRecorder()

	mux.ServeHTTP(response, request)

	if response.Code != http.StatusInternalServerError {
		t.Fatalf(
			"got status %d, want %d",
			response.Code,
			http.StatusInternalServerError,
		)
	}
}

func TestNewOrganizationManagementHandlerRejectsMissingDependencies(t *testing.T) {
	noop := newNoopOrganizationManagementHandler()

	tests := []struct {
		name        string
		constructor func()
	}{
		{
			name: "missing_add_member",
			constructor: func() {
				NewOrganizationManagementHandler(
					nil,
					noop.changeMemberRole,
					noop.setMemberStatus,
					noop.removeMember,
					noop.transferOwnership,
					noop.suspend,
					noop.reactivate,
				)
			},
		},
		{
			name: "missing_change_role",
			constructor: func() {
				NewOrganizationManagementHandler(
					noop.addMember,
					nil,
					noop.setMemberStatus,
					noop.removeMember,
					noop.transferOwnership,
					noop.suspend,
					noop.reactivate,
				)
			},
		},
		{
			name: "missing_member_status",
			constructor: func() {
				NewOrganizationManagementHandler(
					noop.addMember,
					noop.changeMemberRole,
					nil,
					noop.removeMember,
					noop.transferOwnership,
					noop.suspend,
					noop.reactivate,
				)
			},
		},
		{
			name: "missing_remove_member",
			constructor: func() {
				NewOrganizationManagementHandler(
					noop.addMember,
					noop.changeMemberRole,
					noop.setMemberStatus,
					nil,
					noop.transferOwnership,
					noop.suspend,
					noop.reactivate,
				)
			},
		},
		{
			name: "missing_transfer_ownership",
			constructor: func() {
				NewOrganizationManagementHandler(
					noop.addMember,
					noop.changeMemberRole,
					noop.setMemberStatus,
					noop.removeMember,
					nil,
					noop.suspend,
					noop.reactivate,
				)
			},
		},
		{
			name: "missing_suspend",
			constructor: func() {
				NewOrganizationManagementHandler(
					noop.addMember,
					noop.changeMemberRole,
					noop.setMemberStatus,
					noop.removeMember,
					noop.transferOwnership,
					nil,
					noop.reactivate,
				)
			},
		},
		{
			name: "missing_reactivate",
			constructor: func() {
				NewOrganizationManagementHandler(
					noop.addMember,
					noop.changeMemberRole,
					noop.setMemberStatus,
					noop.removeMember,
					noop.transferOwnership,
					noop.suspend,
					nil,
				)
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("expected constructor to panic")
				}
			}()

			test.constructor()
		})
	}
}

func TestAuthenticatedRouterProtectsOrganizationManagementRoutes(t *testing.T) {
	managementHandler := newNoopOrganizationManagementHandler()

	router, err := NewAuthenticatedRouterWithWebSocketAndOrganizationManagement(
		nil,
		nil,
		fakeAccessTokenVerifier{},
		nil,
		managementHandler,
	)
	if err != nil {
		t.Fatalf("create authenticated router: %v", err)
	}

	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{
			name:   "add_member",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/members",
			body:   `{"user_id":"user-456","role":"operator"}`,
		},
		{
			name:   "change_member_role",
			method: http.MethodPatch,
			path:   "/api/v1/organizations/org-123/members/user-456/role",
			body:   `{"role":"viewer"}`,
		},
		{
			name:   "set_member_status",
			method: http.MethodPatch,
			path:   "/api/v1/organizations/org-123/members/user-456/status",
			body:   `{"status":"suspended"}`,
		},
		{
			name:   "remove_member",
			method: http.MethodDelete,
			path:   "/api/v1/organizations/org-123/members/user-456",
		},
		{
			name:   "transfer_ownership",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/transfer-ownership",
			body:   `{"new_owner_user_id":"user-789"}`,
		},
		{
			name:   "suspend_organization",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/suspend",
		},
		{
			name:   "reactivate_organization",
			method: http.MethodPost,
			path:   "/api/v1/organizations/org-123/reactivate",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := httptest.NewRequest(
				test.method,
				test.path,
				strings.NewReader(test.body),
			)

			response := httptest.NewRecorder()

			router.ServeHTTP(response, request)

			if response.Code != http.StatusUnauthorized {
				t.Fatalf(
					"unauthenticated request returned status %d, want %d; body: %s",
					response.Code,
					http.StatusUnauthorized,
					response.Body.String(),
				)
			}
		})
	}
}

func TestAuthenticatedRouterPropagatesIdentityToOrganizationManagement(
	t *testing.T,
) {
	principal := &authn.Principal{
		Subject:  "user-123",
		ClientID: "dashboard-client",
	}

	var (
		called        bool
		identityFound bool
		gotIdentity   application.Identity
		gotCommand    application.AddOrganizationMemberCommand
	)

	noOp := newNoopOrganizationManagementHandler()

	managementHandler := NewOrganizationManagementHandler(
		addMemberExecutorSpy(func(
			ctx context.Context,
			command application.AddOrganizationMemberCommand,
		) error {
			called = true
			gotCommand = command

			identity, ok := application.IdentityFromContext(ctx)
			identityFound = ok

			if ok {
				gotIdentity = identity
			}

			return nil
		}),
		noOp.changeMemberRole,
		noOp.setMemberStatus,
		noOp.removeMember,
		noOp.transferOwnership,
		noOp.suspend,
		noOp.reactivate,
	)

	router, err := NewAuthenticatedRouterWithWebSocketAndOrganizationManagement(
		nil,
		nil,
		fakeAccessTokenVerifier{
			principal: principal,
		},
		nil,
		managementHandler,
	)
	if err != nil {
		t.Fatalf("create authenticated router: %v", err)
	}

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/organizations/org-123/members",
		strings.NewReader(`{"user_id":"user-456","role":"operator"}`),
	)
	request.Header.Set("Authorization", "Bearer valid-token")

	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf(
			"unexpected status: got %d, want %d; body: %s",
			response.Code,
			http.StatusNoContent,
			response.Body.String(),
		)
	}

	if !called {
		t.Fatal("add member use case was not executed")
	}

	if !identityFound {
		t.Fatal("authenticated identity was not propagated to application context")
	}

	if gotIdentity.UserID != principal.Subject {
		t.Fatalf(
			"unexpected identity: got UserID %q, want %q",
			gotIdentity.UserID,
			principal.Subject,
		)
	}

	wantCommand := application.AddOrganizationMemberCommand{
		OrganizationID: "org-123",
		UserID:         "user-456",
		Role:           domain.OrganizationRole("operator"),
	}

	if gotCommand != wantCommand {
		t.Fatalf(
			"unexpected command: got %+v, want %+v",
			gotCommand,
			wantCommand,
		)
	}
}
