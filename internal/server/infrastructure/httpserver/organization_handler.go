package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
)

const maxOrganizationRequestBodyBytes = 1 << 20

type CreateOrganizationExecutor interface {
	Execute(
		ctx context.Context,
		command application.CreateOrganizationCommand,
	) (application.CreateOrganizationResult, error)
}

type ListMyOrganizationsExecutor interface {
	Execute(
		ctx context.Context,
	) ([]*domain.Organization, error)
}

type GetOrganizationExecutor interface {
	Execute(
		ctx context.Context,
		command application.GetOrganizationCommand,
	) (*domain.Organization, error)
}

type OrganizationHandler struct {
	createOrganization CreateOrganizationExecutor
	listOrganizations  ListMyOrganizationsExecutor
	getOrganization    GetOrganizationExecutor
}

func NewOrganizationHandler(
	createOrganization CreateOrganizationExecutor,
	listOrganizations ListMyOrganizationsExecutor,
	getOrganization GetOrganizationExecutor,
) (*OrganizationHandler, error) {
	if createOrganization == nil ||
		listOrganizations == nil ||
		getOrganization == nil {
		return nil, application.ErrMissingDependency
	}

	return &OrganizationHandler{
		createOrganization: createOrganization,
		listOrganizations:  listOrganizations,
		getOrganization:    getOrganization,
	}, nil
}

func (h *OrganizationHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc(
		"POST /api/v1/organizations",
		h.create,
	)

	mux.HandleFunc(
		"GET /api/v1/organizations",
		h.list,
	)

	mux.HandleFunc(
		"GET /api/v1/organizations/{organizationID}",
		h.get,
	)
}

// Request DTOs

type createOrganizationRequest struct {
	Name string `json:"name"`
}

// Response DTOs

