package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type AuthorizeAudioCommand struct {
	RoomID        string
	ParticipantID string
	LeaseID       string
}

type AuthorizeAudioResult struct {
	Authorized bool
}

type AuthorizeAudio struct {
	rooms RoomReader
	clock Clock
}

func NewAuthorizeAudio(
	rooms RoomReader,
	clock Clock,
) (*AuthorizeAudio, error) {
	if rooms == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &AuthorizeAudio{
		rooms: rooms,
		clock: clock,
	}, nil
}

// Execute checks whether a participant may transmit audio.
//
// A denied transmission is a valid business outcome and returns
// Authorized=false without an application error.
func (uc *AuthorizeAudio) Execute(
	ctx context.Context,
	command AuthorizeAudioCommand,
) (AuthorizeAudioResult, error) {
	if uc == nil {
		return AuthorizeAudioResult{}, ErrMissingDependency
	}

	roomID := strings.TrimSpace(command.RoomID)
	participantID := strings.TrimSpace(command.ParticipantID)
	leaseID := strings.TrimSpace(command.LeaseID)

	if roomID == "" || participantID == "" || leaseID == "" {
		return AuthorizeAudioResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return AuthorizeAudioResult{}, err
	}

	if err := ctx.Err(); err != nil {
		return AuthorizeAudioResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return AuthorizeAudioResult{}, domain.ErrInvalidTime
	}

	return AuthorizeAudioResult{
		Authorized: room.CanTransmit(
			participantID,
			leaseID,
			now,
		),
	}, nil
}
