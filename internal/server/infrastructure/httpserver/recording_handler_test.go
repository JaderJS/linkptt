package httpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
)

type recordingListExecutorStub struct {
	recordings []*domain.TransmissionRecording
	total      int64
	err        error
	command    application.ListRoomRecordingsCommand
	calls      int
}

func (s *recordingListExecutorStub) Execute(
	_ context.Context,
	command application.ListRoomRecordingsCommand,
) (application.ListRoomRecordingsResult, error) {
	s.calls++
	s.command = command

	return application.ListRoomRecordingsResult{
		Recordings: s.recordings,
		Total:      s.total,
	}, s.err
}

type recordingGetExecutorStub struct {
	result  application.GetRecordingResult
	err     error
	command application.GetRecordingCommand
	calls   int
}

func (s *recordingGetExecutorStub) Execute(
	_ context.Context,
	command application.GetRecordingCommand,
) (application.GetRecordingResult, error) {
	s.calls++
	s.command = command
	return s.result, s.err
}

type recordingAudioExecutorStub struct {
	result  *application.OpenRecordingAudioResult
	err     error
	command application.OpenRecordingAudioCommand
	calls   int
}

func (s *recordingAudioExecutorStub) Execute(
	_ context.Context,
	command application.OpenRecordingAudioCommand,
) (*application.OpenRecordingAudioResult, error) {
	s.calls++
	s.command = command
	return s.result, s.err
}

type recordingHTTPTestAudio struct {
	*bytes.Reader
	closed bool
}

func (a *recordingHTTPTestAudio) Close() error {
	a.closed = true
	return nil
}

func newRecordingHTTPTestDomainObject() *domain.TransmissionRecording {
	startedAt := time.Date(
		2026, 12, 7, 12, 0, 0, 0, time.UTC,
	)
	endedAt := startedAt.Add(3 * time.Second)

	return &domain.TransmissionRecording{
		ID:            "recording-001",
		RoomID:        "room-001",
		ParticipantID: "participant-001",
		LeaseID:       "lease-secret",
		StartedAt:     startedAt,
		EndedAt:       &endedAt,
		PTTDuration:   3 * time.Second,
		AudioSamples:  144000,
		StorageKey:    "2026/12/07/recording-001.ogg",
		FileSizeBytes: 1024,
		Status:        domain.RecordingStatusCompleted,
		EndReason:     domain.RecordingEndReleased,
		FailureCode:   "internal-secret",
	}
}

func newRecordingHTTPTestHandler(
	t *testing.T,
	list *recordingListExecutorStub,
	get *recordingGetExecutorStub,
	audio *recordingAudioExecutorStub,
) http.Handler {
	t.Helper()

	handler, err := NewRecordingHandler(list, get, audio)
	if err != nil {
		t.Fatal(err)
	}

	return NewRouterWithWebSocket(nil, nil, handler)
}

func TestRecordingAPIListByRoom(t *testing.T) {
	recording := newRecordingHTTPTestDomainObject()

	list := &recordingListExecutorStub{
		recordings: []*domain.TransmissionRecording{recording},
		total:      21,
	}

	handler := newRecordingHTTPTestHandler(
		t,
		list,
		&recordingGetExecutorStub{},
		&recordingAudioExecutorStub{},
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/rooms/room-001/recordings?limit=10&offset=20",
		nil,
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}

	if list.calls != 1 {
		t.Fatalf("list calls = %d, want 1", list.calls)
	}

	if list.command.RoomID != "room-001" ||
		list.command.Limit != 10 ||
		list.command.Offset != 20 {
		t.Fatalf("unexpected list command: %+v", list.command)
	}

	var body listRecordingsResponse
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}

	if body.Total != 21 || body.Limit != 10 || body.Offset != 20 {
		t.Fatalf("unexpected pagination response: %+v", body)
	}

	if len(body.Recordings) != 1 {
		t.Fatalf("recordings count = %d, want 1", len(body.Recordings))
	}

	if body.Recordings[0].ID != recording.ID {
		t.Fatalf("recording ID = %q, want %q",
			body.Recordings[0].ID, recording.ID)
	}

	// Internal storage and lease details must not be exposed.
	for _, forbidden := range []string{
		"storage_key",
		"lease-secret",
		"failureCode",
		"internal-secret",
	} {
		if strings.Contains(response.Body.String(), forbidden) {
			t.Errorf("response exposes internal value %q", forbidden)
		}
	}
}

