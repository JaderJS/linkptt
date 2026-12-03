package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

const (
	FloorDenialCodeBusy = "floor_busy"
)

type RequestFloorCommand struct {
	RoomID        string
	ParticipantID string
}

type RequestFloorResult struct {
	Lease        *domain.FloorLease
	Authorized   bool
	NewlyGranted bool

	Denied     bool
	DenialCode string

	Events []Event
}

type RequestFloor struct {
	rooms    RoomReader
	ids      IDGenerator
	clock    Clock
	leaseTTL time.Duration
}

func NewRequestFloor(
	rooms RoomReader,
	ids IDGenerator,
	clock Clock,
	leaseTTL time.Duration,
) (*RequestFloor, error) {
	if rooms == nil || ids == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	if leaseTTL <= 0 {
		return nil, domain.ErrInvalidLeaseTTL
	}

	return &RequestFloor{
		rooms:    rooms,
		ids:      ids,
		clock:    clock,
		leaseTTL: leaseTTL,
	}, nil
}

func (uc *RequestFloor) Execute(
	ctx context.Context,
	command RequestFloorCommand,
) (RequestFloorResult, error) {
	if uc == nil {
		return RequestFloorResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)
	participantID := strings.TrimSpace(command.ParticipantID)

	if roomID == "" || participantID == "" {
		return RequestFloorResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return RequestFloorResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return RequestFloorResult{}, err
	}

	now := uc.clock.Now()

	if now.IsZero() {
		return RequestFloorResult{}, domain.ErrInvalidTime
	}

	leaseID, err := uc.ids.NewID()
	if err != nil {
		return RequestFloorResult{}, fmt.Errorf(
			"%w: %w",
			ErrIDGeneration,
			err,
		)
	}

	lease, newlyGranted, expired, err := room.RequestFloor(
		participantID,
		leaseID,
		now,
		uc.leaseTTL,
	)

	// Floor contention is an expected business outcome,
	// not an application infrastructure failure.
	if errors.Is(err, domain.ErrFloorBusy) {
		return RequestFloorResult{
			Denied:     true,
			DenialCode: FloorDenialCodeBusy,
		}, nil
	}

	if err != nil {
		return RequestFloorResult{}, err
	}

	events := make([]Event, 0, 2)

	base := EventBase{
		Room: room.ID(),
		At:   now.UTC(),
	}

	// An expired lease may have been replaced by the new owner.
	if expired != nil {
		events = append(events, FloorExpired{
			EventBase: base,
			Lease:     *expired,
		})
	}

	if newlyGranted {
		events = append(events, FloorGranted{
			EventBase: base,
			Lease:     lease,
		})
	}

	return RequestFloorResult{
		Lease:        &lease,
		Authorized:   true,
		NewlyGranted: newlyGranted,
		Events:       events,
	}, nil
}
