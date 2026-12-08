package httpserver

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
)

const (
	defaultRecordingPageSize = 50
	maxRecordingPageSize     = 100
)

type ListRoomRecordingsExecutor interface {
	Execute(
		ctx context.Context,
		command application.ListRoomRecordingsCommand,
	) (application.ListRoomRecordingsResult, error)
}

type GetRecordingExecutor interface {
	Execute(
		ctx context.Context,
		command application.GetRecordingCommand,
	) (application.GetRecordingResult, error)
}

type OpenRecordingAudioExecutor interface {
	Execute(
		ctx context.Context,
		command application.OpenRecordingAudioCommand,
	) (*application.OpenRecordingAudioResult, error)
}

type RecordingHandler struct {
	listRecordings ListRoomRecordingsExecutor
	getRecording   GetRecordingExecutor
	openAudio      OpenRecordingAudioExecutor
}

func NewRecordingHandler(
	listRecordings ListRoomRecordingsExecutor,
	getRecording GetRecordingExecutor,
	openAudio OpenRecordingAudioExecutor,
) (*RecordingHandler, error) {
	if listRecordings == nil ||
		getRecording == nil ||
		openAudio == nil {
		return nil, application.ErrMissingDependency
	}

	return &RecordingHandler{
		listRecordings: listRecordings,
		getRecording:   getRecording,
		openAudio:      openAudio,
	}, nil
}

func (h *RecordingHandler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc(
		"GET /api/v1/rooms/{roomID}/recordings",
		h.listByRoom,
	)

	mux.HandleFunc(
		"GET /api/v1/recordings/{recordingID}",
		h.get,
	)

	mux.HandleFunc(
		"GET /api/v1/recordings/{recordingID}/audio",
		h.audio,
	)
}

// Response DTOs

type recordingResponse struct {
	ID            string     `json:"id"`
	RoomID        string     `json:"room_id"`
	ParticipantID string     `json:"participant_id"`
	StartedAt     time.Time  `json:"started_at"`
	EndedAt       *time.Time `json:"ended_at,omitempty"`
	DurationMS    int64      `json:"duration_ms"`
	AudioSamples  int64      `json:"audio_samples"`
	FileSizeBytes int64      `json:"file_size_bytes"`
	Status        string     `json:"status"`
	EndReason     string     `json:"end_reason,omitempty"`
}

type listRecordingsResponse struct {
	Recordings []recordingResponse `json:"recordings"`
	Total      int64               `json:"total"`
	Limit      int                 `json:"limit"`
	Offset     int                 `json:"offset"`
}

func mapRecordingResponse(
	recording *domain.TransmissionRecording,
) (recordingResponse, error) {
	if recording == nil || strings.TrimSpace(recording.ID) == "" {
		return recordingResponse{}, errors.New("invalid transmission recording")
	}

	response := recordingResponse{
		ID:            recording.ID,
		RoomID:        recording.RoomID,
		ParticipantID: recording.ParticipantID,
		StartedAt:     recording.StartedAt.UTC(),
		DurationMS:    recording.PTTDuration.Milliseconds(),
		AudioSamples:  recording.AudioSamples,
		FileSizeBytes: recording.FileSizeBytes,
		Status:        string(recording.Status),
		EndReason:     string(recording.EndReason),
	}

	if recording.EndedAt != nil {
		endedAt := recording.EndedAt.UTC()
		response.EndedAt = &endedAt
	}

	return response, nil
}

// GET /api/v1/rooms/{roomID}/recordings

