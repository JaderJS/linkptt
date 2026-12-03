package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type RenewFloorCommand struct {
	RoomID        string
	ParticipantID string
	LeaseID       string
}

type RenewFloorResult struct {
	Lease   *domain.FloorLease
	Renewed bool
	Expired bool
	Events  []Event
}

type RenewFloor struct {
	rooms    RoomReader
	clock    Clock
	leaseTTL time.Duration
}

func NewRenewFloor(
	rooms RoomReader,
	clock Clock,
	leaseTTL time.Duration,
) (*RenewFloor, error) {
	if rooms == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	if leaseTTL <= 0 {
		return nil, domain.ErrInvalidLeaseTTL
	}

	return &RenewFloor{
		rooms:    rooms,
		clock:    clock,
		leaseTTL: leaseTTL,
	}, nil
}

func (uc *RenewFloor) Execute(
	ctx context.Context,
	command RenewFloorCommand,
) (RenewFloorResult, error) {
	if uc == nil {
		return RenewFloorResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)
	participantID := strings.TrimSpace(command.ParticipantID)
	leaseID := strings.TrimSpace(command.LeaseID)

	if roomID == "" || participantID == "" || leaseID == "" {
		return RenewFloorResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return RenewFloorResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return RenewFloorResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return RenewFloorResult{}, domain.ErrInvalidTime
	}

	lease, err := room.RenewFloor(
		participantID,
		leaseID,
		now,
		uc.leaseTTL,
	)

	base := EventBase{
		Room: room.ID(),
		At:   now.UTC(),
	}

	// An expired lease is a business outcome, not an unexpected
	// application failure. The domain has already removed it.
	if errors.Is(err, domain.ErrFloorLeaseExpired) {
		return RenewFloorResult{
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
		return RenewFloorResult{}, err
	}

	renewedLease := lease

	return RenewFloorResult{
		Lease:   &renewedLease,
		Renewed: true,
		Events: []Event{
			FloorRenewed{
				EventBase: base,
				Lease:     lease,
			},
		},
	}, nil
}
