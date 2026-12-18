package application

import (
	"context"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type ListAccessTokensCommand struct {
	UserID string
}

type AccessTokenListItem struct {
	ID              string
	UserID          string
	Name            string
	TokenPrefix     string
	CreatedByUserID string
	CreatedAt       time.Time
	ExpiresAt       *time.Time
	RevokedAt       *time.Time
	LastUsedAt      *time.Time
	RoomIDs         []string
	Active          bool
}

type ListAccessTokensResult struct {
	UserID string
	Tokens []AccessTokenListItem
}

type ListAccessTokens struct {
	tokens AccessTokenLister
	clock  Clock
}

func NewListAccessTokens(
	tokens AccessTokenLister,
	clock Clock,
) (*ListAccessTokens, error) {
	if tokens == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &ListAccessTokens{
		tokens: tokens,
		clock:  clock,
	}, nil
}

func (uc *ListAccessTokens) Execute(
	ctx context.Context,
	command ListAccessTokensCommand,
) (ListAccessTokensResult, error) {
	if uc == nil {
		return ListAccessTokensResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return ListAccessTokensResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return ListAccessTokensResult{}, err
	}

	userID := strings.TrimSpace(command.UserID)
	if userID == "" {
		return ListAccessTokensResult{}, domain.ErrInvalidUserID
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return ListAccessTokensResult{}, domain.ErrInvalidTime
	}
	now = now.UTC()

	tokens, err := uc.tokens.FindByUserID(ctx, userID)
	if err != nil {
		return ListAccessTokensResult{}, err
	}

	result := ListAccessTokensResult{
		UserID: userID,
		Tokens: make([]AccessTokenListItem, 0, len(tokens)),
	}

	for _, token := range tokens {
		if token == nil {
			return ListAccessTokensResult{}, ErrInvalidAccessTokenRecord
		}

		result.Tokens = append(
			result.Tokens,
			AccessTokenListItem{
				ID:              token.ID(),
				UserID:          token.UserID(),
				Name:            token.Name(),
				TokenPrefix:     token.TokenPrefix(),
				CreatedByUserID: token.CreatedByUserID(),
				CreatedAt:       token.CreatedAt(),
				ExpiresAt:       token.ExpiresAt(),
				RevokedAt:       token.RevokedAt(),
				LastUsedAt:      token.LastUsedAt(),
				RoomIDs:         token.RoomIDs(),
				Active:          token.IsActive(now),
			},
		)
	}

	return result, nil
}
