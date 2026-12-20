package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

const maxRoomPasswordLength = 1024

type JoinRoomWithPasswordCommand struct {
	RoomID   string
	Password string
}

type JoinRoomWithPasswordResult struct {
	Membership domain.RoomMembership

	// Created indica se o vínculo acabou de ser criado.
	// false significa que já existia um vínculo ativo.
	Created bool
}

type JoinRoomWithPassword struct {
	rooms       RoomReader
	credentials RoomCredentialRepository
	memberships RoomMembershipRepository
	hasher      RoomPasswordHasher
	clock       Clock
}

func NewJoinRoomWithPassword(
	rooms RoomReader,
	credentials RoomCredentialRepository,
	memberships RoomMembershipRepository,
	hasher RoomPasswordHasher,
	clock Clock,
) (*JoinRoomWithPassword, error) {
	if rooms == nil ||
		credentials == nil ||
		memberships == nil ||
		hasher == nil ||
		clock == nil {
		return nil, ErrMissingDependency
	}

	return &JoinRoomWithPassword{
		rooms:       rooms,
		credentials: credentials,
		memberships: memberships,
		hasher:      hasher,
		clock:       clock,
	}, nil
}

func (uc *JoinRoomWithPassword) Execute(
	ctx context.Context,
	command JoinRoomWithPasswordCommand,
) (JoinRoomWithPasswordResult, error) {
	if uc == nil {
		return JoinRoomWithPasswordResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return JoinRoomWithPasswordResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return JoinRoomWithPasswordResult{}, err
	}

	roomID := strings.TrimSpace(command.RoomID)

	if roomID == "" ||
		len(command.Password) > maxRoomPasswordLength {
		return JoinRoomWithPasswordResult{}, ErrInvalidCommand
	}

	identity, ok := IdentityFromContext(ctx)
	if !ok {
		return JoinRoomWithPasswordResult{}, ErrMissingIdentity
	}

	if identity.SessionID == "" {
		return JoinRoomWithPasswordResult{},
			ErrRoomMembershipSessionRequired
	}

	room, err := findRoom(ctx, uc.rooms, roomID)
	if err != nil {
		return JoinRoomWithPasswordResult{}, err
	}

	if room.IsArchived() || room.IsClosed() {
		return JoinRoomWithPasswordResult{}, ErrRoomNotJoinable
	}

	// Uma associação ativa já representa uma autorização válida
	// desta sessão. Isso permite reconexões sem solicitar a senha
	// novamente.
	existing, found, err := uc.findExistingMembership(
		ctx,
		roomID,
		identity.UserID,
		identity.SessionID,
	)
	if err != nil {
		return JoinRoomWithPasswordResult{}, err
	}

	if found {
		return JoinRoomWithPasswordResult{
			Membership: existing,
			Created:    false,
		}, nil
	}

	// Salas sem credencial cadastrada são públicas.
	// Salas com credencial exigem a senha correspondente.
	passwordHash, err := uc.credentials.FindPasswordHash(
		ctx,
		roomID,
	)

	switch {
	case errors.Is(err, domain.ErrRoomCredentialNotFound):
		// Sala pública: nenhuma verificação de senha necessária.

	case err != nil:
		return JoinRoomWithPasswordResult{}, fmt.Errorf(
			"find room credential: %w",
			err,
		)

	default:
		valid, err := uc.hasher.Verify(
			passwordHash,
			command.Password,
		)
		if err != nil {
			return JoinRoomWithPasswordResult{}, fmt.Errorf(
				"verify room password: %w",
				err,
			)
		}

		if !valid {
			return JoinRoomWithPasswordResult{},
				ErrInvalidRoomPassword
		}
	}

	if err := ctx.Err(); err != nil {
		return JoinRoomWithPasswordResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return JoinRoomWithPasswordResult{}, domain.ErrInvalidTime
	}

	membership, err := domain.NewRoomMembership(
		roomID,
		identity.UserID,
		identity.SessionID,
		now,
	)
	if err != nil {
		return JoinRoomWithPasswordResult{}, err
	}

	if err := uc.memberships.Create(ctx, membership); err != nil {
		// Duas requisições podem tentar criar o mesmo vínculo
		// simultaneamente. Se outra já venceu a corrida, consultamos
		// o registro persistido e devolvemos seu estado real.
		if errors.Is(err, domain.ErrRoomMembershipAlreadyExists) {
			existing, found, lookupErr := uc.findExistingMembership(
				ctx,
				roomID,
				identity.UserID,
				identity.SessionID,
			)
			if lookupErr != nil {
				return JoinRoomWithPasswordResult{}, lookupErr
			}

			if found {
				return JoinRoomWithPasswordResult{
					Membership: existing,
					Created:    false,
				}, nil
			}
		}

		return JoinRoomWithPasswordResult{}, fmt.Errorf(
			"create room membership: %w",
			err,
		)
	}

	return JoinRoomWithPasswordResult{
		Membership: membership,
		Created:    true,
	}, nil
}

func (uc *JoinRoomWithPassword) findExistingMembership(
	ctx context.Context,
	roomID string,
	userID string,
	sessionID string,
) (domain.RoomMembership, bool, error) {
	membership, found, err := uc.memberships.FindByRoomUserSession(
		ctx,
		roomID,
		userID,
		sessionID,
	)
	if err != nil {
		return domain.RoomMembership{}, false, fmt.Errorf(
			"find room membership: %w",
			err,
		)
	}

	if !found {
		return domain.RoomMembership{}, false, nil
	}

	if !membership.IsActive() {
		return domain.RoomMembership{}, false,
			ErrRoomMembershipKicked
	}

	return membership, true, nil
}
