package application

import (
	"context"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

// AccessTokenRepository defines persistence operations for device credentials.
type AccessTokenRepository interface {
	Create(
		ctx context.Context,
		token *domain.AccessToken,
	) error

	FindByID(
		ctx context.Context,
		tokenID string,
	) (*domain.AccessToken, error)

	FindByHash(
		ctx context.Context,
		tokenHash domain.AccessTokenHash,
	) (*domain.AccessToken, error)

	FindByUserID(
		ctx context.Context,
		userID string,
	) ([]*domain.AccessToken, error)

	MarkUsed(
		ctx context.Context,
		tokenID string,
		now time.Time,
	) error

	Revoke(
		ctx context.Context,
		tokenID string,
		now time.Time,
	) error
}
