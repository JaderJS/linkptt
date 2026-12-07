package memory

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

func createTestRoom(t *testing.T, id string) *domain.Room {
	t.Helper()

	room, err := domain.NewRoom(id)
	if err != nil {
		t.Fatalf("NewRoom() error = %v", err)
	}

	return room
}

func TestRoomRepositoryCreateAndFind(t *testing.T) {
	repository := NewRoomRepository()
	ctx := context.Background()

	want := createTestRoom(t, "room-001")

	if err := repository.Create(ctx, want); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	got, err := repository.FindByID(ctx, "room-001")
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}

	if got != want {
		t.Fatal("repository returned a different room instance")
	}
}

func TestRoomRepositoryCreateRejectsDuplicate(t *testing.T) {
	repository := NewRoomRepository()
	ctx := context.Background()

	first := createTestRoom(t, "room-001")
	second := createTestRoom(t, "room-001")

	if err := repository.Create(ctx, first); err != nil {
		t.Fatal(err)
	}

	err := repository.Create(ctx, second)

	if !errors.Is(err, ErrRoomAlreadyExists) {
		t.Fatalf(
			"expected ErrRoomAlreadyExists, got %v",
			err,
		)
	}

	got, err := repository.FindByID(ctx, "room-001")
	if err != nil {
		t.Fatal(err)
	}

	if got != first {
		t.Fatal("existing room must not be overwritten")
	}
}

func TestRoomRepositoryFindMissingRoom(t *testing.T) {
	repository := NewRoomRepository()

	got, err := repository.FindByID(
		context.Background(),
		"unknown-room",
	)

	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}

	if got != nil {
		t.Fatal("expected nil room for unknown identifier")
	}
}

func TestRoomRepositoryRejectsInvalidInputs(t *testing.T) {
	repository := NewRoomRepository()
	ctx := context.Background()

	tests := []struct {
		name string
		run  func() error
		want error
	}{
		{
			name: "nil room",
			run: func() error {
				return repository.Create(ctx, nil)
			},
			want: ErrInvalidRoom,
		},
		{
			name: "empty lookup identifier",
			run: func() error {
				_, err := repository.FindByID(ctx, " ")
				return err
			},
			want: domain.ErrInvalidRoomID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.run()

			if !errors.Is(err, tt.want) {
				t.Fatalf(
					"expected %v, got %v",
					tt.want,
					err,
				)
			}
		})
	}
}

func TestRoomRepositoryRespectsCanceledContext(t *testing.T) {
	repository := NewRoomRepository()
	room := createTestRoom(t, "room-001")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := repository.Create(ctx, room)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	_, err = repository.FindByID(ctx, "room-001")

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestRoomRepositoryConcurrentCreate(t *testing.T) {
	repository := NewRoomRepository()
	ctx := context.Background()

	const totalRooms = 100

	var (
		wg      sync.WaitGroup
		created atomic.Int32
	)

	for i := range totalRooms {
		wg.Add(1)

		go func(index int) {
			defer wg.Done()

			roomID := fmt.Sprintf("room-%03d", index)
			room := createTestRoom(t, roomID)

			if err := repository.Create(ctx, room); err != nil {
				t.Errorf("Create() error = %v", err)
				return
			}

			created.Add(1)
		}(i)
	}

	wg.Wait()

	if got := created.Load(); got != totalRooms {
		t.Fatalf(
			"created rooms = %d, want %d",
			got,
			totalRooms,
		)
	}
}

func TestRoomRepositoryConcurrentDuplicateCreate(t *testing.T) {
	repository := NewRoomRepository()
	ctx := context.Background()

	const attempts = 100

	var (
		wg      sync.WaitGroup
		created atomic.Int32
	)

	for range attempts {
		wg.Add(1)

		go func() {
			defer wg.Done()

			room, err := domain.NewRoom("shared-room")
			if err != nil {
				t.Error(err)
				return
			}

			err = repository.Create(ctx, room)

			switch {
			case err == nil:
				created.Add(1)

			case errors.Is(err, ErrRoomAlreadyExists):
				// Expected outcome.

			default:
				t.Errorf("unexpected Create() error: %v", err)
			}
		}()
	}

	wg.Wait()

	if got := created.Load(); got != 1 {
		t.Fatalf("successful creations = %d, want 1", got)
	}
}

func TestRoomRepositoryFindAllReturnsSortedRooms(t *testing.T) {
	repository := NewRoomRepository()
	ctx := context.Background()

	for _, id := range []string{"room-c", "room-a", "room-b"} {
		room := createTestRoom(t, id)

		if err := repository.Create(ctx, room); err != nil {
			t.Fatal(err)
		}
	}

	rooms, err := repository.FindAll(ctx)
	if err != nil {
		t.Fatalf("FindAll() error = %v", err)
	}

	if len(rooms) != 3 {
		t.Fatalf("rooms count = %d, want 3", len(rooms))
	}

	expected := []string{"room-a", "room-b", "room-c"}

	for i, room := range rooms {
		if room.ID() != expected[i] {
			t.Errorf(
				"rooms[%d].ID() = %q, want %q",
				i,
				room.ID(),
				expected[i],
			)
		}
	}
}

func TestRoomRepositoryFindAllReturnsEmptySlice(t *testing.T) {
	repository := NewRoomRepository()

	rooms, err := repository.FindAll(context.Background())
	if err != nil {
		t.Fatalf("FindAll() error = %v", err)
	}

	if rooms == nil {
		t.Fatal("FindAll() returned nil, want empty slice")
	}

	if len(rooms) != 0 {
		t.Fatalf("rooms count = %d, want 0", len(rooms))
	}
}

func TestRoomRepositoryFindAllRespectsCanceledContext(t *testing.T) {
	repository := NewRoomRepository()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := repository.FindAll(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
