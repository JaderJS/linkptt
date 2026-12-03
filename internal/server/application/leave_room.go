package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type LeaveRoomCommand struct {
	RoomID        string
	ParticipantID string
}

type LeaveRoomResult struct {
	Participant domain.Participant
	Events      []Event
}

type LeaveRoom struct {
	rooms RoomReader
	clock Clock
}

func NewLeaveRoom(
	rooms RoomReader,
	clock Clock,
) (*LeaveRoom, error) {
	if rooms == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &LeaveRoom{
		rooms: rooms,
		clock: clock,
	}, nil
}

func (uc *LeaveRoom) Execute(
	ctx context.Context,
	command LeaveRoomCommand,
) (LeaveRoomResult, error) {
	if uc == nil {
		return LeaveRoomResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)
	participantID := strings.TrimSpace(command.ParticipantID)

	if roomID == "" || participantID == "" {
		return LeaveRoomResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return LeaveRoomResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return LeaveRoomResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return LeaveRoomResult{}, domain.ErrInvalidTime
	}

	participant, releasedLease, err := room.RemoveParticipant(
		participantID,
	)
	if err != nil {
		return LeaveRoomResult{}, err
	}

	events := make([]Event, 0, 2)

	// A floor event must precede the participant departure event.
	if releasedLease != nil {
		base := EventBase{
			Room: room.ID(),
			At:   now.UTC(),
		}

		if releasedLease.IsExpired(now) {
			events = append(events, FloorExpired{
				EventBase: base,
				Lease:     *releasedLease,
			})
		} else {
			events = append(events, FloorReleased{
				EventBase: base,
				Lease:     *releasedLease,
			})
		}
	}

	events = append(events, ParticipantLeft{
		EventBase: EventBase{
			Room: room.ID(),
			At:   now.UTC(),
		},
		Participant: participant,
	})

	return LeaveRoomResult{
		Participant: participant,
		Events:      events,
	}, nil
}
