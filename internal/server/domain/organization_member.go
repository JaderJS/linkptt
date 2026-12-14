package domain

import (
	"strings"
	"time"
)

type OrganizationRole string

const (
	OrganizationRoleOwner    OrganizationRole = "owner"
	OrganizationRoleAdmin    OrganizationRole = "admin"
	OrganizationRoleOperator OrganizationRole = "operator"
	OrganizationRoleViewer   OrganizationRole = "viewer"
)

type OrganizationMemberStatus string

const (
	OrganizationMemberStatusActive    OrganizationMemberStatus = "active"
	OrganizationMemberStatusSuspended OrganizationMemberStatus = "suspended"
)

type OrganizationMember struct {
	UserID   string
	Role     OrganizationRole
	Status   OrganizationMemberStatus
	JoinedAt time.Time
}

func NewOrganizationMember(
	userID string,
	role OrganizationRole,
	joinedAt time.Time,
) (OrganizationMember, error) {
	userID = strings.TrimSpace(userID)

	if userID == "" {
		return OrganizationMember{}, ErrInvalidUserID
	}

	if !validOrganizationRole(role) {
		return OrganizationMember{}, ErrInvalidOrganizationRole
	}

	if joinedAt.IsZero() {
		return OrganizationMember{}, ErrInvalidTime
	}

	return OrganizationMember{
		UserID:   userID,
		Role:     role,
		Status:   OrganizationMemberStatusActive,
		JoinedAt: joinedAt.UTC(),
	}, nil
}

func validOrganizationRole(role OrganizationRole) bool {
	switch role {
	case OrganizationRoleOwner,
		OrganizationRoleAdmin,
		OrganizationRoleOperator,
		OrganizationRoleViewer:
		return true
	default:
		return false
	}
}

func validOrganizationMemberStatus(
	status OrganizationMemberStatus,
) bool {
	switch status {
	case OrganizationMemberStatusActive,
		OrganizationMemberStatusSuspended:
		return true
	default:
		return false
	}
}
