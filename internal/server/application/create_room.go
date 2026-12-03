package application

import (
	"context"
	"fmt"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type CreateRoomCommand struct{}

type CreateRoomResult struct {
	RoomID string
	Events []Event
}

type CreateRoom struct {
	rooms RoomCreator
	ids   IDGenerator
	clock Clock
}

func NewCreateRoom(
	rooms RoomCreator,
	ids IDGenerator,
	clock Clock,
) (*CreateRoom, error) {
	if rooms == nil || ids == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &CreateRoom{
		rooms: rooms,
		ids:   ids,
		clock: clock,
	}, nil
}

func (uc *CreateRoom) Execute(
	ctx context.Context,
	command CreateRoomCommand,
) (CreateRoomResult, error) {
	if uc == nil {
		return CreateRoomResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return CreateRoomResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return CreateRoomResult{}, err
	}

	now := uc.clock.Now()

	if now.IsZero() {
		return CreateRoomResult{}, domain.ErrInvalidTime
	}

	roomID, err := uc.ids.NewID()
	if err != nil {
		return CreateRoomResult{}, fmt.Errorf(
			"%w: %w",
			ErrIDGeneration,
			err,
		)
	}

	room, err := domain.NewRoom(roomID)
	if err != nil {
		return CreateRoomResult{}, err
	}

	if err := uc.rooms.Create(ctx, room); err != nil {
		return CreateRoomResult{}, err
	}

	return CreateRoomResult{
		RoomID: room.ID(),
		Events: []Event{
			RoomCreated{
				EventBase: EventBase{
					Room: room.ID(),
					At:   now.UTC(),
				},
			},
		},
	}, nil
}
