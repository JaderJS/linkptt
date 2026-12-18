package memory

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
)

var (
	ErrInvalidRoom = errors.New(
		"invalid room",
	)

	ErrRoomAlreadyExists = errors.New(
		"room already exists",
	)

	ErrInvalidContext = errors.New(
		"invalid context",
	)
	ErrRoomIdentityMismatch = errors.New(
		"room identity mismatch",
	)
)

// RoomRepository stores communication rooms in memory.
//
// The repository is safe for concurrent access.
//
// It stores pointers to Room aggregates. Each aggregate is responsible
// for synchronizing access to its own internal state.
type RoomRepository struct {
	mu    sync.RWMutex
	rooms map[string]*domain.Room
}

// Compile-time interface implementation check.
var (
	_ application.RoomReader  = (*RoomRepository)(nil)
	_ application.RoomCreator = (*RoomRepository)(nil)
	_ application.RoomDeleter = (*RoomRepository)(nil)
)

// NewRoomRepository creates an in-memory room repository.
func NewRoomRepository() *RoomRepository {
	return &RoomRepository{
		rooms: make(map[string]*domain.Room),
	}
}

// Create registers a new room.
// Existing room IDs cannot be overwritten.
func (r *RoomRepository) Create(
	ctx context.Context,
	room *domain.Room,
) error {
	if r == nil {
		return ErrInvalidRoom
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// 1. Validate nil before accessing the room.
	if room == nil {
		return ErrInvalidRoom
	}

	// 2. Reject closed rooms.
	if room.IsClosed() {
		return domain.ErrRoomClosed
	}

	// 3. Validate room identifier.
	roomID := strings.TrimSpace(room.ID())

	if roomID == "" {
		return domain.ErrInvalidRoomID
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	// 4. Prevent duplicate room registration.
	if _, exists := r.rooms[roomID]; exists {
		return ErrRoomAlreadyExists
	}

	// 5. Register room.
	r.rooms[roomID] = room

	return nil
}

// FindByID retrieves a room by its identifier.
// Returns (nil, nil) when the room does not exist.
func (r *RoomRepository) FindByID(
	ctx context.Context,
	roomID string,
) (*domain.Room, error) {
	if r == nil {
		return nil, ErrInvalidRoom
	}

	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	roomID = strings.TrimSpace(roomID)

	if roomID == "" {
		return nil, domain.ErrInvalidRoomID
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	room, exists := r.rooms[roomID]
	if !exists {
		return nil, nil
	}

	return room, nil
}

// Delete removes a specific room instance.
//
// The operation is idempotent when the room is already absent.
// A different room instance with the same ID cannot be removed
// accidentally.
func (r *RoomRepository) Delete(
	ctx context.Context,
	roomID string,
	expected *domain.Room,
) error {
	if r == nil {
		return ErrInvalidRoom
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	roomID = strings.TrimSpace(roomID)

	if roomID == "" {
		return domain.ErrInvalidRoomID
	}

	if expected == nil || expected.ID() != roomID {
		return ErrInvalidRoom
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	current, exists := r.rooms[roomID]

	// Repeated deletion is safe.
	if !exists {
		return nil
	}

	// Never delete a replacement room accidentally.
	if current != expected {
		return ErrRoomIdentityMismatch
	}

	if !current.IsClosed() {
		return ErrInvalidRoom
	}

	delete(r.rooms, roomID)

	return nil
}

func (r *RoomRepository) FindAll(
	ctx context.Context,
) ([]*domain.Room, error) {
	if r == nil {
		return nil, ErrInvalidRoom
	}
	if ctx == nil {
		return nil, ErrInvalidContext
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	roomIDs := make([]string, 0, len(r.rooms))

	for roomID := range r.rooms {
		roomIDs = append(roomIDs, roomID)
	}

	sort.Strings(roomIDs)

	rooms := make([]*domain.Room, 0, len(roomIDs))

	for _, roomID := range roomIDs {
		rooms = append(rooms, r.rooms[roomID])
	}

	return rooms, nil
}

func (r *RoomRepository) PersistArchive(
	ctx context.Context,
	roomID string,
	expected *domain.Room,
) error {
	if r == nil {
		return ErrInvalidRoom
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	roomID = strings.TrimSpace(roomID)

	if roomID == "" || expected == nil || expected.ID() != roomID {
		return ErrInvalidRoom
	}

	if !expected.IsArchived() {
		return ErrInvalidRoom
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	current, exists := r.rooms[roomID]
	if !exists {
		return nil
	}

	if current != expected {
		return ErrRoomIdentityMismatch
	}

	return nil
}
