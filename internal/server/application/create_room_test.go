package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type createRoomTestRepository struct {
	room  *domain.Room
	err   error
	calls int
}

func (r *createRoomTestRepository) Create(
	ctx context.Context,
	room *domain.Room,
) error {
	r.calls++
	r.room = room
	return r.err
}

type createRoomTestIDGenerator struct {
	id    string
	err   error
	calls int
}

func (g *createRoomTestIDGenerator) NewID() (string, error) {
	g.calls++
	return g.id, g.err
}

type createRoomTestClock struct {
	now time.Time
}

func (c *createRoomTestClock) Now() time.Time {
	return c.now
}

func TestCreateRoom(t *testing.T) {
	now := time.Date(
		2026, time.December, 18,
		15, 0, 0, 0,
		time.FixedZone("UTC-4", -4*60*60),
	)

	repository := &createRoomTestRepository{}
	ids := &createRoomTestIDGenerator{id: "room-123"}
	clock := &createRoomTestClock{now: now}

	useCase, err := NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatalf("NewCreateRoom() error = %v", err)
	}

	result, err := useCase.Execute(
		context.Background(),
		CreateRoomCommand{
			Name:        "  Equipe Alfa  ",
			Description: "  Comunicação operacional  ",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.RoomID != "room-123" {
		t.Fatalf("RoomID = %q, want %q", result.RoomID, "room-123")
	}

	if result.Name != "Equipe Alfa" {
		t.Fatalf("Name = %q, want %q", result.Name, "Equipe Alfa")
	}

	if result.Description != "Comunicação operacional" {
		t.Fatalf(
			"Description = %q, want %q",
			result.Description,
			"Comunicação operacional",
		)
	}

	if repository.calls != 1 {
		t.Fatalf("repository calls = %d, want 1", repository.calls)
	}

	if repository.room == nil {
		t.Fatal("expected room to be persisted")
	}

	if repository.room.Name() != "Equipe Alfa" {
		t.Fatalf("persisted room name = %q", repository.room.Name())
	}

	if repository.room.Description() != "Comunicação operacional" {
		t.Fatalf(
			"persisted room description = %q",
			repository.room.Description(),
		)
	}

	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(result.Events))
	}

	if _, ok := result.Events[0].(RoomCreated); !ok {
		t.Fatalf("unexpected event type: %T", result.Events[0])
	}
}

func TestCreateRoomAllowsEmptyDescription(t *testing.T) {
	repository := &createRoomTestRepository{}
	ids := &createRoomTestIDGenerator{id: "room-123"}
	clock := &createRoomTestClock{
		now: time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC),
	}

	useCase, err := NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := useCase.Execute(
		context.Background(),
		CreateRoomCommand{
			Name: "Equipe Alfa",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.Description != "" {
		t.Fatalf("Description = %q, want empty", result.Description)
	}
}

func TestCreateRoomRejectsEmptyName(t *testing.T) {
	repository := &createRoomTestRepository{}
	ids := &createRoomTestIDGenerator{id: "room-123"}
	clock := &createRoomTestClock{
		now: time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC),
	}

	useCase, err := NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		CreateRoomCommand{
			Name: "   ",
		},
	)

	if !errors.Is(err, domain.ErrInvalidRoomName) {
		t.Fatalf("error = %v, want ErrInvalidRoomName", err)
	}

	if ids.calls != 0 {
		t.Fatalf("ID generator calls = %d, want 0", ids.calls)
	}

	if repository.calls != 0 {
		t.Fatalf("repository calls = %d, want 0", repository.calls)
	}
}

func TestCreateRoomRejectsCanceledContext(t *testing.T) {
	repository := &createRoomTestRepository{}
	ids := &createRoomTestIDGenerator{id: "room-123"}
	clock := &createRoomTestClock{
		now: time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC),
	}

	useCase, err := NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = useCase.Execute(ctx, CreateRoomCommand{
		Name: "Equipe Alfa",
	})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}

	if ids.calls != 0 || repository.calls != 0 {
		t.Fatal("dependencies should not be called with canceled context")
	}
}

func TestCreateRoomRejectsInvalidClock(t *testing.T) {
	repository := &createRoomTestRepository{}
	ids := &createRoomTestIDGenerator{id: "room-123"}
	clock := &createRoomTestClock{}

	useCase, err := NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		CreateRoomCommand{Name: "Equipe Alfa"},
	)

	if !errors.Is(err, domain.ErrInvalidTime) {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}

	if ids.calls != 0 || repository.calls != 0 {
		t.Fatal("dependencies should not be called with invalid clock")
	}
}

func TestCreateRoomWrapsIDGenerationError(t *testing.T) {
	expectedErr := errors.New("generator unavailable")

	repository := &createRoomTestRepository{}
	ids := &createRoomTestIDGenerator{err: expectedErr}
	clock := &createRoomTestClock{
		now: time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC),
	}

	useCase, err := NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		CreateRoomCommand{Name: "Equipe Alfa"},
	)

	if !errors.Is(err, ErrIDGeneration) {
		t.Fatalf("error = %v, want ErrIDGeneration", err)
	}

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want wrapped generator error", err)
	}

	if repository.calls != 0 {
		t.Fatalf("repository calls = %d, want 0", repository.calls)
	}
}

func TestCreateRoomReturnsPersistenceError(t *testing.T) {
	expectedErr := errors.New("database unavailable")

	repository := &createRoomTestRepository{err: expectedErr}
	ids := &createRoomTestIDGenerator{id: "room-123"}
	clock := &createRoomTestClock{
		now: time.Date(2026, 12, 18, 15, 0, 0, 0, time.UTC),
	}

	useCase, err := NewCreateRoom(repository, ids, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		CreateRoomCommand{Name: "Equipe Alfa"},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want persistence error", err)
	}

	if repository.calls != 1 {
		t.Fatalf("repository calls = %d, want 1", repository.calls)
	}
}
