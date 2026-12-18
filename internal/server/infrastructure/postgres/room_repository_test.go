package postgres

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type fakePersistedRoom struct {
	id          string
	name        string
	description string
	archivedAt  *time.Time
}

type fakeRoomRows struct {
	pgx.Rows

	rooms  []fakePersistedRoom
	index  int
	err    error
	closed bool
}

var _ pgx.Rows = (*fakeRoomRows)(nil)

type fakeRoomDB struct {
	mu      sync.Mutex
	rooms   map[string]struct{}
	records map[string]fakePersistedRoom
}

func newFakeRoomDB() *fakeRoomDB {
	return &fakeRoomDB{
		rooms:   make(map[string]struct{}),
		records: make(map[string]fakePersistedRoom),
	}
}

// persistedRoom also supports tests that seed db.rooms directly.
func (db *fakeRoomDB) persistedRoom(roomID string) fakePersistedRoom {
	if room, exists := db.records[roomID]; exists {
		return room
	}

	return fakePersistedRoom{
		id:   roomID,
		name: roomID,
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
	if r.index+1 >= len(r.rooms) {
		return false
	}

	r.index++
	return true
}

func scanFakeRoom(room fakePersistedRoom, dest ...any) error {
	if len(dest) != 4 {
		return errors.New("invalid scan destination")
	}

	id, ok := dest[0].(*string)
	if !ok {
		return errors.New("invalid room ID destination")
	}

	name, ok := dest[1].(*string)
	if !ok {
		return errors.New("invalid room name destination")
	}

	description, ok := dest[2].(*string)
	if !ok {
		return errors.New("invalid room description destination")
	}

	archivedAt, ok := dest[3].(*pgtype.Timestamptz)
	if !ok {
		return errors.New("invalid archive timestamp destination")
	}

	*id = room.id
	*name = room.name
	*description = room.description
	*archivedAt = pgtype.Timestamptz{}

	if room.archivedAt != nil {
		*archivedAt = pgtype.Timestamptz{
			Time:  *room.archivedAt,
			Valid: true,
		}
	}

	return nil
}

func (r *fakeRoomRows) Scan(dest ...any) error {
	if r.index < 0 || r.index >= len(r.rooms) {
		return errors.New("no current row")
	}

	return scanFakeRoom(r.rooms[r.index], dest...)
}

func (r *fakeRoomRows) Values() ([]any, error) {
	if r.index < 0 || r.index >= len(r.rooms) {
		return nil, errors.New("no current row")
	}

	room := r.rooms[r.index]
	var archivedAt any
	if room.archivedAt != nil {
		archivedAt = *room.archivedAt
	}

	return []any{
		room.id,
		room.name,
		room.description,
		archivedAt,
	}, nil
}

func (r *fakeRoomRows) RawValues() [][]byte {
	if r.index < 0 || r.index >= len(r.rooms) {
		return nil
	}

	room := r.rooms[r.index]
	archivedAt := []byte(nil)
	if room.archivedAt != nil {
		archivedAt = []byte(room.archivedAt.UTC().Format(time.RFC3339Nano))
	}

	return [][]byte{
		[]byte(room.id),
		[]byte(room.name),
		[]byte(room.description),
		archivedAt,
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

	sql = strings.TrimSpace(sql)

	switch {
	case strings.HasPrefix(sql, "INSERT INTO rooms"):
		if len(args) != 3 {
			return pgconn.NewCommandTag(""), errors.New("invalid insert arguments")
		}

		roomID, ok := args[0].(string)
		if !ok {
			return pgconn.NewCommandTag(""), errors.New("invalid room ID")
		}

		name, ok := args[1].(string)
		if !ok {
			return pgconn.NewCommandTag(""), errors.New("invalid room name")
		}

		description, ok := args[2].(string)
		if !ok {
			return pgconn.NewCommandTag(""), errors.New("invalid room description")
		}

		db.mu.Lock()
		defer db.mu.Unlock()

		if _, exists := db.rooms[roomID]; exists {
			return pgconn.NewCommandTag(""), &pgconn.PgError{Code: "23505"}
		}

		db.rooms[roomID] = struct{}{}
		db.records[roomID] = fakePersistedRoom{
			id:          roomID,
			name:        name,
			description: description,
		}

		return pgconn.NewCommandTag("INSERT 0 1"), nil

	case strings.HasPrefix(sql, "UPDATE rooms"):
		if len(args) != 2 {
			return pgconn.NewCommandTag(""), errors.New("invalid update arguments")
		}

		roomID, ok := args[0].(string)
		if !ok {
			return pgconn.NewCommandTag(""), errors.New("invalid room ID")
		}

		archivedAt, ok := args[1].(time.Time)
		if !ok {
			return pgconn.NewCommandTag(""), errors.New("invalid archive timestamp")
		}

		db.mu.Lock()
		defer db.mu.Unlock()

		if _, exists := db.rooms[roomID]; !exists {
			return pgconn.NewCommandTag("UPDATE 0"), nil
		}

		room := db.persistedRoom(roomID)
		if room.archivedAt == nil {
			archiveTime := archivedAt.UTC()
			room.archivedAt = &archiveTime
		}
		db.records[roomID] = room

		return pgconn.NewCommandTag("UPDATE 1"), nil

	case strings.HasPrefix(sql, "DELETE FROM rooms"):
		if len(args) != 1 {
			return pgconn.NewCommandTag(""), errors.New("invalid delete arguments")
		}

		roomID, ok := args[0].(string)
		if !ok {
			return pgconn.NewCommandTag(""), errors.New("invalid room ID")
		}

		db.mu.Lock()
		defer db.mu.Unlock()

		if _, exists := db.rooms[roomID]; !exists {
			return pgconn.NewCommandTag("DELETE 0"), nil
		}

		delete(db.rooms, roomID)
		delete(db.records, roomID)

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
		"SELECT id, name, description, archived_at FROM rooms",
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

	rooms := make([]fakePersistedRoom, 0, len(ids))
	for _, roomID := range ids {
		rooms = append(rooms, db.persistedRoom(roomID))
	}

	return &fakeRoomRows{
		rooms: rooms,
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

	if !strings.HasPrefix(
		strings.TrimSpace(sql),
		"SELECT id, name, description, archived_at FROM rooms",
	) {
		return fakeRoomRow{
			err: fmt.Errorf("unexpected query: %s", sql),
		}
	}

	if len(args) != 1 {
		return fakeRoomRow{err: errors.New("invalid query arguments")}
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

	return fakeRoomRow{
		room: db.persistedRoom(roomID),
	}
}

type fakeRoomRow struct {
	room fakePersistedRoom
	err  error
}

func (row fakeRoomRow) Scan(dest ...any) error {
	if row.err != nil {
		return row.err
	}

	return scanFakeRoom(row.room, dest...)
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

func TestRoomRepositoryPersistsMetadataAndArchive(t *testing.T) {
	db := newFakeRoomDB()

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	room, err := domain.NewRoomWithMetadata(
		"room-001",
		"Equipe de campo",
		"Canal operacional",
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	if err := repository.Create(ctx, room); err != nil {
		t.Fatal(err)
	}

	archiveTime := time.Date(
		2026,
		time.December,
		18,
		14,
		30,
		0,
		0,
		time.FixedZone("test", -4*60*60),
	)

	if err := room.Archive(archiveTime); err != nil {
		t.Fatal(err)
	}

	if err := repository.PersistArchive(ctx, room.ID(), room); err != nil {
		t.Fatal(err)
	}

	// Um novo repositório simula a reconstrução após reiniciar o servidor.
	restartedRepository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	restored, err := restartedRepository.FindByID(ctx, "room-001")
	if err != nil {
		t.Fatal(err)
	}

	if restored.Name() != "Equipe de campo" {
		t.Fatalf("Name = %q", restored.Name())
	}

	if restored.Description() != "Canal operacional" {
		t.Fatalf("Description = %q", restored.Description())
	}

	if !restored.IsArchived() {
		t.Fatal("restored room must be archived")
	}

	if !restored.IsClosed() {
		t.Fatal("restored archived room must be closed")
	}

	restoredArchiveTime := restored.ArchivedAt()
	if restoredArchiveTime == nil {
		t.Fatal("expected restored archive timestamp")
	}

	if !restoredArchiveTime.Equal(archiveTime.UTC()) {
		t.Fatalf(
			"ArchivedAt = %v, want %v",
			restoredArchiveTime,
			archiveTime.UTC(),
		)
	}
}

func TestRoomRepositoryFindAllRestoresArchivedRooms(t *testing.T) {
	db := newFakeRoomDB()
	db.rooms["room-archived"] = struct{}{}

	archiveTime := time.Date(
		2026,
		time.December,
		18,
		15,
		0,
		0,
		0,
		time.UTC,
	)
	db.records["room-archived"] = fakePersistedRoom{
		id:          "room-archived",
		name:        "Sala arquivada",
		description: "Histórico preservado",
		archivedAt:  &archiveTime,
	}

	repository, err := NewRoomRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	rooms, err := repository.FindAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	if len(rooms) != 1 {
		t.Fatalf("rooms count = %d, want 1", len(rooms))
	}

	if !rooms[0].IsArchived() || !rooms[0].IsClosed() {
		t.Fatal("FindAll must restore archived room as closed")
	}

	if rooms[0].Name() != "Sala arquivada" {
		t.Fatalf("Name = %q, want Sala arquivada", rooms[0].Name())
	}
}
