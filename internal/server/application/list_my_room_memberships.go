package application

import (
	"context"
	"fmt"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type ListMyRoomMemberships struct {
	memberships RoomMembershipRepository
}

func NewListMyRoomMemberships(
	memberships RoomMembershipRepository,
) (*ListMyRoomMemberships, error) {
	if memberships == nil {
		return nil, ErrMissingDependency
	}

	return &ListMyRoomMemberships{
		memberships: memberships,
	}, nil
}

func (uc *ListMyRoomMemberships) Execute(
	ctx context.Context,
) ([]domain.RoomMembership, error) {
	if uc == nil || uc.memberships == nil {
		return nil, ErrMissingDependency
	}

	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	identity, ok := IdentityFromContext(ctx)
	if !ok {
		return nil, ErrMissingIdentity
	}

	if identity.SessionID == "" {
		return nil, ErrRoomMembershipSessionRequired
	}

	memberships, err := uc.memberships.ListActiveByUserSession(
		ctx,
		identity.UserID,
		identity.SessionID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"list active room memberships: %w",
			err,
		)
	}

	// Defesa adicional: nunca devolver vínculos pertencentes
	// a outro usuário, outra sessão ou já expulsos.
	result := make([]domain.RoomMembership, 0, len(memberships))

	for _, membership := range memberships {
		if membership.UserID != identity.UserID ||
			membership.SessionID != identity.SessionID ||
			!membership.IsActive() {
			continue
		}

		result = append(result, membership)
	}

	return result, nil
}
