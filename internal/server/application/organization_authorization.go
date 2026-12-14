package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

func findOrganization(
	ctx context.Context,
	repository OrganizationRepository,
	organizationID string,
) (*domain.Organization, error) {
	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if repository == nil {
		return nil, ErrMissingDependency
	}

	organizationID = strings.TrimSpace(organizationID)

	if organizationID == "" {
		return nil, ErrInvalidCommand
	}

	organization, err := repository.FindByID(
		ctx,
		organizationID,
	)
	if err != nil {
		return nil, err
	}

	if organization == nil {
		return nil, ErrOrganizationNotFound
	}

	return organization, nil
}

func organizationActor(
	ctx context.Context,
	organization *domain.Organization,
) (domain.OrganizationMember, error) {
	identity, ok := IdentityFromContext(ctx)
	if !ok {
		return domain.OrganizationMember{}, ErrMissingIdentity
	}

	member, exists := organization.Member(identity.UserID)
	if !exists ||
		member.Status != domain.OrganizationMemberStatusActive {
		return domain.OrganizationMember{}, ErrOrganizationForbidden
	}

	return member, nil
}

func requireOrganizationManager(
	ctx context.Context,
	organization *domain.Organization,
) (domain.OrganizationMember, error) {
	actor, err := organizationActor(ctx, organization)
	if err != nil {
		return domain.OrganizationMember{}, err
	}

	switch actor.Role {
	case domain.OrganizationRoleOwner,
		domain.OrganizationRoleAdmin:
		return actor, nil
	default:
		return domain.OrganizationMember{}, ErrOrganizationForbidden
	}
}

func requireOrganizationOwner(
	ctx context.Context,
	organization *domain.Organization,
) error {
	actor, err := organizationActor(ctx, organization)
	if err != nil {
		return err
	}

	if actor.Role != domain.OrganizationRoleOwner {
		return ErrOrganizationForbidden
	}

	return nil
}

func requireManagedMember(
	actor domain.OrganizationMember,
	target domain.OrganizationMember,
) error {
	if target.Role == domain.OrganizationRoleOwner {
		return domain.ErrOrganizationOwnerProtected
	}

	if actor.Role == domain.OrganizationRoleAdmin &&
		target.Role != domain.OrganizationRoleOperator &&
		target.Role != domain.OrganizationRoleViewer {
		return ErrOrganizationForbidden
	}

	return nil
}

func requireAssignableRole(
	actor domain.OrganizationMember,
	role domain.OrganizationRole,
) error {
	if role == domain.OrganizationRoleOwner {
		return domain.ErrInvalidOrganizationRole
	}

	if actor.Role == domain.OrganizationRoleAdmin &&
		role != domain.OrganizationRoleOperator &&
		role != domain.OrganizationRoleViewer {
		return ErrOrganizationForbidden
	}

	return nil
}
