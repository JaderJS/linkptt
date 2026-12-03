package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeRoomDB struct {
	mu    sync.Mutex
	rooms map[string]struct{}
}

func newFakeRoomDB() *fakeRoomDB {
	return &fakeRoomDB{
		rooms: make(map[string]struct{}),
	}
}

func (db *fakeRoomDB) Exec(
	ctx context.Context,
	sql string,
	args ...any,
) (pgconn.CommandTag, error) {
	if err := ctx.Err(); err != nil {
		return pgconn.NewCommandTag(""), err
	}

	if len(args) != 1 {
		return pgconn.NewCommandTag(""), errors.New("invalid arguments")
	}

	roomID, ok := args[0].(string)
	if !ok {
		return pgconn.NewCommandTag(""), errors.New("invalid room ID")
	}

	db.mu.Lock()
	defer db.mu.Unlock()

	switch {
	case strings.HasPrefix(strings.TrimSpace(sql), "INSERT INTO rooms"):
		if _, exists := db.rooms[roomID]; exists {
			return pgconn.NewCommandTag(""), &pgconn.PgError{
				Code: "23505",
			}
		}

		db.rooms[roomID] = struct{}{}

		return pgconn.NewCommandTag("INSERT 0 1"), nil

	case strings.HasPrefix(strings.TrimSpace(sql), "DELETE FROM rooms"):
		if _, exists := db.rooms[roomID]; !exists {
			return pgconn.NewCommandTag("DELETE 0"), nil
		}

		delete(db.rooms, roomID)

		return pgconn.NewCommandTag("DELETE 1"), nil

	default:
		return pgconn.NewCommandTag(""), fmt.Errorf("unexpected query: %s", sql)
	}
}

func (db *fakeRoomDB) QueryRow(
	ctx context.Context,
	sql string,
	args ...any,
) pgx.Row {
	if err := ctx.Err(); err != nil {
		return fakeRoomRow{err: err}
	}

	if len(args) != 1 {
		return fakeRoomRow{err: errors.New("invalid arguments")}
	}

	roomID, ok := args[0].(string)
	if !ok {
		return fakeRoomRow{err: errors.New("invalid room ID")}
	}

	db.mu.Lock()
	defer db.mu.Unlock()

	if _, exists := db.rooms[roomID]; !exists {
		return fakeRoomRow{err: pgx.ErrNoRows}
	}

	return fakeRoomRow{id: roomID}
}

type fakeRoomRow struct {
	id  string
	err error
}

func (row fakeRoomRow) Scan(dest ...any) error {
	if row.err != nil {
		return row.err
	}

	if len(dest) != 1 {
		return errors.New("invalid scan destination")
	}

	target, ok := dest[0].(*string)
	if !ok {
		return errors.New("invalid scan type")
	}

	*target = row.id

	return nil
}

func mustCreateTestRoom(t *testing.T, id string) *domain.Room {
	t.Helper()

	room, err := domain.NewRoom(id)
	if err != nil {
		t.Fatalf("could not create room: %v", err)
	}

	return room
}

func TestRoomRepositoryCreateAndFind(t *testing.T) {
	db := newFakeRoomDB()

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatalf("NewRoomRepository() error = %v", err)
	}

	room := mustCreateTestRoom(t, "room-1")

	if err := repository.Create(context.Background(), room); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	found, err := repository.FindByID(context.Background(), "room-1")
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}

	if found != room {
		t.Fatal("FindByID() returned a different room instance")
	}
}

func TestRoomRepositoryRebuildsPersistedRoom(t *testing.T) {
	db := newFakeRoomDB()
	db.rooms["room-1"] = struct{}{}

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatalf("NewRoomRepository() error = %v", err)
	}

	first, err := repository.FindByID(context.Background(), "room-1")
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}

	second, err := repository.FindByID(context.Background(), "room-1")
	if err != nil {
		t.Fatalf("FindByID() second call error = %v", err)
	}

	if first != second {
		t.Fatal("repository created multiple instances for the same room")
	}

	if first.ID() != "room-1" {
		t.Fatalf("unexpected room ID: %s", first.ID())
	}
}

func TestRoomRepositoryRejectsDuplicateRoom(t *testing.T) {
	db := newFakeRoomDB()

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatalf("NewRoomRepository() error = %v", err)
	}

	db.rooms["room-1"] = struct{}{}

	room := mustCreateTestRoom(t, "room-1")

	err = repository.Create(context.Background(), room)
	if !errors.Is(err, ErrRoomAlreadyExists) {
		t.Fatalf("expected ErrRoomAlreadyExists, got %v", err)
	}
}

func TestRoomRepositoryDeleteRequiresClosedRoom(t *testing.T) {
	db := newFakeRoomDB()

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatalf("NewRoomRepository() error = %v", err)
	}

	room := mustCreateTestRoom(t, "room-1")

	if err := repository.Create(context.Background(), room); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	err = repository.Delete(context.Background(), "room-1", room)
	if !errors.Is(err, ErrRoomNotClosed) {
		t.Fatalf("expected ErrRoomNotClosed, got %v", err)
	}
}

func TestRoomRepositoryDeleteAndFindMissing(t *testing.T) {
	db := newFakeRoomDB()

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatalf("NewRoomRepository() error = %v", err)
	}

	room := mustCreateTestRoom(t, "room-1")

	if err := repository.Create(context.Background(), room); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if err := room.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	if err := repository.Delete(context.Background(), "room-1", room); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}

	_, err = repository.FindByID(context.Background(), "room-1")
	if !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("expected ErrRoomNotFound, got %v", err)
	}
}

func TestRoomRepositoryRejectsDifferentRoomInstance(t *testing.T) {
	db := newFakeRoomDB()

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatalf("NewRoomRepository() error = %v", err)
	}

	room := mustCreateTestRoom(t, "room-1")
	anotherRoom := mustCreateTestRoom(t, "room-1")

	if err := repository.Create(context.Background(), room); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	err = repository.Delete(context.Background(), "room-1", anotherRoom)
	if !errors.Is(err, ErrRoomIdentityMismatch) {
		t.Fatalf("expected ErrRoomIdentityMismatch, got %v", err)
	}
}
