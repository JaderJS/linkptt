package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
)

type AddOrganizationMemberExecutor interface {
	Execute(
		ctx context.Context,
		command application.AddOrganizationMemberCommand,
	) error
}

type ChangeOrganizationMemberRoleExecutor interface {
	Execute(
		ctx context.Context,
		command application.ChangeOrganizationMemberRoleCommand,
	) error
}

type SetOrganizationMemberStatusExecutor interface {
	Execute(
		ctx context.Context,
		command application.SetOrganizationMemberStatusCommand,
	) error
}

type RemoveOrganizationMemberExecutor interface {
	Execute(
		ctx context.Context,
		command application.RemoveOrganizationMemberCommand,
	) error
}

type TransferOrganizationOwnershipExecutor interface {
	Execute(
		ctx context.Context,
		command application.TransferOrganizationOwnershipCommand,
	) error
}

type SuspendOrganizationExecutor interface {
	Execute(
		ctx context.Context,
		command application.SuspendOrganizationCommand,
	) error
}

type ReactivateOrganizationExecutor interface {
	Execute(
		ctx context.Context,
		command application.ReactivateOrganizationCommand,
	) error
}

type OrganizationManagementHandler struct {
	addMember         AddOrganizationMemberExecutor
	changeMemberRole  ChangeOrganizationMemberRoleExecutor
	setMemberStatus   SetOrganizationMemberStatusExecutor
	removeMember      RemoveOrganizationMemberExecutor
	transferOwnership TransferOrganizationOwnershipExecutor
	suspend           SuspendOrganizationExecutor
	reactivate        ReactivateOrganizationExecutor
}

func NewOrganizationManagementHandler(
	addMember AddOrganizationMemberExecutor,
	changeMemberRole ChangeOrganizationMemberRoleExecutor,
	setMemberStatus SetOrganizationMemberStatusExecutor,
	removeMember RemoveOrganizationMemberExecutor,
	transferOwnership TransferOrganizationOwnershipExecutor,
	suspend SuspendOrganizationExecutor,
	reactivate ReactivateOrganizationExecutor,
) *OrganizationManagementHandler {
	if addMember == nil ||
		changeMemberRole == nil ||
		setMemberStatus == nil ||
		removeMember == nil ||
		transferOwnership == nil ||
		suspend == nil ||
		reactivate == nil {
		panic("organization management handler dependencies must not be nil")
	}

	return &OrganizationManagementHandler{
		addMember:         addMember,
		changeMemberRole:  changeMemberRole,
		setMemberStatus:   setMemberStatus,
		removeMember:      removeMember,
		transferOwnership: transferOwnership,
		suspend:           suspend,
		reactivate:        reactivate,
	}
}

func (h *OrganizationManagementHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc(
		"POST /api/v1/organizations/{organizationID}/members",
		h.addMemberHandler,
	)

	mux.HandleFunc(
		"PATCH /api/v1/organizations/{organizationID}/members/{userID}/role",
		h.changeMemberRoleHandler,
	)

	mux.HandleFunc(
		"PATCH /api/v1/organizations/{organizationID}/members/{userID}/status",
		h.setMemberStatusHandler,
	)

	mux.HandleFunc(
		"DELETE /api/v1/organizations/{organizationID}/members/{userID}",
		h.removeMemberHandler,
	)

	mux.HandleFunc(
		"POST /api/v1/organizations/{organizationID}/transfer-ownership",
		h.transferOwnershipHandler,
	)

	mux.HandleFunc(
		"POST /api/v1/organizations/{organizationID}/suspend",
		h.suspendHandler,
	)

	mux.HandleFunc(
		"POST /api/v1/organizations/{organizationID}/reactivate",
		h.reactivateHandler,
	)
}

// Request DTOs

type addOrganizationMemberRequest struct {
	UserID string `json:"user_id"`
	Role   string `json:"role"`
}

type changeOrganizationMemberRoleRequest struct {
	Role string `json:"role"`
}

type setOrganizationMemberStatusRequest struct {
	Status string `json:"status"`
}

type transferOrganizationOwnershipRequest struct {
	NewOwnerUserID string `json:"new_owner_user_id"`
}

// Handlers

func (h *OrganizationManagementHandler) addMemberHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request addOrganizationMemberRequest

	if !decodeOrganizationManagementRequest(w, r, &request) {
		return
	}

	err := h.addMember.Execute(
		r.Context(),
		application.AddOrganizationMemberCommand{
			OrganizationID: r.PathValue("organizationID"),
			UserID:         request.UserID,
			Role:           domain.OrganizationRole(request.Role),
		},
	)

	writeOrganizationManagementResult(w, err)
}

func (h *OrganizationManagementHandler) changeMemberRoleHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request changeOrganizationMemberRoleRequest

	if !decodeOrganizationManagementRequest(w, r, &request) {
		return
	}

	err := h.changeMemberRole.Execute(
		r.Context(),
		application.ChangeOrganizationMemberRoleCommand{
			OrganizationID: r.PathValue("organizationID"),
			UserID:         r.PathValue("userID"),
			Role:           domain.OrganizationRole(request.Role),
		},
	)

	writeOrganizationManagementResult(w, err)
}

func (h *OrganizationManagementHandler) setMemberStatusHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request setOrganizationMemberStatusRequest

	if !decodeOrganizationManagementRequest(w, r, &request) {
		return
	}

	err := h.setMemberStatus.Execute(
		r.Context(),
		application.SetOrganizationMemberStatusCommand{
			OrganizationID: r.PathValue("organizationID"),
			UserID:         r.PathValue("userID"),
			Status:         domain.OrganizationMemberStatus(request.Status),
		},
	)

	writeOrganizationManagementResult(w, err)
}

func (h *OrganizationManagementHandler) removeMemberHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	err := h.removeMember.Execute(
		r.Context(),
		application.RemoveOrganizationMemberCommand{
			OrganizationID: r.PathValue("organizationID"),
			UserID:         r.PathValue("userID"),
		},
	)

	writeOrganizationManagementResult(w, err)
}

func (h *OrganizationManagementHandler) transferOwnershipHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	var request transferOrganizationOwnershipRequest

	if !decodeOrganizationManagementRequest(w, r, &request) {
		return
	}

	err := h.transferOwnership.Execute(
		r.Context(),
		application.TransferOrganizationOwnershipCommand{
			OrganizationID: r.PathValue("organizationID"),
			NewOwnerUserID: request.NewOwnerUserID,
		},
	)

	writeOrganizationManagementResult(w, err)
}

func (h *OrganizationManagementHandler) suspendHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	err := h.suspend.Execute(
		r.Context(),
		application.SuspendOrganizationCommand{
			OrganizationID: r.PathValue("organizationID"),
		},
	)

	writeOrganizationManagementResult(w, err)
}

func (h *OrganizationManagementHandler) reactivateHandler(
	w http.ResponseWriter,
	r *http.Request,
) {
	err := h.reactivate.Execute(
		r.Context(),
		application.ReactivateOrganizationCommand{
			OrganizationID: r.PathValue("organizationID"),
		},
	)

	writeOrganizationManagementResult(w, err)
}

// Helpers

func decodeOrganizationManagementRequest(
	w http.ResponseWriter,
	r *http.Request,
	destination any,
) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)

	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return false
	}

	var extra any

	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return false
	}

	return true
}

func writeOrganizationManagementResult(
	w http.ResponseWriter,
	err error,
) {
	if err != nil {
		writeOrganizationError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}
