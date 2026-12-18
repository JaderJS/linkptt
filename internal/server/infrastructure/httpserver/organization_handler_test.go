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
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

type createOrganizationExecutorFunc func(
	ctx context.Context,
	command application.CreateOrganizationCommand,
) (application.CreateOrganizationResult, error)

func (f createOrganizationExecutorFunc) Execute(
	ctx context.Context,
	command application.CreateOrganizationCommand,
) (application.CreateOrganizationResult, error) {
	return f(ctx, command)
}

type listMyOrganizationsExecutorFunc func(
	ctx context.Context,
) ([]*domain.Organization, error)

func (f listMyOrganizationsExecutorFunc) Execute(
	ctx context.Context,
) ([]*domain.Organization, error) {
	return f(ctx)
}

type getOrganizationExecutorFunc func(
	ctx context.Context,
	command application.GetOrganizationCommand,
) (*domain.Organization, error)

func (f getOrganizationExecutorFunc) Execute(
	ctx context.Context,
	command application.GetOrganizationCommand,
) (*domain.Organization, error) {
	return f(ctx, command)
}

func newOrganizationTestDomain(
	t *testing.T,
) *domain.Organization {
	t.Helper()

	createdAt := time.Date(
		2026,
		time.December,
		14,
		10,
		0,
		0,
		0,
		time.UTC,
	)

	organization, err := domain.NewOrganization(
		"org-001",
		"Operations",
		"user-001",
		createdAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := organization.AddMember(
		"user-002",
		domain.OrganizationRoleViewer,
		createdAt.Add(time.Minute),
	); err != nil {
		t.Fatal(err)
	}

	return organization
}

func newOrganizationTestHandler(
	t *testing.T,
	create CreateOrganizationExecutor,
	list ListMyOrganizationsExecutor,
	get GetOrganizationExecutor,
) http.Handler {
	t.Helper()

	if create == nil {
		create = createOrganizationExecutorFunc(
			func(
				context.Context,
				application.CreateOrganizationCommand,
			) (application.CreateOrganizationResult, error) {
				return application.CreateOrganizationResult{},
					errors.New("unexpected create execution")
			},
		)
	}

	if list == nil {
		list = listMyOrganizationsExecutorFunc(
			func(context.Context) ([]*domain.Organization, error) {
				return nil, errors.New("unexpected list execution")
			},
		)
	}

	if get == nil {
		get = getOrganizationExecutorFunc(
			func(
				context.Context,
				application.GetOrganizationCommand,
			) (*domain.Organization, error) {
				return nil, errors.New("unexpected get execution")
			},
		)
	}

	handler, err := NewOrganizationHandler(
		create,
		list,
		get,
	)
	if err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	handler.RegisterRoutes(mux)

	return mux
}

func TestNewOrganizationHandlerRejectsMissingDependencies(
	t *testing.T,
) {
	create := createOrganizationExecutorFunc(
		func(
			context.Context,
			application.CreateOrganizationCommand,
		) (application.CreateOrganizationResult, error) {
			return application.CreateOrganizationResult{}, nil
		},
	)

	list := listMyOrganizationsExecutorFunc(
		func(context.Context) ([]*domain.Organization, error) {
			return nil, nil
		},
	)

	get := getOrganizationExecutorFunc(
		func(
			context.Context,
			application.GetOrganizationCommand,
		) (*domain.Organization, error) {
			return nil, nil
		},
	)

	tests := []struct {
		name   string
		create CreateOrganizationExecutor
		list   ListMyOrganizationsExecutor
		get    GetOrganizationExecutor
	}{
		{
			name: "missing create",
			list: list,
			get:  get,
		},
		{
			name:   "missing list",
			create: create,
			get:    get,
		},
		{
			name:   "missing get",
			create: create,
			list:   list,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewOrganizationHandler(
				tt.create,
				tt.list,
				tt.get,
			)

			if !errors.Is(err, application.ErrMissingDependency) {
				t.Fatalf(
					"error = %v, want %v",
					err,
					application.ErrMissingDependency,
				)
			}
		})
	}
}

func TestOrganizationHandlerCreate(t *testing.T) {
	var received application.CreateOrganizationCommand
	calls := 0

	create := createOrganizationExecutorFunc(
		func(
			_ context.Context,
			command application.CreateOrganizationCommand,
		) (application.CreateOrganizationResult, error) {
			calls++
			received = command

			return application.CreateOrganizationResult{
				OrganizationID: "org-001",
			}, nil
		},
	)

	handler := newOrganizationTestHandler(
		t,
		create,
		nil,
		nil,
	)

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/organizations",
		strings.NewReader(`{"name":"  Operations  "}`),
	)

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

	if calls != 1 {
		t.Fatalf("create calls = %d, want 1", calls)
	}

	if received.Name != "  Operations  " {
		t.Fatalf(
			"command name = %q, want original request name",
			received.Name,
		)
	}

	if got := response.Header().Get("Location"); got !=
		"/api/v1/organizations/org-001" {
		t.Fatalf("Location = %q", got)
	}

	var result createOrganizationResponse

	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	if result.ID != "org-001" {
		t.Fatalf("ID = %q, want org-001", result.ID)
	}

	if result.Name != "Operations" {
		t.Fatalf("Name = %q, want Operations", result.Name)
	}

	if result.Status != string(domain.OrganizationStatusActive) {
		t.Fatalf("Status = %q, want active", result.Status)
	}
}

