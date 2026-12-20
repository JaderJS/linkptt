package application

import (
	"context"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

// RoomPasswordHasher hashes and verifies room passwords.
type RoomPasswordHasher interface {
	Hash(password string) (string, error)

	Verify(encodedHash string, password string) (bool, error)
}

// EventPublisher publishes application events to interested components.
//
// Events passed in the same call must preserve their order.
type EventPublisher interface {
	Publish(
		ctx context.Context,
		events ...Event,
	) error
}

// RoomReader provides read access to communication rooms.
type RoomReader interface {
	FindByID(
		ctx context.Context,
		roomID string,
	) (*domain.Room, error)

	FindAll(
		ctx context.Context,
	) ([]*domain.Room, error)
}

// RoomCreator provides room creation capabilities.
type RoomCreator interface {
	Create(
		ctx context.Context,
		room *domain.Room,
	) error
}

// RoomDeleter removes a specific room instance.
//
// Delete must be idempotent when the room is already absent.
// It must reject deletion if the current room instance differs
// from expected.
type RoomDeleter interface {
	Delete(
		ctx context.Context,
		roomID string,
		expected *domain.Room,
	) error
}

// RoomArchivePersister persists the archive state of a room.
type RoomArchivePersister interface {
	PersistArchive(
		ctx context.Context,
		roomID string,
		expected *domain.Room,
	) error
}

// RoomRepository combines all room persistence capabilities.
type RoomRepository interface {
	RoomReader
	RoomCreator
	RoomDeleter
}

// Clock provides the current time.
type Clock interface {
	Now() time.Time
}

// IDGenerator creates unique identifiers.
type IDGenerator interface {
	NewID() (string, error)
}

// findRoom retrieves and validates a room.
func findRoom(
	ctx context.Context,
	repository RoomReader,
	roomID string,
) (*domain.Room, error) {
	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if repository == nil {
		return nil, ErrMissingDependency
	}

	room, err := repository.FindByID(ctx, roomID)
	if err != nil {
		return nil, err
	}

	if room == nil {
		return nil, ErrRoomNotFound
	}

	return room, nil
}
