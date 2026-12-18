package application

import (
	"context"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type AccessTokenCreator interface {
	Create(
		ctx context.Context,
		token *domain.AccessToken,
	) error
}

type AccessTokenReader interface {
	FindByID(
		ctx context.Context,
		tokenID string,
	) (*domain.AccessToken, error)

	FindByHash(
		ctx context.Context,
		tokenHash domain.AccessTokenHash,
	) (*domain.AccessToken, error)
}

type AccessTokenLister interface {
	FindByUserID(
		ctx context.Context,
		userID string,
	) ([]*domain.AccessToken, error)
}

type AccessTokenUsageRecorder interface {
	MarkUsed(
		ctx context.Context,
		tokenID string,
		now time.Time,
	) error
}

type AccessTokenRevoker interface {
	Revoke(
		ctx context.Context,
		tokenID string,
		now time.Time,
	) error
}

// AccessTokenRepository reúne as operações de persistência
// disponíveis para as credenciais de dispositivos.
type AccessTokenRepository interface {
	AccessTokenCreator
	AccessTokenReader
	AccessTokenLister
	AccessTokenUsageRecorder
	AccessTokenRevoker
}

// AccessTokenSecretGenerator fornece um segredo criptograficamente seguro.
// O segredo original não deve ser persistido.
type AccessTokenSecretGenerator interface {
	NewSecret() (string, error)
}
