package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type CloseRoomCommand struct {
	RoomID string
}

type CloseRoomResult struct {
	RoomID string
	Events []Event
}

type CloseRoom struct {
	rooms   RoomReader
	deleter RoomDeleter
	clock   Clock
}

func NewCloseRoom(
	rooms RoomReader,
	deleter RoomDeleter,
	clock Clock,
) (*CloseRoom, error) {
	if rooms == nil || deleter == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &CloseRoom{
		rooms:   rooms,
		deleter: deleter,
		clock:   clock,
	}, nil
}

func (uc *CloseRoom) Execute(
	ctx context.Context,
	command CloseRoomCommand,
) (CloseRoomResult, error) {
	if uc == nil {
		return CloseRoomResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)

	if roomID == "" {
		return CloseRoomResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return CloseRoomResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return CloseRoomResult{}, err
	}

	now := uc.clock.Now()

	if now.IsZero() {
		return CloseRoomResult{}, domain.ErrInvalidTime
	}

	// The domain controls whether closing is allowed.
	if err := room.Close(); err != nil {
		return CloseRoomResult{}, err
	}

	// Remove only the exact room instance that was closed.
	if err := uc.deleter.Delete(
		ctx,
		room.ID(),
		room,
	); err != nil {
		return CloseRoomResult{}, err
	}

	return CloseRoomResult{
		RoomID: room.ID(),
		Events: []Event{
			RoomClosed{
				EventBase: EventBase{
					Room: room.ID(),
					At:   now.UTC(),
				},
			},
		},
	}, nil
}
