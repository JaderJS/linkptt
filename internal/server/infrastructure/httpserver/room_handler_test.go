package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/eventbus"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/memory"
)

type testRoomClock struct {
	now time.Time
}

func (c testRoomClock) Now() time.Time {
	return c.now
}

type testRoomIDGenerator struct {
	id string
}

func (g testRoomIDGenerator) NewID() (string, error) {
	return g.id, nil
}

func newRoomAPITestHandler(
	t *testing.T,
) (
	http.Handler,
	*memory.RoomRepository,
	testRoomClock,
	*eventbus.EventBus,
) {
	t.Helper()

	repository := memory.NewRoomRepository()

	clock := testRoomClock{
		now: time.Date(
			2026,
			time.December,
			2,
			18,
			0,
			0,
			0,
			time.UTC,
		),
	}

	ids := testRoomIDGenerator{
		id: "room-test-001",
	}

	bus := eventbus.NewEventBus()
	t.Cleanup(bus.Close)

	createRoom, err := application.NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatal(err)
	}

	archiveRoom, err := application.NewArchiveRoom(
		repository,
		repository,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	roomHandler, err := NewRoomHandler(
		createRoom,
		archiveRoom,
		repository,
		clock,
		bus,
	)
	if err != nil {
		t.Fatal(err)
	}

	return NewRouter(roomHandler), repository, clock, bus
}

func TestRoomAPICreateGetDelete(t *testing.T) {
	handler, _, _, bus := newRoomAPITestHandler(t)

	subscription, err := bus.Subscribe(4)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	// Create room.

	createRequest := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/rooms",
		strings.NewReader(`{
        "name": "Equipe Alfa",
        "description": "Comunicação operacional"
    }`),
	)

	createResponse := httptest.NewRecorder()

	handler.ServeHTTP(createResponse, createRequest)

	if createResponse.Code != http.StatusCreated {
		t.Fatalf(
			"create status = %d, want %d",
			createResponse.Code,
			http.StatusCreated,
		)
	}

	var created createRoomResponse

	if err := json.NewDecoder(createResponse.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}

	if created.ID != "room-test-001" {
		t.Fatalf("unexpected room ID: %s", created.ID)
	}

	if created.Status != "open" {
		t.Fatalf("unexpected room status: %s", created.Status)
	}

	if created.Name != "Equipe Alfa" {
		t.Fatalf("unexpected room name: %s", created.Name)
	}

	if created.Description != "Comunicação operacional" {
		t.Fatalf("unexpected room description: %s", created.Description)
	}

	if got := createResponse.Header().Get("Location"); got !=
		"/api/v1/rooms/room-test-001" {
		t.Fatalf("unexpected Location header: %s", got)
	}

	// Get room.

	getRequest := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/rooms/"+created.ID,
		nil,
	)

	getResponse := httptest.NewRecorder()

	handler.ServeHTTP(getResponse, getRequest)

	if getResponse.Code != http.StatusOK {
		t.Fatalf(
			"get status = %d, want %d",
			getResponse.Code,
			http.StatusOK,
		)
	}

	var room roomResponse

	if err := json.NewDecoder(getResponse.Body).Decode(&room); err != nil {
		t.Fatal(err)
	}

	if room.ID != created.ID {
		t.Fatalf("unexpected room ID: %s", room.ID)
	}

	if room.Status != "open" {
		t.Fatalf("unexpected room status: %s", room.Status)
	}

	if room.Name != created.Name {
		t.Fatalf("unexpected room name: %s", room.Name)
	}

	if room.Description != created.Description {
		t.Fatalf("unexpected room description: %s", room.Description)
	}

	if len(room.Participants) != 0 {
		t.Fatalf("expected no participants, got %d", len(room.Participants))
	}

	// Close room.

	deleteRequest := httptest.NewRequest(
		http.MethodDelete,
		"/api/v1/rooms/"+created.ID,
		nil,
	)

	deleteResponse := httptest.NewRecorder()

	handler.ServeHTTP(deleteResponse, deleteRequest)

	if deleteResponse.Code != http.StatusNoContent {
		t.Fatalf(
			"delete status = %d, want %d",
			deleteResponse.Code,
			http.StatusNoContent,
		)
	}

	// Verify that the room no longer exists.

	// A sala deve continuar disponível para consulta após o arquivamento.
	getAfterArchive := httptest.NewRecorder()

	handler.ServeHTTP(
		getAfterArchive,
		httptest.NewRequest(
			http.MethodGet,
			"/api/v1/rooms/"+created.ID,
			nil,
		),
	)

	if getAfterArchive.Code != http.StatusOK {
		t.Fatalf(
			"get after archive status = %d, want %d",
			getAfterArchive.Code,
			http.StatusOK,
		)
	}

	var archived roomResponse

	if err := json.NewDecoder(
		getAfterArchive.Body,
	).Decode(&archived); err != nil {
		t.Fatal(err)
	}

	if archived.ID != created.ID {
		t.Fatalf("archived room ID = %q, want %q", archived.ID, created.ID)
	}

	if archived.Status != "archived" {
		t.Fatalf("status = %q, want archived", archived.Status)
	}

	if archived.ArchivedAt == nil {
		t.Fatal("expected archived_at to be returned")
	}
}

