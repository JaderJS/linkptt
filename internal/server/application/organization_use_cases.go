package application

import (
	"context"
	"fmt"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type CreateOrganizationCommand struct {
	Name string
}

type CreateOrganizationResult struct {
	OrganizationID string
}

type CreateOrganization struct {
	organizations OrganizationRepository
	ids           IDGenerator
	clock         Clock
}

func NewCreateOrganization(
	organizations OrganizationRepository,
	ids IDGenerator,
	clock Clock,
) (*CreateOrganization, error) {
	if organizations == nil || ids == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &CreateOrganization{
		organizations: organizations,
		ids:           ids,
		clock:         clock,
	}, nil
}

func (uc *CreateOrganization) Execute(
	ctx context.Context,
	command CreateOrganizationCommand,
) (CreateOrganizationResult, error) {
	if uc == nil {
		return CreateOrganizationResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return CreateOrganizationResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return CreateOrganizationResult{}, err
	}

	identity, ok := IdentityFromContext(ctx)
	if !ok {
		return CreateOrganizationResult{}, ErrMissingIdentity
	}

	name := strings.TrimSpace(command.Name)
	if name == "" {
		return CreateOrganizationResult{}, ErrInvalidCommand
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return CreateOrganizationResult{}, domain.ErrInvalidTime
	}

	organizationID, err := uc.ids.NewID()
	if err != nil {
		return CreateOrganizationResult{}, fmt.Errorf(
			"%w: %w",
			ErrIDGeneration,
			err,
		)
	}

	organization, err := domain.NewOrganization(
		organizationID,
		name,
		identity.UserID,
		now,
	)
	if err != nil {
		return CreateOrganizationResult{}, err
	}

	if err := uc.organizations.Create(ctx, organization); err != nil {
		return CreateOrganizationResult{}, err
	}

	return CreateOrganizationResult{
		OrganizationID: organization.ID(),
	}, nil
}

// AddOrganizationMember

type AddOrganizationMemberCommand struct {
	OrganizationID string
	UserID         string
	Role           domain.OrganizationRole
}

type AddOrganizationMember struct {
	organizations OrganizationRepository
	clock         Clock
}

func NewAddOrganizationMember(
	organizations OrganizationRepository,
	clock Clock,
) (*AddOrganizationMember, error) {
	if organizations == nil || clock == nil {
		return nil, ErrMissingDependency
	}

	return &AddOrganizationMember{
		organizations: organizations,
		clock:         clock,
	}, nil
}

func (uc *AddOrganizationMember) Execute(
	ctx context.Context,
	command AddOrganizationMemberCommand,
) error {
	if uc == nil {
		return ErrMissingDependency
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return err
	}

	actor, err := requireOrganizationManager(ctx, organization)
	if err != nil {
		return err
	}

	if err := requireAssignableRole(actor, command.Role); err != nil {
		return err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return domain.ErrInvalidTime
	}

	if err := organization.AddMember(
		command.UserID,
		command.Role,
		now,
	); err != nil {
		return err
	}

	return uc.organizations.Update(ctx, organization)
}

// ChangeOrganizationMemberRole

type ChangeOrganizationMemberRoleCommand struct {
	OrganizationID string
	UserID         string
	Role           domain.OrganizationRole
}

type ChangeOrganizationMemberRole struct {
	organizations OrganizationRepository
}

func NewChangeOrganizationMemberRole(
	organizations OrganizationRepository,
) (*ChangeOrganizationMemberRole, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &ChangeOrganizationMemberRole{
		organizations: organizations,
	}, nil
}

func (uc *ChangeOrganizationMemberRole) Execute(
	ctx context.Context,
	command ChangeOrganizationMemberRoleCommand,
) error {
	if uc == nil {
		return ErrMissingDependency
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return err
	}

	actor, err := requireOrganizationManager(ctx, organization)
	if err != nil {
		return err
	}

	target, exists := organization.Member(command.UserID)
	if !exists {
		return domain.ErrOrganizationMemberNotFound
	}

	if err := requireManagedMember(actor, target); err != nil {
		return err
	}

	if err := requireAssignableRole(actor, command.Role); err != nil {
		return err
	}

	if err := organization.ChangeMemberRole(
		command.UserID,
		command.Role,
	); err != nil {
		return err
	}

	return uc.organizations.Update(ctx, organization)
}

// SetOrganizationMemberStatus

type SetOrganizationMemberStatusCommand struct {
	OrganizationID string
	UserID         string
	Status         domain.OrganizationMemberStatus
}

type SetOrganizationMemberStatus struct {
	organizations OrganizationRepository
}

func NewSetOrganizationMemberStatus(
	organizations OrganizationRepository,
) (*SetOrganizationMemberStatus, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &SetOrganizationMemberStatus{
		organizations: organizations,
	}, nil
}

func (uc *SetOrganizationMemberStatus) Execute(
	ctx context.Context,
	command SetOrganizationMemberStatusCommand,
) error {
	if uc == nil {
		return ErrMissingDependency
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return err
	}

	actor, err := requireOrganizationManager(ctx, organization)
	if err != nil {
		return err
	}

	target, exists := organization.Member(command.UserID)
	if !exists {
		return domain.ErrOrganizationMemberNotFound
	}

	if err := requireManagedMember(actor, target); err != nil {
		return err
	}

	if err := organization.SetMemberStatus(
		command.UserID,
		command.Status,
	); err != nil {
		return err
	}

	return uc.organizations.Update(ctx, organization)
}

// RemoveOrganizationMember

type RemoveOrganizationMemberCommand struct {
	OrganizationID string
	UserID         string
}

type RemoveOrganizationMember struct {
	organizations OrganizationRepository
}

func NewRemoveOrganizationMember(
	organizations OrganizationRepository,
) (*RemoveOrganizationMember, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &RemoveOrganizationMember{
		organizations: organizations,
	}, nil
}

func (uc *RemoveOrganizationMember) Execute(
	ctx context.Context,
	command RemoveOrganizationMemberCommand,
) error {
	if uc == nil {
		return ErrMissingDependency
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return err
	}

	actor, err := requireOrganizationManager(ctx, organization)
	if err != nil {
		return err
	}

	target, exists := organization.Member(command.UserID)
	if !exists {
		return domain.ErrOrganizationMemberNotFound
	}

	if err := requireManagedMember(actor, target); err != nil {
		return err
	}

	if err := organization.RemoveMember(command.UserID); err != nil {
		return err
	}

	return uc.organizations.Update(ctx, organization)
}

// TransferOrganizationOwnership

type TransferOrganizationOwnershipCommand struct {
	OrganizationID string
	NewOwnerUserID string
}

type TransferOrganizationOwnership struct {
	organizations OrganizationRepository
}

func NewTransferOrganizationOwnership(
	organizations OrganizationRepository,
) (*TransferOrganizationOwnership, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &TransferOrganizationOwnership{
		organizations: organizations,
	}, nil
}

func (uc *TransferOrganizationOwnership) Execute(
	ctx context.Context,
	command TransferOrganizationOwnershipCommand,
) error {
	if uc == nil {
		return ErrMissingDependency
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return err
	}

	if err := requireOrganizationOwner(ctx, organization); err != nil {
		return err
	}

	if err := organization.TransferOwnership(
		command.NewOwnerUserID,
	); err != nil {
		return err
	}

	return uc.organizations.Update(ctx, organization)
}

// SuspendOrganization

type SuspendOrganizationCommand struct {
	OrganizationID string
}

type SuspendOrganization struct {
	organizations OrganizationRepository
}

func NewSuspendOrganization(
	organizations OrganizationRepository,
) (*SuspendOrganization, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &SuspendOrganization{
		organizations: organizations,
	}, nil
}

func (uc *SuspendOrganization) Execute(
	ctx context.Context,
	command SuspendOrganizationCommand,
) error {
	if uc == nil {
		return ErrMissingDependency
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return err
	}

	if err := requireOrganizationOwner(ctx, organization); err != nil {
		return err
	}

	if err := organization.Suspend(); err != nil {
		return err
	}

	return uc.organizations.Update(ctx, organization)
}

// ReactivateOrganization

type ReactivateOrganizationCommand struct {
	OrganizationID string
}

type ReactivateOrganization struct {
	organizations OrganizationRepository
}

func NewReactivateOrganization(
	organizations OrganizationRepository,
) (*ReactivateOrganization, error) {
	if organizations == nil {
		return nil, ErrMissingDependency
	}

	return &ReactivateOrganization{
		organizations: organizations,
	}, nil
}

func (uc *ReactivateOrganization) Execute(
	ctx context.Context,
	command ReactivateOrganizationCommand,
) error {
	if uc == nil {
		return ErrMissingDependency
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	organization, err := findOrganization(
		ctx,
		uc.organizations,
		command.OrganizationID,
	)
	if err != nil {
		return err
	}

	if err := requireOrganizationOwner(ctx, organization); err != nil {
		return err
	}

	if err := organization.Reactivate(); err != nil {
		return err
	}

	return uc.organizations.Update(ctx, organization)
}
