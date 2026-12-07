package postgres

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeRoomRows struct {
	pgx.Rows // Completa a interface pgx.Rows.

	ids    []string
	index  int
	err    error
	closed bool
}

var _ pgx.Rows = (*fakeRoomRows)(nil)

type fakeRoomDB struct {
	mu    sync.Mutex
	rooms map[string]struct{}
}

func newFakeRoomDB() *fakeRoomDB {
	return &fakeRoomDB{
		rooms: make(map[string]struct{}),
	}
}

func (r *fakeRoomRows) Close() {
	r.closed = true
}

func (r *fakeRoomRows) Err() error {
	return r.err
}

func (r *fakeRoomRows) CommandTag() pgconn.CommandTag {
	return pgconn.NewCommandTag("SELECT")
}

func (r *fakeRoomRows) FieldDescriptions() []pgconn.FieldDescription {
	return nil
}

func (r *fakeRoomRows) Next() bool {
	if r.index+1 >= len(r.ids) {
		return false
	}

	r.index++
	return true
}

func (r *fakeRoomRows) Scan(dest ...any) error {
	if r.index < 0 || r.index >= len(r.ids) {
		return errors.New("no current row")
	}

	if len(dest) != 1 {
		return errors.New("invalid scan destination")
	}

	target, ok := dest[0].(*string)
	if !ok {
		return errors.New("invalid scan type")
	}

	*target = r.ids[r.index]

	return nil
}

func (r *fakeRoomRows) Values() ([]any, error) {
	if r.index < 0 || r.index >= len(r.ids) {
		return nil, errors.New("no current row")
	}

	return []any{r.ids[r.index]}, nil
}

func (r *fakeRoomRows) RawValues() [][]byte {
	if r.index < 0 || r.index >= len(r.ids) {
		return nil
	}

	return [][]byte{
		[]byte(r.ids[r.index]),
	}
}

func (r *fakeRoomRows) Conn() *pgx.Conn {
	return nil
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

func (db *fakeRoomDB) Query(
	ctx context.Context,
	sql string,
	args ...any,
) (pgx.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if len(args) != 0 {
		return nil, errors.New("unexpected query arguments")
	}

	if !strings.HasPrefix(
		strings.TrimSpace(sql),
		"SELECT id FROM rooms",
	) {
		return nil, fmt.Errorf("unexpected query: %s", sql)
	}

	db.mu.Lock()
	defer db.mu.Unlock()

	ids := make([]string, 0, len(db.rooms))

	for roomID := range db.rooms {
		ids = append(ids, roomID)
	}

	sort.Strings(ids)

	return &fakeRoomRows{
		ids:   ids,
		index: -1,
	}, nil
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

func TestRoomRepositoryFindAllReturnsSortedRooms(t *testing.T) {
	db := newFakeRoomDB()

	db.rooms["room-c"] = struct{}{}
	db.rooms["room-a"] = struct{}{}
	db.rooms["room-b"] = struct{}{}

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	rooms, err := repository.FindAll(context.Background())
	if err != nil {
		t.Fatalf("FindAll() error = %v", err)
	}

	expected := []string{"room-a", "room-b", "room-c"}

	if len(rooms) != len(expected) {
		t.Fatalf("rooms count = %d, want %d", len(rooms), len(expected))
	}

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

	// A segunda consulta deve reutilizar os agregados em cache.
	again, err := repository.FindAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	for i := range rooms {
		if rooms[i] != again[i] {
			t.Errorf("room %q was not reused from cache", rooms[i].ID())
		}
	}
}

func TestRoomRepositoryFindAllReturnsEmptySlice(t *testing.T) {
	repository, err := NewRoomRepository(newFakeRoomDB())
	if err != nil {
		t.Fatal(err)
	}

	rooms, err := repository.FindAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if rooms == nil || len(rooms) != 0 {
		t.Fatalf("expected empty non-nil slice, got %#v", rooms)
	}
}

func TestRoomRepositoryFindAllRespectsCanceledContext(t *testing.T) {
	repository, err := NewRoomRepository(newFakeRoomDB())
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = repository.FindAll(ctx)

	if !errors.Is(err, ErrInvalidContext) {
		t.Fatalf("error = %v, want ErrInvalidContext", err)
	}
}
