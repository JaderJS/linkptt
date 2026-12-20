package application

import (
	"context"
	"strings"
)

type Identity struct {
	UserID      string
	SessionID   string
	DisplayName string

	// AccessTokenIDs identifica as credenciais que concederam
	// acesso a esta sessão. Pode conter mais de um ID para OIDC.
	AccessTokenIDs []string

	// AllowedRoomIDs contém as salas autorizadas pela credencial.
	AllowedRoomIDs []string

	// RoomAccessRestricted indica que o acesso é limitado
	// exclusivamente às salas de AllowedRoomIDs.
	RoomAccessRestricted bool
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
	identity.SessionID = strings.TrimSpace(identity.SessionID)
	identity.DisplayName = strings.TrimSpace(identity.DisplayName)
	identity.AccessTokenIDs = normalizeIdentityValues(
		identity.AccessTokenIDs,
	)
	identity.AllowedRoomIDs = normalizeIdentityValues(
		identity.AllowedRoomIDs,
	)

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

	identity.AccessTokenIDs = append(
		[]string(nil),
		identity.AccessTokenIDs...,
	)

	identity.AllowedRoomIDs = append(
		[]string(nil),
		identity.AllowedRoomIDs...,
	)

	return identity, true
}

// AllowsRoom verifica se a identidade possui acesso à sala.
//
// Identidades não limitadas a salas mantêm o comportamento anterior.
// Identidades de dispositivos e usuários com escopo de salas
// precisam estar explicitamente autorizadas.
func (identity Identity) AllowsRoom(roomID string) bool {
	if !identity.RoomAccessRestricted {
		return true
	}

	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return false
	}

	for _, allowedRoomID := range identity.AllowedRoomIDs {
		if allowedRoomID == roomID {
			return true
		}
	}

	return false
}

func normalizeIdentityValues(values []string) []string {
	if len(values) == 0 {
		return nil
	}

	result := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))

	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}

		if _, exists := seen[value]; exists {
			continue
		}

		seen[value] = struct{}{}
		result = append(result, value)
	}

	return result
}
