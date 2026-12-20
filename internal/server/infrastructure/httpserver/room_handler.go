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

type CreateRoomExecutor interface {
	Execute(
		ctx context.Context,
		command application.CreateRoomCommand,
	) (application.CreateRoomResult, error)
}

type ArchiveRoomExecutor interface {
	Execute(
		ctx context.Context,
		command application.ArchiveRoomCommand,
	) (application.ArchiveRoomResult, error)
}

type RoomHandler struct {
	createRoom  CreateRoomExecutor
	archiveRoom ArchiveRoomExecutor
	rooms       application.RoomReader
	clock       application.Clock
	publisher   application.EventPublisher
}

func NewRoomHandler(
	createRoom CreateRoomExecutor,
	archiveRoom ArchiveRoomExecutor,
	rooms application.RoomReader,
	clock application.Clock,
	publisher application.EventPublisher,
) (*RoomHandler, error) {
	if createRoom == nil ||
		archiveRoom == nil ||
		rooms == nil ||
		clock == nil ||
		publisher == nil {
		return nil, application.ErrMissingDependency
	}

	return &RoomHandler{
		createRoom:  createRoom,
		archiveRoom: archiveRoom,
		rooms:       rooms,
		clock:       clock,
		publisher:   publisher,
	}, nil
}

func (h *RoomHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/rooms", h.create)
	mux.HandleFunc("GET /api/v1/rooms/{roomID}", h.get)
	mux.HandleFunc("DELETE /api/v1/rooms/{roomID}", h.archive)
	mux.HandleFunc("GET /api/v1/rooms", h.list)
}

func (h *RoomHandler) RegisterRoutesWithAdministrator(
	mux *http.ServeMux,
	administrator func(http.Handler) http.Handler,
) {
	mux.Handle(
		"POST /api/v1/rooms",
		administrator(http.HandlerFunc(h.create)),
	)

	mux.Handle(
		"GET /api/v1/rooms/{roomID}",
		administrator(http.HandlerFunc(h.get)),
	)

	mux.Handle(
		"DELETE /api/v1/rooms/{roomID}",
		administrator(http.HandlerFunc(h.archive)),
	)

	// Consulta disponível para qualquer usuário autenticado.
	mux.HandleFunc("GET /api/v1/rooms", h.list)
}

// Response DTOs

type createRoomRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type createRoomResponse struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Status      string `json:"status"`
}

type roomResponse struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Status       string         `json:"status"`
	ArchivedAt   *time.Time     `json:"archived_at,omitempty"`
	Participants []string       `json:"participants"`
	Floor        *floorResponse `json:"floor,omitempty"`
}

type floorResponse struct {
	ParticipantID string    `json:"participant_id"`
	ExpiresAt     time.Time `json:"expires_at"`
}

func mapRoomResponse(
	room *domain.Room,
	now time.Time,
) roomResponse {
	status := "open"

	if room.IsArchived() {
		status = "archived"
	} else if room.IsClosed() {
		status = "closed"
	}

	participants := room.Participants()

	response := roomResponse{
		ID:           room.ID(),
		Name:         room.Name(),
		Description:  room.Description(),
		Status:       status,
		ArchivedAt:   room.ArchivedAt(),
		Participants: make([]string, 0, len(participants)),
	}

	for _, participant := range participants {
		response.Participants = append(
			response.Participants,
			participant.ID,
		)
	}

	if floor, exists := room.CurrentFloor(now); exists {
		response.Floor = &floorResponse{
			ParticipantID: floor.ParticipantID,
			ExpiresAt:     floor.ExpiresAt.UTC(),
		}
	}

	return response
}

func (h *RoomHandler) list(
	w http.ResponseWriter,
	r *http.Request,
) {
	rooms, err := h.rooms.FindAll(r.Context())
	if err != nil {
		writeRoomError(w, err)
		return
	}

	now := h.clock.Now()
	if now.IsZero() {
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"internal_error",
		)
		return
	}

	response := make([]roomResponse, 0, len(rooms))

	for _, room := range rooms {
		if room == nil {
			writeAPIError(
				w,
				http.StatusInternalServerError,
				"internal_error",
			)
			return
		}

		response = append(
			response,
			mapRoomResponse(room, now),
		)
	}

	writeJSONResponse(w, http.StatusOK, response)
}