func TestRecordingAPIListRejectsInvalidPagination(t *testing.T) {
	list := &recordingListExecutorStub{}

	handler := newRecordingHTTPTestHandler(
		t,
		list,
		&recordingGetExecutorStub{},
		&recordingAudioExecutorStub{},
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/rooms/room-001/recordings?limit=0",
		nil,
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusBadRequest)
	}

	if list.calls != 0 {
		t.Fatalf("list calls = %d, want 0", list.calls)
	}
}

func TestRecordingAPIGetMetadata(t *testing.T) {
	recording := newRecordingHTTPTestDomainObject()

	get := &recordingGetExecutorStub{
		result: application.GetRecordingResult{
			Recording: recording,
		},
	}

	handler := newRecordingHTTPTestHandler(
		t,
		&recordingListExecutorStub{},
		get,
		&recordingAudioExecutorStub{},
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/recordings/recording-001",
		nil,
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusOK)
	}

	if get.command.RecordingID != recording.ID {
		t.Fatalf("recording ID = %q, want %q",
			get.command.RecordingID, recording.ID)
	}

	var body recordingResponse
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}

	if body.ID != recording.ID {
		t.Fatalf("body ID = %q, want %q", body.ID, recording.ID)
	}

	if body.DurationMS != 3000 {
		t.Fatalf("duration = %d, want 3000", body.DurationMS)
	}

	if strings.Contains(response.Body.String(), "storage_key") {
		t.Fatal("metadata response exposed storage_key")
	}
}

func TestRecordingAPIAudioSupportsRangeRequests(t *testing.T) {
	recording := newRecordingHTTPTestDomainObject()

	audio := &recordingHTTPTestAudio{
		Reader: bytes.NewReader([]byte("0123456789")),
	}

	openAudio := &recordingAudioExecutorStub{
		result: &application.OpenRecordingAudioResult{
			Recording: recording,
			Audio:     audio,
		},
	}

	handler := newRecordingHTTPTestHandler(
		t,
		&recordingListExecutorStub{},
		&recordingGetExecutorStub{},
		openAudio,
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/recordings/recording-001/audio",
		nil,
	)
	request.Header.Set("Range", "bytes=2-5")

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusPartialContent {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusPartialContent,
		)
	}

	if got := response.Body.String(); got != "2345" {
		t.Fatalf("body = %q, want %q", got, "2345")
	}

	if got := response.Header().Get("Content-Range"); got != "bytes 2-5/10" {
		t.Fatalf("Content-Range = %q", got)
	}

	if got := response.Header().Get("Content-Type"); got != "audio/ogg" {
		t.Fatalf("Content-Type = %q", got)
	}

	if openAudio.calls != 1 {
		t.Fatalf("audio calls = %d, want 1", openAudio.calls)
	}

	if !audio.closed {
		t.Fatal("audio reader was not closed")
	}
}

func TestRecordingAPIGetNotFound(t *testing.T) {
	get := &recordingGetExecutorStub{
		err: application.ErrTransmissionRecordingNotFound,
	}

	handler := newRecordingHTTPTestHandler(
		t,
		&recordingListExecutorStub{},
		get,
		&recordingAudioExecutorStub{},
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/recordings/missing",
		nil,
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestRecordingAPIAudioUnavailable(t *testing.T) {
	openAudio := &recordingAudioExecutorStub{
		err: application.ErrRecordingAudioUnavailable,
	}

	handler := newRecordingHTTPTestHandler(
		t,
		&recordingListExecutorStub{},
		&recordingGetExecutorStub{},
		openAudio,
	)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/recordings/recording-001/audio",
		nil,
	)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)

	if response.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusConflict)
	}
}

var _ io.ReadSeekCloser = (*recordingHTTPTestAudio)(nil)
