package application

import (
	"context"
	"errors"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type JoinRoomCommand struct {
	RoomID        string
	ParticipantID string
	UserID        string
	DisplayName   string
}

type JoinRoomResult struct {
	Participant domain.Participant
	Events      []Event
	Snapshot    domain.RoomSnapshot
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
	userID := strings.TrimSpace(command.UserID)

	if roomID == "" || participantID == "" || userID == "" {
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

	participant, err := domain.NewParticipantWithDisplayName(
		participantID,
		userID,
		command.DisplayName,
		now,
	)
	if err != nil {
		return JoinRoomResult{}, err
	}

	if err := room.AddParticipant(participant); err != nil {
		return JoinRoomResult{}, err
	}

	snapshot, err := room.Snapshot(now)
	if err != nil {
		_, _, rollbackErr := room.RemoveParticipant(participantID)
		if rollbackErr != nil {
			return JoinRoomResult{}, errors.Join(err, rollbackErr)
		}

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
		Snapshot:    snapshot,
		Events: []Event{
			event,
		},
	}, nil
}
