package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type RevokeAccessTokenCommand struct {
	TokenID string
}

type RevokeAccessTokenResult struct {
	TokenID string
}

type RevokeAccessToken struct {
	tokens AccessTokenRevoker
	clock  Clock
}

func NewRevokeAccessToken(
	tokens AccessTokenRevoker,
	clock Clock,
) (*RevokeAccessToken, error) {
	if tokens == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &RevokeAccessToken{
		tokens: tokens,
		clock:  clock,
	}, nil
}

func (uc *RevokeAccessToken) Execute(
	ctx context.Context,
	command RevokeAccessTokenCommand,
) (RevokeAccessTokenResult, error) {
	if uc == nil {
		return RevokeAccessTokenResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return RevokeAccessTokenResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return RevokeAccessTokenResult{}, err
	}

	tokenID := strings.TrimSpace(command.TokenID)
	if tokenID == "" {
		return RevokeAccessTokenResult{}, domain.ErrInvalidAccessTokenID
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return RevokeAccessTokenResult{}, domain.ErrInvalidTime
	}

	if err := uc.tokens.Revoke(ctx, tokenID, now.UTC()); err != nil {
		return RevokeAccessTokenResult{}, err
	}

	return RevokeAccessTokenResult{
		TokenID: tokenID,
	}, nil
}