func TestOrganizationHandlerCreateRejectsInvalidJSON(
	t *testing.T,
) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "empty body",
			body: "",
		},
		{
			name: "malformed JSON",
			body: `{"name":`,
		},
		{
			name: "unknown field",
			body: `{"name":"Operations","unknown":true}`,
		},
		{
			name: "multiple JSON values",
			body: `{"name":"Operations"} {"name":"Other"}`,
		},
		{
			name: "invalid field type",
			body: `{"name":123}`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0

			create := createOrganizationExecutorFunc(
				func(
					context.Context,
					application.CreateOrganizationCommand,
				) (application.CreateOrganizationResult, error) {
					calls++

					return application.CreateOrganizationResult{
						OrganizationID: "org-001",
					}, nil
				},
			)

			handler := newOrganizationTestHandler(
				t,
				create,
				nil,
				nil,
			)

			request := httptest.NewRequest(
				http.MethodPost,
				"/api/v1/organizations",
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
				t.Fatalf(
					"create calls = %d, want 0",
					calls,
				)
			}
		})
	}
}

func TestOrganizationHandlerCreateMapsApplicationError(
	t *testing.T,
) {
	create := createOrganizationExecutorFunc(
		func(
			context.Context,
			application.CreateOrganizationCommand,
		) (application.CreateOrganizationResult, error) {
			return application.CreateOrganizationResult{},
				application.ErrMissingIdentity
		},
	)

	handler := newOrganizationTestHandler(
		t,
		create,
		nil,
		nil,
	)

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/organizations",
		strings.NewReader(`{"name":"Operations"}`),
	)

	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusUnauthorized {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusUnauthorized,
		)
	}
}

func TestOrganizationHandlerList(t *testing.T) {
	organization := newOrganizationTestDomain(t)

	list := listMyOrganizationsExecutorFunc(
		func(context.Context) ([]*domain.Organization, error) {
			return []*domain.Organization{
				organization,
			}, nil
		},
	)

	handler := newOrganizationTestHandler(
		t,
		nil,
		list,
		nil,
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/organizations",
		nil,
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

	var organizations []organizationResponse

	if err := json.NewDecoder(response.Body).Decode(&organizations); err != nil {
		t.Fatal(err)
	}

	if len(organizations) != 1 {
		t.Fatalf(
			"organizations count = %d, want 1",
			len(organizations),
		)
	}

	result := organizations[0]

	if result.ID != "org-001" {
		t.Fatalf("ID = %q, want org-001", result.ID)
	}

	if result.Name != "Operations" {
		t.Fatalf("Name = %q, want Operations", result.Name)
	}

	if result.OwnerUserID != "user-001" {
		t.Fatalf(
			"OwnerUserID = %q, want user-001",
			result.OwnerUserID,
		)
	}

	if result.Status != "active" {
		t.Fatalf("Status = %q, want active", result.Status)
	}

	if len(result.Members) != 2 {
		t.Fatalf(
			"members count = %d, want 2",
			len(result.Members),
		)
	}

	if result.Members[0].UserID != "user-001" {
		t.Errorf(
			"first member = %q, want user-001",
			result.Members[0].UserID,
		)
	}

	if result.Members[0].Role != "owner" {
		t.Errorf(
			"first member role = %q, want owner",
			result.Members[0].Role,
		)
	}

	if result.Members[1].UserID != "user-002" {
		t.Errorf(
			"second member = %q, want user-002",
			result.Members[1].UserID,
		)
	}

	if result.Members[1].Role != "viewer" {
		t.Errorf(
			"second member role = %q, want viewer",
			result.Members[1].Role,
		)
	}
}

func TestOrganizationHandlerListReturnsEmptyArray(t *testing.T) {
	list := listMyOrganizationsExecutorFunc(
		func(context.Context) ([]*domain.Organization, error) {
			return nil, nil
		},
	)

	handler := newOrganizationTestHandler(
		t,
		nil,
		list,
		nil,
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/organizations",
		nil,
	)

	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusOK,
		)
	}

	var organizations []organizationResponse

	if err := json.NewDecoder(response.Body).Decode(&organizations); err != nil {
		t.Fatal(err)
	}

	if organizations == nil {
		t.Fatal("expected empty JSON array, got nil")
	}

	if len(organizations) != 0 {
		t.Fatalf(
			"organizations count = %d, want 0",
			len(organizations),
		)
	}
}