// POST /api/v1/rooms
func (h *RoomHandler) create(
	w http.ResponseWriter,
	r *http.Request,
) {

	var request createRoomRequest

	decoder := json.NewDecoder(
		http.MaxBytesReader(w, r.Body, 1<<20),
	)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(&request); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return
	}

	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_request")
		return
	}

	result, err := h.createRoom.Execute(
		r.Context(),
		application.CreateRoomCommand{
			Name:        request.Name,
			Description: request.Description,
		},
	)

	if err != nil {
		writeRoomError(w, err)
		return
	}

	if err := h.publishEvents(r.Context(), result.Events); err != nil {
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"event_publish_failed",
		)
		return
	}

	w.Header().Set(
		"Location",
		"/api/v1/rooms/"+url.PathEscape(result.RoomID),
	)

	writeJSONResponse(w, http.StatusCreated, createRoomResponse{
		ID:          result.RoomID,
		Name:        result.Name,
		Description: result.Description,
		Status:      "open",
	})
}

// GET /api/v1/rooms/{roomID}

func (h *RoomHandler) get(
	w http.ResponseWriter,
	r *http.Request,
) {
	roomID := strings.TrimSpace(r.PathValue("roomID"))

	if roomID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_room_id")
		return
	}

	room, err := h.rooms.FindByID(r.Context(), roomID)
	if err != nil {
		writeRoomError(w, err)
		return
	}

	if room == nil {
		writeAPIError(w, http.StatusNotFound, "room_not_found")
		return
	}

	now := h.clock.Now()

	if now.IsZero() {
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
		mapRoomResponse(room, now),
	)
}

// DELETE /api/v1/rooms/{roomID}
// A exclusão é lógica: a sala é arquivada e permanece no banco.
func (h *RoomHandler) archive(
	w http.ResponseWriter,
	r *http.Request,
) {
	roomID := strings.TrimSpace(r.PathValue("roomID"))

	if roomID == "" {
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_room_id",
		)
		return
	}

	result, err := h.archiveRoom.Execute(
		r.Context(),
		application.ArchiveRoomCommand{
			RoomID: roomID,
		},
	)

	if err != nil {
		writeRoomError(w, err)
		return
	}

	if err := h.publishEvents(r.Context(), result.Events); err != nil {
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"event_publish_failed",
		)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// HTTP error handling

func writeRoomError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, application.ErrRoomNotFound):
		writeAPIError(
			w,
			http.StatusNotFound,
			"room_not_found",
		)

	case errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidRoomID):
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request",
		)

	case errors.Is(err, domain.ErrRoomNotEmpty):
		writeAPIError(
			w,
			http.StatusConflict,
			"room_not_empty",
		)

	case errors.Is(err, context.Canceled),
		errors.Is(err, context.DeadlineExceeded):
		writeAPIError(
			w,
			http.StatusRequestTimeout,
			"request_timeout",
		)

	case errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidRoomID),
		errors.Is(err, domain.ErrInvalidRoomName):
		writeAPIError(
			w,
			http.StatusBadRequest,
			"invalid_request",
		)

	default:
		writeAPIError(
			w,
			http.StatusInternalServerError,
			"internal_error",
		)
	}
}

func writeAPIError(
	w http.ResponseWriter,
	status int,
	code string,
) {
	writeJSONResponse(w, status, errorResponse{
		Error: code,
	})
}

func writeJSONResponse(
	w http.ResponseWriter,
	status int,
	payload any,
) {
	w.Header().Set(
		"Content-Type",
		"application/json; charset=utf-8",
	)

	w.Header().Set("Cache-Control", "no-store")

	w.WriteHeader(status)

	_ = json.NewEncoder(w).Encode(payload)
}

func (h *RoomHandler) publishEvents(
	ctx context.Context,
	events []application.Event,
) error {
	if len(events) == 0 {
		return nil
	}

	// The domain operation has already succeeded.
	// Do not discard its events just because the HTTP client disconnected.
	return h.publisher.Publish(
		context.WithoutCancel(ctx),
		events...,
	)
}