func (h *RecordingHandler) listByRoom(
	w http.ResponseWriter,
	r *http.Request,
) {
	roomID := strings.TrimSpace(r.PathValue("roomID"))

	if roomID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_room_id")
		return
	}

	limit := defaultRecordingPageSize
	offset := 0

	if rawLimit := r.URL.Query().Get("limit"); rawLimit != "" {
		value, err := strconv.Atoi(rawLimit)
		if err != nil || value <= 0 || value > maxRecordingPageSize {
			writeAPIError(w, http.StatusBadRequest, "invalid_pagination")
			return
		}

		limit = value
	}

	if rawOffset := r.URL.Query().Get("offset"); rawOffset != "" {
		value, err := strconv.Atoi(rawOffset)
		if err != nil || value < 0 {
			writeAPIError(w, http.StatusBadRequest, "invalid_pagination")
			return
		}

		offset = value
	}

	result, err := h.listRecordings.Execute(
		r.Context(),
		application.ListRoomRecordingsCommand{
			RoomID: roomID,
			Limit:  limit,
			Offset: offset,
		},
	)
	if err != nil {
		writeRecordingError(w, err)
		return
	}

	response := listRecordingsResponse{
		Recordings: make(
			[]recordingResponse,
			0,
			len(result.Recordings),
		),
		Total:  result.Total,
		Limit:  limit,
		Offset: offset,
	}

	for _, recording := range result.Recordings {
		item, err := mapRecordingResponse(recording)
		if err != nil {
			writeAPIError(w, http.StatusInternalServerError, "internal_error")
			return
		}

		response.Recordings = append(response.Recordings, item)
	}

	writeJSONResponse(w, http.StatusOK, response)
}

// GET /api/v1/recordings/{recordingID}

func (h *RecordingHandler) get(
	w http.ResponseWriter,
	r *http.Request,
) {
	recordingID := strings.TrimSpace(r.PathValue("recordingID"))

	if recordingID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_recording_id")
		return
	}

	result, err := h.getRecording.Execute(
		r.Context(),
		application.GetRecordingCommand{
			RecordingID: recordingID,
		},
	)
	if err != nil {
		writeRecordingError(w, err)
		return
	}

	response, err := mapRecordingResponse(result.Recording)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	writeJSONResponse(w, http.StatusOK, response)
}

// GET /api/v1/recordings/{recordingID}/audio

func (h *RecordingHandler) audio(
	w http.ResponseWriter,
	r *http.Request,
) {
	recordingID := strings.TrimSpace(r.PathValue("recordingID"))

	if recordingID == "" {
		writeAPIError(w, http.StatusBadRequest, "invalid_recording_id")
		return
	}

	result, err := h.openAudio.Execute(
		r.Context(),
		application.OpenRecordingAudioCommand{
			RecordingID: recordingID,
		},
	)
	if err != nil {
		writeRecordingError(w, err)
		return
	}

	if result == nil || result.Recording == nil || result.Audio == nil {
		if result != nil && result.Audio != nil {
			_ = result.Audio.Close()
		}

		writeAPIError(w, http.StatusInternalServerError, "internal_error")
		return
	}

	defer result.Audio.Close()

	recording := result.Recording

	w.Header().Set("Content-Type", "audio/ogg")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set(
		"Content-Disposition",
		mime.FormatMediaType(
			"inline",
			map[string]string{
				"filename": recording.ID + ".ogg",
			},
		),
	)

	modTime := recording.StartedAt
	if recording.EndedAt != nil {
		modTime = *recording.EndedAt
	}

	http.ServeContent(
		w,
		r,
		recording.ID+".ogg",
		modTime,
		result.Audio,
	)
}

func writeRecordingError(
	w http.ResponseWriter,
	err error,
) {
	switch {
	case errors.Is(err, application.ErrTransmissionRecordingNotFound):
		writeAPIError(
			w,
			http.StatusNotFound,
			"recording_not_found",
		)

	case errors.Is(err, application.ErrRecordingAudioNotFound):
		writeAPIError(
			w,
			http.StatusNotFound,
			"recording_audio_not_found",
		)

	case errors.Is(err, application.ErrRecordingAudioUnavailable):
		writeAPIError(
			w,
			http.StatusConflict,
			"recording_audio_unavailable",
		)

	case errors.Is(err, application.ErrInvalidCommand):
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
