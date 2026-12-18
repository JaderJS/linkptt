package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type AuthenticateAccessTokenCommand struct {
	Token string
}

type AuthenticateAccessTokenResult struct {
	TokenID   string
	UserID    string
	RoomIDs   []string
	CreatedAt time.Time
	ExpiresAt *time.Time
}

type AuthenticateAccessToken struct {
	tokens AccessTokenReader
	usage  AccessTokenUsageRecorder
	clock  Clock
}

func NewAuthenticateAccessToken(
	tokens AccessTokenReader,
	usage AccessTokenUsageRecorder,
	clock Clock,
) (*AuthenticateAccessToken, error) {
	if tokens == nil || usage == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &AuthenticateAccessToken{
		tokens: tokens,
		usage:  usage,
		clock:  clock,
	}, nil
}

func (uc *AuthenticateAccessToken) Execute(
	ctx context.Context,
	command AuthenticateAccessTokenCommand,
) (AuthenticateAccessTokenResult, error) {
	if uc == nil {
		return AuthenticateAccessTokenResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return AuthenticateAccessTokenResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return AuthenticateAccessTokenResult{}, err
	}

	secret := strings.TrimSpace(command.Token)

	// Reutiliza a validação do formato emitido pelo gerador
	// e calcula o mesmo SHA-256 utilizado na criação.
	tokenHash, _, err := accessTokenSecretMetadata(secret)
	if err != nil {
		return AuthenticateAccessTokenResult{},
			ErrInvalidAccessTokenCredential
	}

	token, err := uc.tokens.FindByHash(ctx, tokenHash)
	if err != nil {
		return AuthenticateAccessTokenResult{}, err
	}

	if token == nil {
		return AuthenticateAccessTokenResult{},
			ErrInvalidAccessTokenCredential
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return AuthenticateAccessTokenResult{}, domain.ErrInvalidTime
	}
	now = now.UTC()

	// Verificação inicial no agregado.
	if !token.IsActive(now) {
		return AuthenticateAccessTokenResult{},
			ErrInvalidAccessTokenCredential
	}

	// Validação atômica no banco: impede autenticação se o token
	// tiver sido revogado ou expirado entre FindByHash e MarkUsed.
	if err := uc.usage.MarkUsed(
		ctx,
		token.ID(),
		now,
	); err != nil {
		switch {
		case errors.Is(err, domain.ErrAccessTokenExpired),
			errors.Is(err, domain.ErrAccessTokenRevoked),
			errors.Is(err, domain.ErrInvalidTime),
			errors.Is(err, ErrAccessTokenNotFound),
			errors.Is(err, ErrAccessTokenStateConflict):

			return AuthenticateAccessTokenResult{},
				ErrInvalidAccessTokenCredential

		default:
			return AuthenticateAccessTokenResult{}, err
		}
	}

	if err := ctx.Err(); err != nil {
		return AuthenticateAccessTokenResult{}, err
	}

	return AuthenticateAccessTokenResult{
		TokenID:   token.ID(),
		UserID:    token.UserID(),
		RoomIDs:   token.RoomIDs(),
		CreatedAt: token.CreatedAt(),
		ExpiresAt: token.ExpiresAt(),
	}, nil
}
