package domain

import (
	"errors"
	"testing"
	"time"
)

func newTestOrganization(t *testing.T) *Organization {
	t.Helper()

	organization, err := NewOrganization(
		"organization-001",
		"Fieldlink Norte",
		"user-owner",
		time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}

	return organization
}

func TestNewOrganizationCreatesOwner(t *testing.T) {
	organization := newTestOrganization(t)

	if organization.ID() != "organization-001" {
		t.Fatalf("unexpected ID: %s", organization.ID())
	}

	if organization.Name() != "Fieldlink Norte" {
		t.Fatalf("unexpected name: %s", organization.Name())
	}

	if organization.OwnerUserID() != "user-owner" {
		t.Fatalf("unexpected owner: %s", organization.OwnerUserID())
	}

	if organization.Status() != OrganizationStatusActive {
		t.Fatalf("unexpected status: %s", organization.Status())
	}

	owner, exists := organization.Member("user-owner")
	if !exists {
		t.Fatal("organization owner must be a member")
	}

	if owner.Role != OrganizationRoleOwner {
		t.Fatalf("owner role = %s", owner.Role)
	}

	if owner.Status != OrganizationMemberStatusActive {
		t.Fatalf("owner status = %s", owner.Status)
	}
}

func TestNewOrganizationRejectsInvalidInput(t *testing.T) {
	now := time.Now().UTC()

	tests := []struct {
		name      string
		id        string
		orgName   string
		ownerID   string
		createdAt time.Time
		want      error
	}{
		{
			name:      "empty ID",
			id:        " ",
			orgName:   "Fieldlink",
			ownerID:   "user-owner",
			createdAt: now,
			want:      ErrInvalidOrganizationID,
		},
		{
			name:      "empty name",
			id:        "org-001",
			orgName:   " ",
			ownerID:   "user-owner",
			createdAt: now,
			want:      ErrInvalidOrganizationName,
		},
		{
			name:      "empty owner",
			id:        "org-001",
			orgName:   "Fieldlink",
			ownerID:   " ",
			createdAt: now,
			want:      ErrInvalidUserID,
		},
		{
			name:      "zero creation time",
			id:        "org-001",
			orgName:   "Fieldlink",
			ownerID:   "user-owner",
			createdAt: time.Time{},
			want:      ErrInvalidTime,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewOrganization(
				tt.id,
				tt.orgName,
				tt.ownerID,
				tt.createdAt,
			)

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestOrganizationAddMember(t *testing.T) {
	organization := newTestOrganization(t)

	err := organization.AddMember(
		"user-operator",
		OrganizationRoleOperator,
		time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}

	member, exists := organization.Member("user-operator")
	if !exists {
		t.Fatal("member was not added")
	}

	if member.Role != OrganizationRoleOperator {
		t.Fatalf("role = %s, want operator", member.Role)
	}

	if !organization.CanAccess("user-operator") {
		t.Fatal("active member should be able to access organization")
	}
}

func TestOrganizationAddMemberRejectsDuplicate(t *testing.T) {
	organization := newTestOrganization(t)

	now := time.Now().UTC()

	if err := organization.AddMember(
		"user-operator",
		OrganizationRoleOperator,
		now,
	); err != nil {
		t.Fatal(err)
	}

	err := organization.AddMember(
		"user-operator",
		OrganizationRoleViewer,
		now,
	)

	if !errors.Is(err, ErrOrganizationMemberAlreadyExists) {
		t.Fatalf("error = %v", err)
	}
}

func TestOrganizationCannotAddAnotherOwner(t *testing.T) {
	organization := newTestOrganization(t)

	err := organization.AddMember(
		"user-another-owner",
		OrganizationRoleOwner,
		time.Now().UTC(),
	)

	if !errors.Is(err, ErrInvalidOrganizationRole) {
		t.Fatalf("error = %v", err)
	}
}

func TestOrganizationChangeMemberRole(t *testing.T) {
	organization := newTestOrganization(t)
	now := time.Now().UTC()

	if err := organization.AddMember(
		"user-operator",
		OrganizationRoleOperator,
		now,
	); err != nil {
		t.Fatal(err)
	}

	if err := organization.ChangeMemberRole(
		"user-operator",
		OrganizationRoleAdmin,
	); err != nil {
		t.Fatal(err)
	}

	member, _ := organization.Member("user-operator")

	if member.Role != OrganizationRoleAdmin {
		t.Fatalf("role = %s, want admin", member.Role)
	}
}

func TestOrganizationProtectsOwner(t *testing.T) {
	organization := newTestOrganization(t)

	if err := organization.RemoveMember("user-owner"); !errors.Is(
		err,
		ErrOrganizationOwnerProtected,
	) {
		t.Fatalf("RemoveMember() error = %v", err)
	}

	if err := organization.ChangeMemberRole(
		"user-owner",
		OrganizationRoleAdmin,
	); !errors.Is(err, ErrOrganizationOwnerProtected) {
		t.Fatalf("ChangeMemberRole() error = %v", err)
	}

	if err := organization.SetMemberStatus(
		"user-owner",
		OrganizationMemberStatusSuspended,
	); !errors.Is(err, ErrOrganizationOwnerProtected) {
		t.Fatalf("SetMemberStatus() error = %v", err)
	}
}

func TestOrganizationTransferOwnership(t *testing.T) {
	organization := newTestOrganization(t)

	err := organization.AddMember(
		"user-next-owner",
		OrganizationRoleAdmin,
		time.Now().UTC(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := organization.TransferOwnership("user-next-owner"); err != nil {
		t.Fatal(err)
	}

	if organization.OwnerUserID() != "user-next-owner" {
		t.Fatalf("unexpected owner: %s", organization.OwnerUserID())
	}

	previousOwner, _ := organization.Member("user-owner")
	nextOwner, _ := organization.Member("user-next-owner")

	if previousOwner.Role != OrganizationRoleAdmin {
		t.Fatalf("previous owner role = %s", previousOwner.Role)
	}

	if nextOwner.Role != OrganizationRoleOwner {
		t.Fatalf("new owner role = %s", nextOwner.Role)
	}
}

func TestOrganizationTransferRejectsSuspendedMember(t *testing.T) {
	organization := newTestOrganization(t)

	if err := organization.AddMember(
		"user-next-owner",
		OrganizationRoleAdmin,
		time.Now().UTC(),
	); err != nil {
		t.Fatal(err)
	}

	if err := organization.SetMemberStatus(
		"user-next-owner",
		OrganizationMemberStatusSuspended,
	); err != nil {
		t.Fatal(err)
	}

	err := organization.TransferOwnership("user-next-owner")

	if !errors.Is(err, ErrOrganizationMemberSuspended) {
		t.Fatalf("error = %v", err)
	}
}

func TestOrganizationSuspendBlocksAccess(t *testing.T) {
	organization := newTestOrganization(t)

	if err := organization.AddMember(
		"user-operator",
		OrganizationRoleOperator,
		time.Now().UTC(),
	); err != nil {
		t.Fatal(err)
	}

	if err := organization.Suspend(); err != nil {
		t.Fatal(err)
	}

	if organization.CanAccess("user-owner") {
		t.Fatal("suspended organization must block owner access")
	}

	if organization.CanAccess("user-operator") {
		t.Fatal("suspended organization must block member access")
	}

	if err := organization.AddMember(
		"user-another",
		OrganizationRoleViewer,
		time.Now().UTC(),
	); !errors.Is(err, ErrOrganizationSuspended) {
		t.Fatalf("AddMember() error = %v", err)
	}

	if err := organization.Reactivate(); err != nil {
		t.Fatal(err)
	}

	if !organization.CanAccess("user-owner") {
		t.Fatal("reactivated organization should restore owner access")
	}
}

func TestOrganizationSuspendedMemberCannotAccess(t *testing.T) {
	organization := newTestOrganization(t)

	if err := organization.AddMember(
		"user-operator",
		OrganizationRoleOperator,
		time.Now().UTC(),
	); err != nil {
		t.Fatal(err)
	}

	if err := organization.SetMemberStatus(
		"user-operator",
		OrganizationMemberStatusSuspended,
	); err != nil {
		t.Fatal(err)
	}

	if organization.CanAccess("user-operator") {
		t.Fatal("suspended member must not have access")
	}
}