type createOrganizationResponse struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`
}

type organizationResponse struct {
	ID          string                       `json:"id"`
	Name        string                       `json:"name"`
	OwnerUserID string                       `json:"owner_user_id"`
	Status      string                       `json:"status"`
	CreatedAt   time.Time                    `json:"created_at"`
	Members     []organizationMemberResponse `json:"members"`
}

type organizationMemberResponse struct {
	UserID   string    `json:"user_id"`
	Role     string    `json:"role"`
	Status   string    `json:"status"`
	JoinedAt time.Time `json:"joined_at"`
}

func mapOrganizationResponse(
	organization *domain.Organization,
) (organizationResponse, error) {
	if organization == nil ||
		strings.TrimSpace(organization.ID()) == "" {
		return organizationResponse{}, errors.New(
			"invalid organization",
		)
	}

	members := organization.Members()

	response := organizationResponse{
		ID:          organization.ID(),
		Name:        organization.Name(),
		OwnerUserID: organization.OwnerUserID(),
		Status:      string(organization.Status()),
		CreatedAt:   organization.CreatedAt().UTC(),
		Members: make(
			[]organizationMemberResponse,
			0,
			len(members),
		),
	}

	for _, member := range members {
		if strings.TrimSpace(member.UserID) == "" ||
			member.JoinedAt.IsZero() {
			return organizationResponse{}, errors.New(
				"invalid organization member",
			)
		}

		response.Members = append(
			response.Members,
			organizationMemberResponse{
				UserID:   member.UserID,
				Role:     string(member.Role),
				Status:   string(member.Status),
				JoinedAt: member.JoinedAt.UTC(),
			},
		)
	}

	return response, nil
}

// POST /api/v1/organizations

func (h *OrganizationHandler) create(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request createOrganizationRequest

	if err := decodeOrganizationRequest(
		w,
		r,
		&request,
	); err != nil {
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request",
		)
		return
	}

	result, err := h.createOrganization.Execute(
		r.Context(),
		application.CreateOrganizationCommand{
			Name: request.Name,
		},
	)
	if err != nil {
		writeOrganizationError(w, err)
		return
	}

	organizationID := strings.TrimSpace(result.OrganizationID)

	if organizationID == "" {
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"internal_error",
		)
		return
	}

	w.Header().Set(
		"Location",
		"/api/v1/organizations/"+url.PathEscape(organizationID),
	)

	writeJSONResponse(
		w,
		http.StatusCreated,
		createOrganizationResponse{
			ID:     organizationID,
			Name:   strings.TrimSpace(request.Name),
			Status: string(domain.OrganizationStatusActive),
		},
	)
}

// GET /api/v1/organizations

func (h *OrganizationHandler) list(
	w http.ResponseWriter,
	r *http.Request,
) {
	organizations, err := h.listOrganizations.Execute(
		r.Context(),
	)
	if err != nil {
		writeOrganizationError(w, err)
		return
	}

	response := make(
		[]organizationResponse,
		0,
		len(organizations),
	)

	for _, organization := range organizations {
		item, err := mapOrganizationResponse(organization)
		if err != nil {
			writeAPIError(
				w,
				http.StatusInternalServerError,
				"internal_error",
			)
			return
		}

		response = append(response, item)
	}

	writeJSONResponse(
		w,
		http.StatusOK,
		response,
	)
}

// GET /api/v1/organizations/{organizationID}

func (h *OrganizationHandler) get(
	w http.ResponseWriter,
	r *http.Request,
) {
	organizationID := strings.TrimSpace(
		r.PathValue("organizationID"),
	)

	if organizationID == "" {
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_organization_id",
		)
		return
	}

	organization, err := h.getOrganization.Execute(
		r.Context(),
		application.GetOrganizationCommand{
			OrganizationID: organizationID,
		},
	)
	if err != nil {
		writeOrganizationError(w, err)
		return
	}

	response, err := mapOrganizationResponse(organization)
	if err != nil {
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"internal_error",
		)
		return
	}

	writeJSONResponse(
		w,
		http.StatusOK,
		response,
	)
}

func decodeOrganizationRequest(
	w http.ResponseWriter,
	r *http.Request,
	destination any,
) error {
	if r.Body == nil {
		return io.EOF
	}

	r.Body = http.MaxBytesReader(
		w,
		r.Body,
		maxOrganizationRequestBodyBytes,
	)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		return err
	}

	var extra any

	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("multiple JSON values")
		}

		return err
	}

	return nil
}

func writeOrganizationError(
	w http.ResponseWriter,
	err error,
) {
	switch {

	case errors.Is(err, domain.ErrOrganizationMemberAlreadyExists):
		writeAPIError(
			w,
			http.StatusConflict,
			"organization_member_already_exists",
		)

	case errors.Is(err, domain.ErrOrganizationOwnerProtected):
		writeAPIError(
			w,
			http.StatusConflict,
			"organization_owner_protected",
		)

	case errors.Is(err, domain.ErrOrganizationMemberSuspended):
		writeAPIError(
			w,
			http.StatusConflict,
			"organization_member_suspended",
		)

	case errors.Is(err, domain.ErrOrganizationSuspended):
		writeAPIError(
			w,
			http.StatusConflict,
			"organization_suspended",
		)
	case errors.Is(err, application.ErrOrganizationNotFound):
		writeAPIError(
			w,
			http.StatusNotFound,
			"organization_not_found",
		)

	case errors.Is(err, domain.ErrOrganizationMemberNotFound):
		writeAPIError(
			w,
			http.StatusNotFound,
			"organization_member_not_found",
		)

	case errors.Is(err, application.ErrOrganizationForbidden):
		writeAPIError(
			w,
			http.StatusForbidden,
			"organization_forbidden",
		)

	case errors.Is(err, application.ErrMissingIdentity):
		writeAPIError(
			w,
			http.StatusUnauthorized,
			"unauthorized",
		)

	case
		errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidUserID),
		errors.Is(err, domain.ErrInvalidOrganizationID),
		errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidOrganizationID),
		errors.Is(err, domain.ErrInvalidOrganizationName),
		errors.Is(err, domain.ErrInvalidOrganizationRole),
		errors.Is(err, domain.ErrInvalidOrganizationStatus),
		errors.Is(err, domain.ErrInvalidOrganizationMemberStatus):
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request",
		)

	case errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		writeAPIError(
			w,
			http.StatusRequestTimeout,
			"request_timeout",
		)

	default:
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"internal_error",
		)
	}
}
