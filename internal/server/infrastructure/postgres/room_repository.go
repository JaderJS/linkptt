package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

var (
	ErrNilDatabase          = errors.New("postgres: database connection is nil")
	ErrInvalidRoom          = errors.New("postgres: invalid room")
	ErrInvalidContext       = errors.New("postgres: invalid context")
	ErrRoomAlreadyExists    = errors.New("postgres: room already exists")
	ErrRoomNotFound         = errors.New("postgres: room not found")
	ErrRoomIdentityMismatch = errors.New("postgres: room identity mismatch")
	ErrRoomNotClosed        = errors.New("postgres: room is not closed")
	ErrRoomNotArchived      = errors.New("postgres: room is not archived")
)

// DBTX representa as operações de banco necessárias ao repositório.
// *pgxpool.Pool implementa esta interface.
type DBTX interface {
	Exec(
		ctx context.Context,
		sql string,
		arguments ...any,
	) (pgconn.CommandTag, error)

	QueryRow(
		ctx context.Context,
		sql string,
		args ...any,
	) pgx.Row

	Query(
		ctx context.Context,
		sql string,
		args ...any,
	) (pgx.Rows, error)
}

// RoomRepository persiste a identidade das salas no PostgreSQL
// e mantém suas instâncias de domínio em memória.
type RoomRepository struct {
	db DBTX

	mu    sync.RWMutex
	rooms map[string]*domain.Room
}

func NewRoomRepository(db DBTX) (*RoomRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}

	return &RoomRepository{
		db:    db,
		rooms: make(map[string]*domain.Room),
	}, nil
}

func validateRoomRepositoryContext(ctx context.Context) error {
	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidContext, err)
	}

	return nil
}

func (r *RoomRepository) Create(
	ctx context.Context,
	room *domain.Room,
) error {
	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	if room == nil || strings.TrimSpace(room.ID()) == "" {
		return ErrInvalidRoom
	}

	roomID := room.ID()

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.rooms[roomID]; exists {
		return fmt.Errorf("%w: %s", ErrRoomAlreadyExists, roomID)
	}

	_, err := r.db.Exec(
		ctx,
		`INSERT INTO rooms (id, name, description) VALUES ($1, $2, $3)`,
		roomID,
		room.Name(),
		room.Description(),
	)
	if err != nil {
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf("%w: %s", ErrRoomAlreadyExists, roomID)
		}

		return fmt.Errorf("postgres: create room %q: %w", roomID, err)
	}

	r.rooms[roomID] = room

	return nil
}

func (r *RoomRepository) FindByID(
	ctx context.Context,
	roomID string,
) (*domain.Room, error) {
	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	if strings.TrimSpace(roomID) == "" {
		return nil, ErrInvalidRoom
	}

	// O lock exclusivo garante que duas consultas simultâneas
	// não criem instâncias diferentes da mesma sala.
	r.mu.Lock()
	defer r.mu.Unlock()

	if room, exists := r.rooms[roomID]; exists {
		return room, nil
	}

	var (
		persistedID string
		name        string
		description string
		archivedAt  pgtype.Timestamptz
	)

	err := r.db.QueryRow(
		ctx,
		`SELECT id, name, description, archived_at FROM rooms WHERE id = $1`,
		roomID,
	).Scan(&persistedID, &name, &description, &archivedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrRoomNotFound, roomID)
	}

	if err != nil {
		return nil, fmt.Errorf("postgres: find room %q: %w", roomID, err)
	}

	// Reconstrói somente o estado persistente.
	// Participantes e floor lease começam vazios.
	room, err := rebuildRoom(
		persistedID,
		name,
		description,
		archivedAt,
	)
	if err != nil {
		return nil, err
	}

	r.rooms[persistedID] = room

	return room, nil
}

func (r *RoomRepository) Delete(
	ctx context.Context,
	roomID string,
	expected *domain.Room,
) error {
	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	if strings.TrimSpace(roomID) == "" || expected == nil {
		return ErrInvalidRoom
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	current, exists := r.rooms[roomID]
	if !exists {
		return fmt.Errorf("%w: %s", ErrRoomNotFound, roomID)
	}

	if current != expected || expected.ID() != roomID {
		return ErrRoomIdentityMismatch
	}

	if !expected.IsClosed() {
		return ErrRoomNotClosed
	}

	tag, err := r.db.Exec(
		ctx,
		`DELETE FROM rooms WHERE id = $1`,
		roomID,
	)
	if err != nil {
		return fmt.Errorf("postgres: delete room %q: %w", roomID, err)
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: %s", ErrRoomNotFound, roomID)
	}

	delete(r.rooms, roomID)

	return nil
}

// FindAll retrieves all persisted rooms ordered by identifier.
func (r *RoomRepository) FindAll(
	ctx context.Context,
) ([]*domain.Room, error) {
	if r == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	rows, err := r.db.Query(
		ctx,
		`SELECT id, name, description, archived_at FROM rooms ORDER BY id`,
	)
	if err != nil {
		return nil, fmt.Errorf("postgres: list rooms: %w", err)
	}
	defer rows.Close()

	rooms := make([]*domain.Room, 0)

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		var (
			roomID      string
			name        string
			description string
			archivedAt  pgtype.Timestamptz
		)

		if err := rows.Scan(
			&roomID,
			&name,
			&description,
			&archivedAt,
		); err != nil {
			return nil, fmt.Errorf(
				"postgres: scan room: %w",
				err,
			)
		}

		room, exists := r.rooms[roomID]

		if !exists {
			room, err = rebuildRoom(
				roomID,
				name,
				description,
				archivedAt,
			)
			if err != nil {
				return nil, err
			}

			r.rooms[roomID] = room
		}

		rooms = append(rooms, room)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate rooms: %w", err)
	}

	return rooms, nil
}

func (r *RoomRepository) PersistArchive(
	ctx context.Context,
	roomID string,
	expected *domain.Room,
) error {
	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	roomID = strings.TrimSpace(roomID)

	if roomID == "" || expected == nil || expected.ID() != roomID {
		return ErrInvalidRoom
	}

	archivedAt := expected.ArchivedAt()
	if archivedAt == nil {
		return ErrRoomNotArchived
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	current, exists := r.rooms[roomID]
	if !exists {
		return fmt.Errorf("%w: %s", ErrRoomNotFound, roomID)
	}

	if current != expected {
		return ErrRoomIdentityMismatch
	}

	tag, err := r.db.Exec(
		ctx,
		`UPDATE rooms
		 SET archived_at = COALESCE(archived_at, $2)
		 WHERE id = $1`,
		roomID,
		*archivedAt,
	)
	if err != nil {
		return fmt.Errorf("postgres: archive room %q: %w", roomID, err)
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf("%w: %s", ErrRoomNotFound, roomID)
	}

	return nil
}

func rebuildRoom(
	id string,
	name string,
	description string,
	archivedAt pgtype.Timestamptz,
) (*domain.Room, error) {
	room, err := domain.NewRoomWithMetadata(
		id,
		name,
		description,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"postgres: rebuild room %q: %w",
			id,
			err,
		)
	}

	if archivedAt.Valid {
		if err := room.Archive(archivedAt.Time); err != nil {
			return nil, fmt.Errorf(
				"postgres: restore room archive %q: %w",
				id,
				err,
			)
		}
	}

	return room, nil
}