func TestOrganizationHandlerGet(t *testing.T) {
	organization := newOrganizationTestDomain(t)

	var received application.GetOrganizationCommand

	get := getOrganizationExecutorFunc(
		func(
			_ context.Context,
			command application.GetOrganizationCommand,
		) (*domain.Organization, error) {
			received = command

			return organization, nil
		},
	)

	handler := newOrganizationTestHandler(
		t,
		nil,
		nil,
		get,
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/organizations/org-001",
		nil,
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

	if received.OrganizationID != "org-001" {
		t.Fatalf(
			"OrganizationID = %q, want org-001",
			received.OrganizationID,
		)
	}

	var result organizationResponse

	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}

	if result.ID != "org-001" {
		t.Fatalf("ID = %q, want org-001", result.ID)
	}

	if len(result.Members) != 2 {
		t.Fatalf(
			"members count = %d, want 2",
			len(result.Members),
		)
	}
}

func TestOrganizationHandlerGetMapsErrors(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{
			name:       "member already exists",
			err:        domain.ErrOrganizationMemberAlreadyExists,
			wantStatus: http.StatusConflict,
			wantCode:   "organization_member_already_exists",
		},
		{
			name:       "organization owner protected",
			err:        domain.ErrOrganizationOwnerProtected,
			wantStatus: http.StatusConflict,
			wantCode:   "organization_owner_protected",
		},
		{
			name:       "member suspended",
			err:        domain.ErrOrganizationMemberSuspended,
			wantStatus: http.StatusConflict,
			wantCode:   "organization_member_suspended",
		},
		{
			name:       "organization suspended",
			err:        domain.ErrOrganizationSuspended,
			wantStatus: http.StatusConflict,
			wantCode:   "organization_suspended",
		},
		{
			name:       "invalid user id",
			err:        domain.ErrInvalidUserID,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name:       "not found",
			err:        application.ErrOrganizationNotFound,
			wantStatus: http.StatusNotFound,
			wantCode:   "organization_not_found",
		},
		{
			name:       "forbidden",
			err:        application.ErrOrganizationForbidden,
			wantStatus: http.StatusForbidden,
			wantCode:   "organization_forbidden",
		},
		{
			name:       "missing identity",
			err:        application.ErrMissingIdentity,
			wantStatus: http.StatusUnauthorized,
			wantCode:   "unauthorized",
		},
		{
			name:       "invalid command",
			err:        application.ErrInvalidCommand,
			wantStatus: http.StatusBadRequest,
			wantCode:   "invalid_request",
		},
		{
			name:       "canceled context",
			err:        context.Canceled,
			wantStatus: http.StatusRequestTimeout,
			wantCode:   "request_timeout",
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
			get := getOrganizationExecutorFunc(
				func(
					context.Context,
					application.GetOrganizationCommand,
				) (*domain.Organization, error) {
					return nil, tt.err
				},
			)

			handler := newOrganizationTestHandler(
				t,
				nil,
				nil,
				get,
			)

			request := httptest.NewRequest(
				http.MethodGet,
				"/api/v1/organizations/org-001",
				nil,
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
				t.Fatalf(
					"error = %q, want %q",
					result.Error,
					tt.wantCode,
				)
			}
		})
	}
}

func TestAuthenticatedRouterProtectsOrganizationRoutes(
	t *testing.T,
) {
	list := listMyOrganizationsExecutorFunc(
		func(ctx context.Context) ([]*domain.Organization, error) {
			identity, ok := application.IdentityFromContext(ctx)

			if !ok {
				return nil, errors.New("identity missing")
			}

			if identity.UserID != "user-123" {
				return nil, errors.New("unexpected identity")
			}

			return nil, nil
		},
	)

	create := createOrganizationExecutorFunc(
		func(
			context.Context,
			application.CreateOrganizationCommand,
		) (application.CreateOrganizationResult, error) {
			return application.CreateOrganizationResult{}, nil
		},
	)

	get := getOrganizationExecutorFunc(
		func(
			context.Context,
			application.GetOrganizationCommand,
		) (*domain.Organization, error) {
			return nil, nil
		},
	)

	organizationHandler, err := NewOrganizationHandler(
		create,
		list,
		get,
	)
	if err != nil {
		t.Fatal(err)
	}

	router, err := NewAuthenticatedRouterWithWebSocketAndOrganizations(
		nil,
		nil,
		fakeAccessTokenVerifier{
			principal: &authn.Principal{
				Subject:  "user-123",
				ClientID: "dashboard-client",
			},
		},
		organizationHandler,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Requisição sem token.
	unauthenticatedResponse := httptest.NewRecorder()

	router.ServeHTTP(
		unauthenticatedResponse,
		httptest.NewRequest(
			http.MethodGet,
			"/api/v1/organizations",
			nil,
		),
	)

	if unauthenticatedResponse.Code != http.StatusUnauthorized {
		t.Fatalf(
			"unauthenticated status = %d, want %d",
			unauthenticatedResponse.Code,
			http.StatusUnauthorized,
		)
	}

	// Requisição autenticada.
	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/organizations",
		nil,
	)

	request.Header.Set(
		"Authorization",
		"Bearer valid-token",
	)

	response := httptest.NewRecorder()

	router.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf(
			"authenticated status = %d, want %d; body = %s",
			response.Code,
			http.StatusOK,
			response.Body.String(),
		)
	}

	if got := strings.TrimSpace(response.Body.String()); got != "[]" {
		t.Fatalf("body = %q, want []", got)
	}
}
