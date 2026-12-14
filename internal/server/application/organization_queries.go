package application

import (
	"context"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type ListMyOrganizations struct {
	organizations OrganizationRepository
}

func NewListMyOrganizations(
	organizations OrganizationRepository,
) (*ListMyOrganizations, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &ListMyOrganizations{
		organizations: organizations,
	}, nil
}

func (uc *ListMyOrganizations) Execute(
	ctx context.Context,
) ([]*domain.Organization, error) {
	if uc == nil {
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

	organizations, err := uc.organizations.FindByUserID(
		ctx,
		identity.UserID,
	)
	if err != nil {
		return nil, err
	}

	if organizations == nil {
		organizations = make([]*domain.Organization, 0)
	}

	return organizations, nil
}

type GetOrganizationCommand struct {
	OrganizationID string
}

type GetOrganization struct {
	organizations OrganizationRepository
}

func NewGetOrganization(
	organizations OrganizationRepository,
) (*GetOrganization, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &GetOrganization{
		organizations: organizations,
	}, nil
}

func (uc *GetOrganization) Execute(
	ctx context.Context,
	command GetOrganizationCommand,
) (*domain.Organization, error) {
	if uc == nil {
		return nil, ErrMissingDependency
	}

	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return nil, err
	}

	if _, err := organizationActor(ctx, organization); err != nil {
		return nil, err
	}

	return organization, nil
}
