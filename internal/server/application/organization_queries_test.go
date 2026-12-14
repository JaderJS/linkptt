package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

func addOrganizationForQueryTest(
	t *testing.T,
	repository *organizationRepositoryStub,
	id string,
	ownerID string,
	memberID string,
) {
	t.Helper()

	now := time.Date(
		2026, 12, 14, 12, 0, 0, 0, time.UTC,
	)

	organization, err := domain.NewOrganization(
		id,
		"Organization "+id,
		ownerID,
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	if memberID != "" {
		if err := organization.AddMember(
			memberID,
			domain.OrganizationRoleViewer,
			now.Add(time.Minute),
		); err != nil {
			t.Fatal(err)
		}
	}

	if err := repository.Create(
		context.Background(),
		organization,
	); err != nil {
		t.Fatal(err)
	}
}

func TestListMyOrganizationsOnlyReturnsMemberships(t *testing.T) {
	repository := newOrganizationRepositoryStub()

	addOrganizationForQueryTest(
		t,
		repository,
		"organization-a",
		"user-owner-a",
		"user-current",
	)

	addOrganizationForQueryTest(
		t,
		repository,
		"organization-b",
		"user-current",
		"",
	)

	addOrganizationForQueryTest(
		t,
		repository,
		"organization-c",
		"user-owner-c",
		"user-another",
	)

	useCase, err := NewListMyOrganizations(repository)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(context.Background())
	if !errors.Is(err, ErrMissingIdentity) {
		t.Fatalf("error = %v, want ErrMissingIdentity", err)
	}

	organizations, err := useCase.Execute(
		organizationTestContext("user-current"),
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(organizations) != 2 {
		t.Fatalf("organizations = %d, want 2", len(organizations))
	}
}

func TestGetOrganizationRequiresMembership(t *testing.T) {
	repository := newOrganizationRepositoryStub()

	createStoredTestOrganization(t, repository)

	useCase, err := NewGetOrganization(repository)
	if err != nil {
		t.Fatal(err)
	}

	// Um usuário autenticado, mas sem vínculo, não pode consultar.
	_, err = useCase.Execute(
		organizationTestContext("user-outsider"),
		GetOrganizationCommand{
			OrganizationID: "organization-001",
		},
	)

	if !errors.Is(err, ErrOrganizationForbidden) {
		t.Fatalf("error = %v, want ErrOrganizationForbidden", err)
	}

	// Um membro ativo pode consultar.
	organization, err := useCase.Execute(
		organizationTestContext("user-operator"),
		GetOrganizationCommand{
			OrganizationID: "organization-001",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if organization.ID() != "organization-001" {
		t.Fatalf("organization ID = %s", organization.ID())
	}
}

func TestGetOrganizationReturnsNotFound(t *testing.T) {
	repository := newOrganizationRepositoryStub()

	useCase, err := NewGetOrganization(repository)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(
		organizationTestContext("user-owner"),
		GetOrganizationCommand{
			OrganizationID: "missing",
		},
	)

	if !errors.Is(err, ErrOrganizationNotFound) {
		t.Fatalf("error = %v, want ErrOrganizationNotFound", err)
	}
}
