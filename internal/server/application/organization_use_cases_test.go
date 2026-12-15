package application

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type organizationRepositoryStub struct {
	mu sync.Mutex

	organizations map[string]*domain.Organization
	updates       int
	createErr     error
	updateErr     error
}

func newOrganizationRepositoryStub() *organizationRepositoryStub {
	return &organizationRepositoryStub{
		organizations: make(map[string]*domain.Organization),
	}
}

func cloneTestOrganization(
	organization *domain.Organization,
) (*domain.Organization, error) {
	return domain.RestoreOrganization(
		organization.ID(),
		organization.Name(),
		organization.OwnerUserID(),
		organization.Status(),
		organization.CreatedAt(),
		organization.Members(),
	)
}

func (r *organizationRepositoryStub) Create(
	_ context.Context,
	organization *domain.Organization,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.createErr != nil {
		return r.createErr
	}

	if _, exists := r.organizations[organization.ID()]; exists {
		return errors.New("organization already exists")
	}

	copy, err := cloneTestOrganization(organization)
	if err != nil {
		return err
	}

	r.organizations[organization.ID()] = copy

	return nil
}

func (r *organizationRepositoryStub) FindByID(
	_ context.Context,
	organizationID string,
) (*domain.Organization, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	organization := r.organizations[organizationID]
	if organization == nil {
		return nil, nil
	}

	return cloneTestOrganization(organization)
}

func (r *organizationRepositoryStub) Update(
	_ context.Context,
	organization *domain.Organization,
) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.updateErr != nil {
		return r.updateErr
	}

	if _, exists := r.organizations[organization.ID()]; !exists {
		return ErrOrganizationNotFound
	}

	copy, err := cloneTestOrganization(organization)
	if err != nil {
		return err
	}

	r.organizations[organization.ID()] = copy
	r.updates++

	return nil
}

type organizationTestClock struct {
	now time.Time
}

func (c organizationTestClock) Now() time.Time {
	return c.now
}

type organizationTestIDGenerator struct {
	id string
}

func (g organizationTestIDGenerator) NewID() (string, error) {
	return g.id, nil
}

func organizationTestContext(userID string) context.Context {
	return WithIdentity(
		context.Background(),
		Identity{UserID: userID},
	)
}

