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

const maxRoomPasswordRequestBytes = 16 << 10

type SetRoomPasswordExecutor interface {
	Execute(
		ctx context.Context,
		command application.SetRoomPasswordCommand,
	) (application.SetRoomPasswordResult, error)
}

type RoomPasswordHandler struct {
	setRoomPassword SetRoomPasswordExecutor
}

func NewRoomPasswordHandler(
	setRoomPassword SetRoomPasswordExecutor,
) (*RoomPasswordHandler, error) {
	if setRoomPassword == nil {
		return nil, application.ErrMissingDependency
	}

	return &RoomPasswordHandler{
		setRoomPassword: setRoomPassword,
	}, nil
}

type setRoomPasswordRequest struct {
	Password string `json:"password"`
}

type setRoomPasswordResponse struct {
	RoomID    string    `json:"room_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (h *RoomPasswordHandler) RegisterRoutes(mux *http.ServeMux) {
	h.registerRoutes(mux, nil, nil)
}

// authentication deve envolver authorization, para que a identidade
// esteja disponível quando RequireAdministrator for executado.
func (h *RoomPasswordHandler) registerRoutes(
	mux *http.ServeMux,
	authentication func(http.Handler) http.Handler,
	authorization func(http.Handler) http.Handler,
) {
	var route http.Handler = http.HandlerFunc(h.set)

	if authorization != nil {
		route = authorization(route)
	}

	if authentication != nil {
		route = authentication(route)
	}

	mux.Handle(
		"PUT /api/v1/rooms/{roomID}/password",
		route,
	)
}

func decodeSetRoomPasswordRequest(
	w http.ResponseWriter,
	r *http.Request,
	request *setRoomPasswordRequest,
) error {
	decoder := json.NewDecoder(
		http.MaxBytesReader(
			w,
			r.Body,
			maxRoomPasswordRequestBytes,
		),
	)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(request); err != nil {
		return err
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}

	return nil
}

func (h *RoomPasswordHandler) set(
	w http.ResponseWriter,
	r *http.Request,
) {
	roomID := strings.TrimSpace(r.PathValue("roomID"))

	if roomID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_room_id")
		return
	}

	var request setRoomPasswordRequest

	if err := decodeSetRoomPasswordRequest(
		w,
		r,
		&request,
	); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return
	}

	result, err := h.setRoomPassword.Execute(
		r.Context(),
		application.SetRoomPasswordCommand{
			RoomID:   roomID,
			Password: request.Password,
		},
	)
	if err != nil {
		writeRoomPasswordError(w, err)
		return
	}

	if result.RoomID == "" || result.UpdatedAt.IsZero() {
		writeAPIError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	writeJSONResponse(w, http.StatusOK, setRoomPasswordResponse{
		RoomID:    result.RoomID,
		UpdatedAt: result.UpdatedAt.UTC(),
	})
}

func writeRoomPasswordError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrRoomNotFound):
		writeAPIError(w, http.StatusNotFound, "room_not_found")

	case errors.Is(err, application.ErrRoomNotJoinable):
		writeAPIError(w, http.StatusConflict, "room_not_joinable")

	case errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidRoomID):
		writeAPIError(w, http.StatusBadRequest, "invalid_request")

	case errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		writeAPIError(w, http.StatusRequestTimeout, "request_timeout")

	default:
		writeAPIError(w, http.StatusInternalServerError, "internal_error")
	}
}
