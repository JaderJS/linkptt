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
)

var (
	ErrNilDatabase          = errors.New("postgres: database connection is nil")
	ErrInvalidRoom          = errors.New("postgres: invalid room")
	ErrInvalidContext       = errors.New("postgres: invalid context")
	ErrRoomAlreadyExists    = errors.New("postgres: room already exists")
	ErrRoomNotFound         = errors.New("postgres: room not found")
	ErrRoomIdentityMismatch = errors.New("postgres: room identity mismatch")
	ErrRoomNotClosed        = errors.New("postgres: room is not closed")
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
		`INSERT INTO rooms (id) VALUES ($1)`,
		roomID,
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

	var persistedID string

	err := r.db.QueryRow(
		ctx,
		`SELECT id FROM rooms WHERE id = $1`,
		roomID,
	).Scan(&persistedID)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrRoomNotFound, roomID)
	}

	if err != nil {
		return nil, fmt.Errorf("postgres: find room %q: %w", roomID, err)
	}

	// Reconstrói somente o estado persistente.
	// Participantes e floor lease começam vazios.
	room, err := domain.NewRoom(persistedID)
	if err != nil {
		return nil, fmt.Errorf(
			"postgres: rebuild room %q: %w",
			persistedID,
			err,
		)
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
		`SELECT id FROM rooms ORDER BY id`,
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

		var roomID string

		if err := rows.Scan(&roomID); err != nil {
			return nil, fmt.Errorf(
				"postgres: scan room identifier: %w",
				err,
			)
		}

		room, exists := r.rooms[roomID]

		if !exists {
			room, err = domain.NewRoom(roomID)
			if err != nil {
				return nil, fmt.Errorf(
					"postgres: rebuild room %q: %w",
					roomID,
					err,
				)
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