func createStoredTestOrganization(
	t *testing.T,
	repository *organizationRepositoryStub,
) {
	t.Helper()

	now := time.Date(
		2026, 12, 14, 12, 0, 0, 0, time.UTC,
	)

	organization, err := domain.NewOrganization(
		"organization-001",
		"Fieldlink Norte",
		"user-owner",
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := organization.AddMember(
		"user-admin",
		domain.OrganizationRoleAdmin,
		now.Add(time.Minute),
	); err != nil {
		t.Fatal(err)
	}

	if err := organization.AddMember(
		"user-operator",
		domain.OrganizationRoleOperator,
		now.Add(2*time.Minute),
	); err != nil {
		t.Fatal(err)
	}

	if err := repository.Create(
		context.Background(),
		organization,
	); err != nil {
		t.Fatal(err)
	}
}

func TestCreateOrganizationUsesAuthenticatedUserAsOwner(t *testing.T) {
	repository := newOrganizationRepositoryStub()

	clock := organizationTestClock{
		now: time.Date(
			2026, 12, 14, 12, 0, 0, 0, time.UTC,
		),
	}

	useCase, err := NewCreateOrganization(
		repository,
		organizationTestIDGenerator{id: "organization-001"},
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		context.Background(),
		CreateOrganizationCommand{Name: "Fieldlink Norte"},
	)
	if !errors.Is(err, ErrMissingIdentity) {
		t.Fatalf("error = %v, want ErrMissingIdentity", err)
	}

	result, err := useCase.Execute(
		organizationTestContext("user-owner"),
		CreateOrganizationCommand{Name: "Fieldlink Norte"},
	)
	if err != nil {
		t.Fatal(err)
	}

	organization, err := repository.FindByID(
		context.Background(),
		result.OrganizationID,
	)
	if err != nil {
		t.Fatal(err)
	}

	if organization.OwnerUserID() != "user-owner" {
		t.Fatalf("owner = %s, want user-owner", organization.OwnerUserID())
	}
}

func TestAddOrganizationMemberAuthorization(t *testing.T) {
	repository := newOrganizationRepositoryStub()
	createStoredTestOrganization(t, repository)

	clock := organizationTestClock{
		now: time.Date(
			2026, 12, 14, 13, 0, 0, 0, time.UTC,
		),
	}

	useCase, err := NewAddOrganizationMember(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	// Admin pode adicionar operator.
	err = useCase.Execute(
		organizationTestContext("user-admin"),
		AddOrganizationMemberCommand{
			OrganizationID: "organization-001",
			UserID:         "user-viewer",
			Role:           domain.OrganizationRoleViewer,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Admin não pode adicionar outro admin.
	err = useCase.Execute(
		organizationTestContext("user-admin"),
		AddOrganizationMemberCommand{
			OrganizationID: "organization-001",
			UserID:         "user-another-admin",
			Role:           domain.OrganizationRoleAdmin,
		},
	)
	if !errors.Is(err, ErrOrganizationForbidden) {
		t.Fatalf("error = %v, want ErrOrganizationForbidden", err)
	}

	// Viewer/operator não administra membros.
	err = useCase.Execute(
		organizationTestContext("user-operator"),
		AddOrganizationMemberCommand{
			OrganizationID: "organization-001",
			UserID:         "user-another",
			Role:           domain.OrganizationRoleViewer,
		},
	)
	if !errors.Is(err, ErrOrganizationForbidden) {
		t.Fatalf("error = %v, want ErrOrganizationForbidden", err)
	}
}

func TestChangeOrganizationMemberRoleRejectsAdminManagingAdmin(t *testing.T) {
	repository := newOrganizationRepositoryStub()
	createStoredTestOrganization(t, repository)

	// O owner adiciona um segundo admin.
	organization, err := repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := organization.AddMember(
		"user-another-admin",
		domain.OrganizationRoleAdmin,
		time.Now().UTC(),
	); err != nil {
		t.Fatal(err)
	}

	if err := repository.Update(
		context.Background(),
		organization,
	); err != nil {
		t.Fatal(err)
	}

	useCase, err := NewChangeOrganizationMemberRole(repository)
	if err != nil {
		t.Fatal(err)
	}

	err = useCase.Execute(
		organizationTestContext("user-admin"),
		ChangeOrganizationMemberRoleCommand{
			OrganizationID: "organization-001",
			UserID:         "user-another-admin",
			Role:           domain.OrganizationRoleViewer,
		},
	)

	if !errors.Is(err, ErrOrganizationForbidden) {
		t.Fatalf("error = %v, want ErrOrganizationForbidden", err)
	}
}

func TestTransferOrganizationOwnershipRequiresOwner(t *testing.T) {
	repository := newOrganizationRepositoryStub()
	createStoredTestOrganization(t, repository)

	useCase, err := NewTransferOrganizationOwnership(repository)
	if err != nil {
		t.Fatal(err)
	}

	// Admin não pode transferir propriedade.
	err = useCase.Execute(
		organizationTestContext("user-admin"),
		TransferOrganizationOwnershipCommand{
			OrganizationID: "organization-001",
			NewOwnerUserID: "user-operator",
		},
	)
	if !errors.Is(err, ErrOrganizationForbidden) {
		t.Fatalf("error = %v, want ErrOrganizationForbidden", err)
	}

	// Owner pode transferir para um membro ativo.
	err = useCase.Execute(
		organizationTestContext("user-owner"),
		TransferOrganizationOwnershipCommand{
			OrganizationID: "organization-001",
			NewOwnerUserID: "user-operator",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	organization, err := repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if organization.OwnerUserID() != "user-operator" {
		t.Fatalf("owner = %s, want user-operator", organization.OwnerUserID())
	}

	previousOwner, _ := organization.Member("user-owner")
	if previousOwner.Role != domain.OrganizationRoleAdmin {
		t.Fatalf("previous owner role = %s", previousOwner.Role)
	}
}

func TestRemoveOrganizationMemberAuthorization(t *testing.T) {
	repository := newOrganizationRepositoryStub()
	createStoredTestOrganization(t, repository)

	useCase, err := NewRemoveOrganizationMember(repository)
	if err != nil {
		t.Fatal(err)
	}

	// Admin pode remover operator.
	err = useCase.Execute(
		organizationTestContext("user-admin"),
		RemoveOrganizationMemberCommand{
			OrganizationID: "organization-001",
			UserID:         "user-operator",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Admin não pode remover outro admin.
	err = useCase.Execute(
		organizationTestContext("user-admin"),
		RemoveOrganizationMemberCommand{
			OrganizationID: "organization-001",
			UserID:         "user-owner",
		},
	)

	if !errors.Is(err, domain.ErrOrganizationOwnerProtected) {
		t.Fatalf("error = %v, want ErrOrganizationOwnerProtected", err)
	}

	organization, err := repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, exists := organization.Member("user-operator"); exists {
		t.Fatal("operator was not removed")
	}
}

func TestSuspendAndReactivateOrganizationRequireOwner(t *testing.T) {
	repository := newOrganizationRepositoryStub()
	createStoredTestOrganization(t, repository)

	suspend, err := NewSuspendOrganization(repository)
	if err != nil {
		t.Fatal(err)
	}

	reactivate, err := NewReactivateOrganization(repository)
	if err != nil {
		t.Fatal(err)
	}

	// Admin não pode suspender a organização.
	err = suspend.Execute(
		organizationTestContext("user-admin"),
		SuspendOrganizationCommand{
			OrganizationID: "organization-001",
		},
	)
	if !errors.Is(err, ErrOrganizationForbidden) {
		t.Fatalf("error = %v, want ErrOrganizationForbidden", err)
	}

	// Owner suspende.
	err = suspend.Execute(
		organizationTestContext("user-owner"),
		SuspendOrganizationCommand{
			OrganizationID: "organization-001",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	organization, err := repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if organization.Status() != domain.OrganizationStatusSuspended {
		t.Fatalf("status = %s, want suspended", organization.Status())
	}

	if organization.CanAccess("user-owner") {
		t.Fatal("suspended organization must block access")
	}

	// O owner continua podendo reativar.
	err = reactivate.Execute(
		organizationTestContext("user-owner"),
		ReactivateOrganizationCommand{
			OrganizationID: "organization-001",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	organization, err = repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if organization.Status() != domain.OrganizationStatusActive {
		t.Fatalf("status = %s, want active", organization.Status())
	}
}

func (r *organizationRepositoryStub) FindByUserID(
	_ context.Context,
	userID string,
) ([]*domain.Organization, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	organizations := make([]*domain.Organization, 0)

	for _, organization := range r.organizations {
		member, exists := organization.Member(userID)
		if !exists ||
			member.Status != domain.OrganizationMemberStatusActive {
			continue
		}

		copy, err := cloneTestOrganization(organization)
		if err != nil {
			return nil, err
		}

		organizations = append(organizations, copy)
	}

	return organizations, nil
}

func TestSetOrganizationMemberStatusAuthorization(t *testing.T) {
	repository := newOrganizationRepositoryStub()
	createStoredTestOrganization(t, repository)

	useCase, err := NewSetOrganizationMemberStatus(repository)
	if err != nil {
		t.Fatal(err)
	}

	// Admin pode suspender um operador.
	err = useCase.Execute(
		organizationTestContext("user-admin"),
		SetOrganizationMemberStatusCommand{
			OrganizationID: "organization-001",
			UserID:         "user-operator",
			Status:         domain.OrganizationMemberStatus("suspended"),
		},
	)
	if err != nil {
		t.Fatalf("admin could not suspend operator: %v", err)
	}

	organization, err := repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	member, exists := organization.Member("user-operator")
	if !exists {
		t.Fatal("operator was not found")
	}

	if member.Status != domain.OrganizationMemberStatus("suspended") {
		t.Fatalf("member status = %s, want suspended", member.Status)
	}

	if organization.CanAccess("user-operator") {
		t.Fatal("suspended member must not have organization access")
	}

	// Um operador não pode administrar membros.
	err = useCase.Execute(
		organizationTestContext("user-operator"),
		SetOrganizationMemberStatusCommand{
			OrganizationID: "organization-001",
			UserID:         "user-admin",
			Status:         domain.OrganizationMemberStatus("suspended"),
		},
	)
	if !errors.Is(err, ErrOrganizationForbidden) {
		t.Fatalf("error = %v, want ErrOrganizationForbidden", err)
	}

	// Owner pode reativar o operador.
	err = useCase.Execute(
		organizationTestContext("user-owner"),
		SetOrganizationMemberStatusCommand{
			OrganizationID: "organization-001",
			UserID:         "user-operator",
			Status:         domain.OrganizationMemberStatus("active"),
		},
	)
	if err != nil {
		t.Fatalf("owner could not reactivate operator: %v", err)
	}

	organization, err = repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	member, exists = organization.Member("user-operator")
	if !exists {
		t.Fatal("operator was not found after reactivation")
	}

	if member.Status != domain.OrganizationMemberStatus("active") {
		t.Fatalf("member status = %s, want active", member.Status)
	}

	if !organization.CanAccess("user-operator") {
		t.Fatal("reactivated member should have organization access")
	}
}
