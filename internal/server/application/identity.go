package application

import (
	"context"
	"strings"
)

type Identity struct {
	UserID string
}

type identityContextKey struct{}

func WithIdentity(
	ctx context.Context,
	identity Identity,
) context.Context {
	if ctx == nil {
		return nil
	}

	identity.UserID = strings.TrimSpace(identity.UserID)

	return context.WithValue(
		ctx,
		identityContextKey{},
		identity,
	)
}

func IdentityFromContext(
	ctx context.Context,
) (Identity, bool) {
	if ctx == nil {
		return Identity{}, false
	}

	identity, ok := ctx.Value(
		identityContextKey{},
	).(Identity)

	if !ok || identity.UserID == "" {
		return Identity{}, false
	}

	return identity, true
}
