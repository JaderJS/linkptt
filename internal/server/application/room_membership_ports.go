package application

import (
	"context"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

// RoomPasswordHasher gera e verifica hashes de senhas de salas.
type RoomPasswordHasher interface {
	Hash(password string) (string, error)

	Verify(encodedHash string, password string) (bool, error)
}

// RoomCredentialRepository persiste somente o hash da senha.
type RoomCredentialRepository interface {
	StorePasswordHash(
		ctx context.Context,
		roomID string,
		passwordHash string,
		updatedAt time.Time,
	) error

	FindPasswordHash(
		ctx context.Context,
		roomID string,
	) (string, error)
}

// RoomMembershipRepository gerencia as autorizações de usuários
// vinculadas à sessão do Identity.
type RoomMembershipRepository interface {
	Create(
		ctx context.Context,
		membership domain.RoomMembership,
	) error

	FindByRoomUserSession(
		ctx context.Context,
		roomID string,
		userID string,
		sessionID string,
	) (domain.RoomMembership, bool, error)

	ListActiveByUserSession(
		ctx context.Context,
		userID string,
		sessionID string,
	) ([]domain.RoomMembership, error)

	Kick(
		ctx context.Context,
		roomID string,
		userID string,
		sessionID string,
		at time.Time,
	) error

	DeleteByUserSession(
		ctx context.Context,
		userID string,
		sessionID string,
	) error
}
