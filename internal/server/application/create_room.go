package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type CreateRoomCommand struct {
	Name        string
	Description string
}

type CreateRoomResult struct {
	RoomID      string
	Name        string
	Description string
	Events      []Event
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

	name := strings.TrimSpace(command.Name)
	description := strings.TrimSpace(command.Description)

	if name == "" {
		return CreateRoomResult{}, domain.ErrInvalidRoomName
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

	room, err := domain.NewRoomWithMetadata(roomID, name, description)
	if err != nil {
		return CreateRoomResult{}, err
	}

	if err := uc.rooms.Create(ctx, room); err != nil {
		return CreateRoomResult{}, err
	}

	return CreateRoomResult{
		RoomID:      room.ID(),
		Name:        room.Name(),
		Description: room.Description(),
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
