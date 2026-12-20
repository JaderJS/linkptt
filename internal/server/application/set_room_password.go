package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

const maxRoomPasswordBytes = 1024

type SetRoomPasswordCommand struct {
	RoomID   string
	Password string
}

type SetRoomPasswordResult struct {
	RoomID    string
	UpdatedAt time.Time
}

type SetRoomPassword struct {
	rooms       RoomReader
	credentials RoomCredentialRepository
	hasher      RoomPasswordHasher
	clock       Clock
}

func NewSetRoomPassword(
	rooms RoomReader,
	credentials RoomCredentialRepository,
	hasher RoomPasswordHasher,
	clock Clock,
) (*SetRoomPassword, error) {
	if rooms == nil ||
		credentials == nil ||
		hasher == nil ||
		clock == nil {
		return nil, ErrMissingDependency
	}

	return &SetRoomPassword{
		rooms:       rooms,
		credentials: credentials,
		hasher:      hasher,
		clock:       clock,
	}, nil
}

func (uc *SetRoomPassword) Execute(
	ctx context.Context,
	command SetRoomPasswordCommand,
) (SetRoomPasswordResult, error) {
	if uc == nil {
		return SetRoomPasswordResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return SetRoomPasswordResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return SetRoomPasswordResult{}, err
	}

	roomID := strings.TrimSpace(command.RoomID)

	// A senha não é normalizada: espaços podem fazer parte dela.
	if roomID == "" ||
		len(command.Password) == 0 ||
		len(command.Password) > maxRoomPasswordBytes {
		return SetRoomPasswordResult{}, ErrInvalidCommand
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return SetRoomPasswordResult{}, err
	}

	if room.IsArchived() || room.IsClosed() {
		return SetRoomPasswordResult{}, ErrRoomNotJoinable
	}

	passwordHash, err := uc.hasher.Hash(command.Password)
	if err != nil {
		return SetRoomPasswordResult{}, fmt.Errorf(
			"hash room password: %w",
			err,
		)
	}

	if err := ctx.Err(); err != nil {
		return SetRoomPasswordResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return SetRoomPasswordResult{}, domain.ErrInvalidTime
	}

	now = now.UTC()

	if err := uc.credentials.StorePasswordHash(
		ctx,
		roomID,
		passwordHash,
		now,
	); err != nil {
		return SetRoomPasswordResult{}, fmt.Errorf(
			"store room password hash: %w",
			err,
		)
	}

	return SetRoomPasswordResult{
		RoomID:    roomID,
		UpdatedAt: now,
	}, nil
}
