package application

import (
	"context"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type OrganizationRepository interface {
	Create(
		ctx context.Context,
		organization *domain.Organization,
	) error

	FindByID(
		ctx context.Context,
		organizationID string,
	) (*domain.Organization, error)

	FindByUserID(
		ctx context.Context,
		userID string,
	) ([]*domain.Organization, error)

	Update(
		ctx context.Context,
		organization *domain.Organization,
	) error
}
