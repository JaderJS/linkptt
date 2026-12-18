package application

import (
	"context"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type archiveRoomTestClock struct {
	now time.Time
}

func (c archiveRoomTestClock) Now() time.Time {
	return c.now
}

type archiveRoomRepositoryStub struct {
	rooms     map[string]*domain.Room
	persisted map[string]time.Time
}

func (r *archiveRoomRepositoryStub) FindByID(
	ctx context.Context,
	roomID string,
) (*domain.Room, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return r.rooms[roomID], nil
}

func (r *archiveRoomRepositoryStub) FindAll(
	ctx context.Context,
) ([]*domain.Room, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	result := make([]*domain.Room, 0, len(r.rooms))
	for _, room := range r.rooms {
		result = append(result, room)
	}

	return result, nil
}

func (r *archiveRoomRepositoryStub) PersistArchive(
	ctx context.Context,
	roomID string,
	expected *domain.Room,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	current, exists := r.rooms[roomID]
	if !exists {
		return ErrRoomNotFound
	}

	if current != expected {
		return domain.ErrInvalidRoomID
	}

	archivedAt := expected.ArchivedAt()
	if archivedAt == nil {
		return domain.ErrInvalidTime
	}

	if r.persisted == nil {
		r.persisted = make(map[string]time.Time)
	}

	r.persisted[roomID] = *archivedAt

	return nil
}

func TestArchiveRoom(t *testing.T) {
	now := time.Date(
		2026,
		time.December,
		18,
		15,
		0,
		0,
		0,
		time.UTC,
	)

	room, err := domain.NewRoom("room-001")
	if err != nil {
		t.Fatal(err)
	}

	repository := &archiveRoomRepositoryStub{
		rooms: map[string]*domain.Room{
			"room-001": room,
		},
	}

	useCase, err := NewArchiveRoom(
		repository,
		repository,
		archiveRoomTestClock{now: now},
	)
	if err != nil {
		t.Fatal(err)
	}

	result, err := useCase.Execute(
		context.Background(),
		ArchiveRoomCommand{
			RoomID: "room-001",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.RoomID != "room-001" {
		t.Fatalf("RoomID = %q, want room-001", result.RoomID)
	}

	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(result.Events))
	}

	if result.Events[0].Type() != EventRoomArchived {
		t.Fatalf(
			"event type = %s, want %s",
			result.Events[0].Type(),
			EventRoomArchived,
		)
	}

	if !room.IsArchived() {
		t.Fatal("room must be archived")
	}

	if !room.IsClosed() {
		t.Fatal("archived room must be closed")
	}

	if persistedAt, exists := repository.persisted["room-001"]; !exists ||
		!persistedAt.Equal(now) {
		t.Fatal("archive timestamp was not persisted correctly")
	}

	// Repetir o comando não deve publicar outro evento.
	retry, err := useCase.Execute(
		context.Background(),
		ArchiveRoomCommand{
			RoomID: "room-001",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(retry.Events) != 0 {
		t.Fatal("repeated archive must not emit another event")
	}
}

func TestArchiveRoomRejectsOccupiedRoom(t *testing.T) {
	now := time.Date(
		2026,
		time.December,
		18,
		15,
		0,
		0,
		0,
		time.UTC,
	)

	room, err := domain.NewRoom("room-001")
	if err != nil {
		t.Fatal(err)
	}

	participant, err := domain.NewParticipant(
		"terminal-001",
		"user-001",
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := room.AddParticipant(participant); err != nil {
		t.Fatal(err)
	}

	repository := &archiveRoomRepositoryStub{
		rooms: map[string]*domain.Room{
			"room-001": room,
		},
	}

	useCase, err := NewArchiveRoom(
		repository,
		repository,
		archiveRoomTestClock{now: now},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		ArchiveRoomCommand{
			RoomID: "room-001",
		},
	)

	if err != domain.ErrRoomNotEmpty {
		t.Fatalf("error = %v, want ErrRoomNotEmpty", err)
	}

	if room.IsArchived() {
		t.Fatal("occupied room must not be archived")
	}

	if len(repository.persisted) != 0 {
		t.Fatal("occupied room must not be persisted as archived")
	}
}

func TestArchiveRoomReturnsNotFound(t *testing.T) {
	repository := &archiveRoomRepositoryStub{
		rooms: make(map[string]*domain.Room),
	}

	useCase, err := NewArchiveRoom(
		repository,
		repository,
		archiveRoomTestClock{
			now: time.Date(2026, time.December, 18, 15, 0, 0, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		ArchiveRoomCommand{
			RoomID: "unknown-room",
		},
	)

	if err != ErrRoomNotFound {
		t.Fatalf("error = %v, want ErrRoomNotFound", err)
	}
}