func TestRoomAPIDeleteRejectsNonEmptyRoom(t *testing.T) {
	handler, repository, clock, _ := newRoomAPITestHandler(t)

	// Create room.

	createResponse := httptest.NewRecorder()

	handler.ServeHTTP(
		createResponse,
		httptest.NewRequest(
			http.MethodPost,
			"/api/v1/rooms",
			strings.NewReader(`{
            "name": "Equipe Alfa",
            "description": "Sala de teste"
        }`),
		),
	)

	if createResponse.Code != http.StatusCreated {
		t.Fatalf("unexpected create status: %d", createResponse.Code)
	}

	// Add a participant directly to the domain aggregate.

	room, err := repository.FindByID(
		context.Background(),
		"room-test-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	participant, err := domain.NewParticipant(
		"terminal-001",
		"user-test-001",
		clock.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := room.AddParticipant(participant); err != nil {
		t.Fatal(err)
	}

	// Try to close the occupied room.

	deleteResponse := httptest.NewRecorder()

	handler.ServeHTTP(
		deleteResponse,
		httptest.NewRequest(
			http.MethodDelete,
			"/api/v1/rooms/room-test-001",
			nil,
		),
	)

	if deleteResponse.Code != http.StatusConflict {
		t.Fatalf(
			"delete status = %d, want %d",
			deleteResponse.Code,
			http.StatusConflict,
		)
	}

	var response errorResponse

	if err := json.NewDecoder(deleteResponse.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}

	if response.Error != "room_not_empty" {
		t.Fatalf("unexpected error code: %s", response.Error)
	}
}

func TestRoomAPIListReturnsSortedRooms(t *testing.T) {
	handler, repository, _, _ := newRoomAPITestHandler(t)

	for _, id := range []string{
		"room-c",
		"room-a",
		"room-b",
	} {
		room, err := domain.NewRoom(id)
		if err != nil {
			t.Fatal(err)
		}

		if err := repository.Create(context.Background(), room); err != nil {
			t.Fatal(err)
		}
	}

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/rooms",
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

	var rooms []roomResponse

	if err := json.NewDecoder(response.Body).Decode(&rooms); err != nil {
		t.Fatal(err)
	}

	expected := []string{
		"room-a",
		"room-b",
		"room-c",
	}

	if len(rooms) != len(expected) {
		t.Fatalf(
			"rooms count = %d, want %d",
			len(rooms),
			len(expected),
		)
	}

	for i, room := range rooms {
		if room.ID != expected[i] {
			t.Errorf(
				"rooms[%d].ID = %q, want %q",
				i,
				room.ID,
				expected[i],
			)
		}

		if room.Status != "open" {
			t.Errorf(
				"rooms[%d].Status = %q, want open",
				i,
				room.Status,
			)
		}
	}
}

func TestRoomAPIListReturnsEmptyArray(t *testing.T) {
	handler, _, _, _ := newRoomAPITestHandler(t)

	request := httptest.NewRequest(
		http.MethodGet,
		"/api/v1/rooms",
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

	var rooms []roomResponse

	if err := json.NewDecoder(response.Body).Decode(&rooms); err != nil {
		t.Fatal(err)
	}

	if rooms == nil {
		t.Fatal("expected empty JSON array, got nil")
	}

	if len(rooms) != 0 {
		t.Fatalf("rooms count = %d, want 0", len(rooms))
	}
}

func TestRoomAPICreateRejectsEmptyName(t *testing.T) {
	handler, _, _, _ := newRoomAPITestHandler(t)

	request := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/rooms",
		strings.NewReader(`{
            "name": "   ",
            "description": "Sala sem nome"
        }`),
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
}
