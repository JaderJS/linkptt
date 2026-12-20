package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
)

const maxRoomMembershipRequestBytes = 16 << 10

type JoinRoomWithPasswordExecutor interface {
	Execute(
		ctx context.Context,
		command application.JoinRoomWithPasswordCommand,
	) (application.JoinRoomWithPasswordResult, error)
}

type ListMyRoomMembershipsExecutor interface {
	Execute(ctx context.Context) ([]domain.RoomMembership, error)
}

type RoomMembershipHandler struct {
	joinRoom    JoinRoomWithPasswordExecutor
	listMyRooms ListMyRoomMembershipsExecutor
}

func NewRoomMembershipHandler(
	joinRoom JoinRoomWithPasswordExecutor,
	listMyRooms ListMyRoomMembershipsExecutor,
) (*RoomMembershipHandler, error) {
	if joinRoom == nil || listMyRooms == nil {
		return nil, application.ErrMissingDependency
	}

	return &RoomMembershipHandler{
		joinRoom:    joinRoom,
		listMyRooms: listMyRooms,
	}, nil
}

type joinRoomMembershipRequest struct {
	Password string `json:"password"`
}

type joinRoomMembershipResponse struct {
	RoomID   string    `json:"room_id"`
	JoinedAt time.Time `json:"joined_at"`
	Created  bool      `json:"created"`
}

type roomMembershipResponse struct {
	RoomID   string    `json:"room_id"`
	JoinedAt time.Time `json:"joined_at"`
}

func (h *RoomMembershipHandler) RegisterRoutes(mux *http.ServeMux) {
	h.registerRoutes(mux, nil)
}

func (h *RoomMembershipHandler) registerRoutes(
	mux *http.ServeMux,
	authentication func(http.Handler) http.Handler,
) {
	register := func(pattern string, handler http.HandlerFunc) {
		var route http.Handler = handler

		if authentication != nil {
			route = authentication(route)
		}

		mux.Handle(pattern, route)
	}

	register(
		"POST /api/v1/rooms/{roomID}/join",
		h.join,
	)

	register(
		"GET /api/v1/me/room-memberships",
		h.list,
	)
}

func decodeJoinRoomMembershipRequest(
	w http.ResponseWriter,
	r *http.Request,
	request *joinRoomMembershipRequest,
) error {
	decoder := json.NewDecoder(
		http.MaxBytesReader(
			w,
			r.Body,
			maxRoomMembershipRequestBytes,
		),
	)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(request); err != nil {
		if errors.Is(err, io.EOF) {
			// Corpo vazio é válido para salas públicas.
			return nil
		}

		return err
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}

	return nil
}

func (h *RoomMembershipHandler) join(
	w http.ResponseWriter,
	r *http.Request,
) {
	roomID := strings.TrimSpace(r.PathValue("roomID"))

	if roomID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_room_id")
		return
	}

	var request joinRoomMembershipRequest

	if err := decodeJoinRoomMembershipRequest(
		w,
		r,
		&request,
	); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return
	}

	result, err := h.joinRoom.Execute(
		r.Context(),
		application.JoinRoomWithPasswordCommand{
			RoomID:   roomID,
			Password: request.Password,
		},
	)
	if err != nil {
		writeRoomMembershipError(w, err)
		return
	}

	if result.Membership.RoomID == "" ||
		result.Membership.JoinedAt.IsZero() {
		writeAPIError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	status := http.StatusOK
	if result.Created {
		status = http.StatusCreated
	}

	writeJSONResponse(w, status, joinRoomMembershipResponse{
		RoomID:   result.Membership.RoomID,
		JoinedAt: result.Membership.JoinedAt.UTC(),
		Created:  result.Created,
	})
}

func (h *RoomMembershipHandler) list(
	w http.ResponseWriter,
	r *http.Request,
) {
	memberships, err := h.listMyRooms.Execute(r.Context())
	if err != nil {
		writeRoomMembershipError(w, err)
		return
	}

	response := make(
		[]roomMembershipResponse,
		0,
		len(memberships),
	)

	for _, membership := range memberships {
		if membership.RoomID == "" ||
			membership.JoinedAt.IsZero() ||
			!membership.IsActive() {
			writeAPIError(w, http.StatusInternalServerError, "internal_error")
			return
		}

		response = append(response, roomMembershipResponse{
			RoomID:   membership.RoomID,
			JoinedAt: membership.JoinedAt.UTC(),
		})
	}

	writeJSONResponse(w, http.StatusOK, response)
}

func writeRoomMembershipError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrMissingIdentity):
		writeAPIError(w, http.StatusUnauthorized, "unauthorized")

	case errors.Is(err, application.ErrRoomNotFound):
		writeAPIError(w, http.StatusNotFound, "room_not_found")

	case errors.Is(err, application.ErrInvalidRoomPassword):
		writeAPIError(w, http.StatusForbidden, "invalid_room_password")

	case errors.Is(err, application.ErrRoomMembershipKicked):
		writeAPIError(w, http.StatusForbidden, "room_membership_kicked")

	case errors.Is(err, application.ErrRoomMembershipSessionRequired):
		writeAPIError(w, http.StatusForbidden, "session_required")

	case errors.Is(err, application.ErrRoomNotJoinable):
		writeAPIError(w, http.StatusConflict, "room_not_joinable")

	case errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidRoomID),
		errors.Is(err, domain.ErrInvalidRoomMembership):
		writeAPIError(w, http.StatusBadRequest, "invalid_request")

	case errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		writeAPIError(w, http.StatusRequestTimeout, "request_timeout")

	default:
		writeAPIError(w, http.StatusInternalServerError, "internal_error")
	}
}
