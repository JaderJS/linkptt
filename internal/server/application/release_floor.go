package application

import (
	"context"
	"errors"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type ReleaseFloorCommand struct {
	RoomID        string
	ParticipantID string
	LeaseID       string
}

type ReleaseFloorResult struct {
	Lease    *domain.FloorLease
	Released bool
	Expired  bool
	Events   []Event
}

type ReleaseFloor struct {
	rooms RoomReader
	clock Clock
}

func NewReleaseFloor(
	rooms RoomReader,
	clock Clock,
) (*ReleaseFloor, error) {
	if rooms == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &ReleaseFloor{
		rooms: rooms,
		clock: clock,
	}, nil
}

func (uc *ReleaseFloor) Execute(
	ctx context.Context,
	command ReleaseFloorCommand,
) (ReleaseFloorResult, error) {
	if uc == nil {
		return ReleaseFloorResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)
	participantID := strings.TrimSpace(command.ParticipantID)
	leaseID := strings.TrimSpace(command.LeaseID)

	if roomID == "" || participantID == "" || leaseID == "" {
		return ReleaseFloorResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return ReleaseFloorResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return ReleaseFloorResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return ReleaseFloorResult{}, domain.ErrInvalidTime
	}

	lease, err := room.ReleaseFloor(
		participantID,
		leaseID,
		now,
	)

	base := EventBase{
		Room: room.ID(),
		At:   now.UTC(),
	}

	// Expiration is an expected outcome. The domain has already
	// removed the expired lease, so we report that fact as an event.
	if errors.Is(err, domain.ErrFloorLeaseExpired) {
		return ReleaseFloorResult{
			Expired: true,
			Events: []Event{
				FloorExpired{
					EventBase: base,
					Lease:     lease,
				},
			},
		}, nil
	}

	if err != nil {
		return ReleaseFloorResult{}, err
	}

	return ReleaseFloorResult{
		Lease:    &lease,
		Released: true,
		Events: []Event{
			FloorReleased{
				EventBase: base,
				Lease:     lease,
			},
		},
	}, nil
}
