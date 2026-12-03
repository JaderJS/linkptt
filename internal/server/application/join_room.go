package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type JoinRoomCommand struct {
	RoomID        string
	ParticipantID string
}

type JoinRoomResult struct {
	Participant domain.Participant
	Events      []Event
}

type JoinRoom struct {
	rooms RoomReader
	clock Clock
}

func NewJoinRoom(
	rooms RoomReader,
	clock Clock,
) (*JoinRoom, error) {
	if rooms == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &JoinRoom{
		rooms: rooms,
		clock: clock,
	}, nil
}

func (uc *JoinRoom) Execute(
	ctx context.Context,
	command JoinRoomCommand,
) (JoinRoomResult, error) {
	if uc == nil {
		return JoinRoomResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)
	participantID := strings.TrimSpace(command.ParticipantID)

	if roomID == "" || participantID == "" {
		return JoinRoomResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return JoinRoomResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return JoinRoomResult{}, err
	}

	now := uc.clock.Now()

	participant, err := domain.NewParticipant(
		participantID,
		now,
	)
	if err != nil {
		return JoinRoomResult{}, err
	}

	if err := room.AddParticipant(participant); err != nil {
		return JoinRoomResult{}, err
	}

	event := ParticipantJoined{
		EventBase: EventBase{
			Room: room.ID(),
			At:   now.UTC(),
		},
		Participant: participant,
	}

	return JoinRoomResult{
		Participant: participant,
		Events: []Event{
			event,
		},
	}, nil
}
