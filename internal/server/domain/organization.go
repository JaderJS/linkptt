package domain

import (
	"sort"
	"strings"
	"sync"
	"time"
)

type OrganizationStatus string

const (
	OrganizationStatusActive    OrganizationStatus = "active"
	OrganizationStatusSuspended OrganizationStatus = "suspended"
)

type Organization struct {
	mu sync.RWMutex

	id          string
	name        string
	ownerUserID string
	status      OrganizationStatus
	createdAt   time.Time

	members map[string]OrganizationMember
}

func NewOrganization(
	id string,
	name string,
	ownerUserID string,
	createdAt time.Time,
) (*Organization, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	ownerUserID = strings.TrimSpace(ownerUserID)

	if id == "" {
		return nil, ErrInvalidOrganizationID
	}

	if name == "" {
		return nil, ErrInvalidOrganizationName
	}

	if ownerUserID == "" {
		return nil, ErrInvalidUserID
	}

	if createdAt.IsZero() {
		return nil, ErrInvalidTime
	}

	owner, err := NewOrganizationMember(
		ownerUserID,
		OrganizationRoleOwner,
		createdAt,
	)
	if err != nil {
		return nil, err
	}

	return &Organization{
		id:          id,
		name:        name,
		ownerUserID: ownerUserID,
		status:      OrganizationStatusActive,
		createdAt:   createdAt.UTC(),
		members: map[string]OrganizationMember{
			ownerUserID: owner,
		},
	}, nil
}

func (o *Organization) ID() string {
	return o.id
}

func (o *Organization) Name() string {
	if o == nil {
		return ""
	}

	o.mu.RLock()
	defer o.mu.RUnlock()

	return o.name
}

func (o *Organization) OwnerUserID() string {
	o.mu.RLock()
	defer o.mu.RUnlock()

	return o.ownerUserID
}

func (o *Organization) Status() OrganizationStatus {
	o.mu.RLock()
	defer o.mu.RUnlock()

	return o.status
}

func (o *Organization) CreatedAt() time.Time {
	return o.createdAt
}

func (o *Organization) Member(
	userID string,
) (OrganizationMember, bool) {
	if o == nil {
		return OrganizationMember{}, false
	}

	userID = strings.TrimSpace(userID)

	if userID == "" {
		return OrganizationMember{}, false
	}

	o.mu.RLock()
	defer o.mu.RUnlock()

	member, exists := o.members[userID]

	return member, exists
}

func (o *Organization) Members() []OrganizationMember {
	if o == nil {
		return nil
	}

	o.mu.RLock()
	defer o.mu.RUnlock()

	result := make(
		[]OrganizationMember,
		0,
		len(o.members),
	)

	for _, member := range o.members {
		result = append(result, member)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].UserID < result[j].UserID
	})

	return result
}

func (o *Organization) CanAccess(userID string) bool {
	if o == nil {
		return false
	}

	userID = strings.TrimSpace(userID)

	if userID == "" {
		return false
	}

	o.mu.RLock()
	defer o.mu.RUnlock()

	if o.status != OrganizationStatusActive {
		return false
	}

	member, exists := o.members[userID]

	return exists && member.Status == OrganizationMemberStatusActive
}

func (o *Organization) AddMember(
	userID string,
	role OrganizationRole,
	joinedAt time.Time,
) error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	if role == OrganizationRoleOwner {
		return ErrInvalidOrganizationRole
	}

	member, err := NewOrganizationMember(
		userID,
		role,
		joinedAt,
	)
	if err != nil {
		return err
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	if o.status != OrganizationStatusActive {
		return ErrOrganizationSuspended
	}

	if _, exists := o.members[member.UserID]; exists {
		return ErrOrganizationMemberAlreadyExists
	}

	o.members[member.UserID] = member

	return nil
}

func (o *Organization) ChangeMemberRole(
	userID string,
	role OrganizationRole,
) error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	userID = strings.TrimSpace(userID)

	if userID == "" {
		return ErrInvalidUserID
	}

	if !validOrganizationRole(role) ||
		role == OrganizationRoleOwner {
		return ErrInvalidOrganizationRole
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	member, exists := o.members[userID]
	if !exists {
		return ErrOrganizationMemberNotFound
	}

	if userID == o.ownerUserID {
		return ErrOrganizationOwnerProtected
	}

	member.Role = role
	o.members[userID] = member

	return nil
}

func (o *Organization) SetMemberStatus(
	userID string,
	status OrganizationMemberStatus,
) error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	userID = strings.TrimSpace(userID)

	if userID == "" {
		return ErrInvalidUserID
	}

	if !validOrganizationMemberStatus(status) {
		return ErrInvalidOrganizationMemberStatus
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	member, exists := o.members[userID]
	if !exists {
		return ErrOrganizationMemberNotFound
	}

	if userID == o.ownerUserID &&
		status != OrganizationMemberStatusActive {
		return ErrOrganizationOwnerProtected
	}

	member.Status = status
	o.members[userID] = member

	return nil
}

func (o *Organization) RemoveMember(userID string) error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	userID = strings.TrimSpace(userID)

	if userID == "" {
		return ErrInvalidUserID
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	if userID == o.ownerUserID {
		return ErrOrganizationOwnerProtected
	}

	if _, exists := o.members[userID]; !exists {
		return ErrOrganizationMemberNotFound
	}

	delete(o.members, userID)

	return nil
}

func (o *Organization) TransferOwnership(
	newOwnerUserID string,
) error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	newOwnerUserID = strings.TrimSpace(newOwnerUserID)

	if newOwnerUserID == "" {
		return ErrInvalidUserID
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	if newOwnerUserID == o.ownerUserID {
		return nil
	}

	newOwner, exists := o.members[newOwnerUserID]
	if !exists {
		return ErrOrganizationMemberNotFound
	}

	if newOwner.Status != OrganizationMemberStatusActive {
		return ErrOrganizationMemberSuspended
	}

	currentOwner := o.members[o.ownerUserID]
	currentOwner.Role = OrganizationRoleAdmin

	newOwner.Role = OrganizationRoleOwner

	o.members[o.ownerUserID] = currentOwner
	o.members[newOwnerUserID] = newOwner
	o.ownerUserID = newOwnerUserID

	return nil
}

func (o *Organization) Suspend() error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	o.status = OrganizationStatusSuspended

	return nil
}

func (o *Organization) Reactivate() error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	o.status = OrganizationStatusActive

	return nil
}

// RestoreOrganization reconstructs an organization from persisted state.
// It validates the aggregate invariants before returning it.
func RestoreOrganization(
	id string,
	name string,
	ownerUserID string,
	status OrganizationStatus,
	createdAt time.Time,
	members []OrganizationMember,
) (*Organization, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	ownerUserID = strings.TrimSpace(ownerUserID)

	if id == "" {
		return nil, ErrInvalidOrganizationID
	}
	if name == "" {
		return nil, ErrInvalidOrganizationName
	}
	if ownerUserID == "" {
		return nil, ErrInvalidUserID
	}
	if createdAt.IsZero() {
		return nil, ErrInvalidTime
	}

	if status != OrganizationStatusActive &&
		status != OrganizationStatusSuspended {
		return nil, ErrInvalidOrganizationStatus
	}

	if len(members) == 0 {
		return nil, ErrOrganizationOwnerProtected
	}

	restoredMembers := make(map[string]OrganizationMember, len(members))
	ownerCount := 0

	for _, member := range members {
		member.UserID = strings.TrimSpace(member.UserID)

		if member.UserID == "" {
			return nil, ErrInvalidUserID
		}
		if !validOrganizationRole(member.Role) {
			return nil, ErrInvalidOrganizationRole
		}
		if !validOrganizationMemberStatus(member.Status) {
			return nil, ErrInvalidOrganizationMemberStatus
		}
		if member.JoinedAt.IsZero() {
			return nil, ErrInvalidTime
		}

		if _, exists := restoredMembers[member.UserID]; exists {
			return nil, ErrOrganizationMemberAlreadyExists
		}

		if member.Role == OrganizationRoleOwner {
			ownerCount++

			if member.UserID != ownerUserID ||
				member.Status != OrganizationMemberStatusActive {
				return nil, ErrOrganizationOwnerProtected
			}
		}

		member.JoinedAt = member.JoinedAt.UTC()
		restoredMembers[member.UserID] = member
	}

	if ownerCount != 1 {
		return nil, ErrOrganizationOwnerProtected
	}

	if _, exists := restoredMembers[ownerUserID]; !exists {
		return nil, ErrOrganizationOwnerProtected
	}

	return &Organization{
		id:          id,
		name:        name,
		ownerUserID: ownerUserID,
		status:      status,
		createdAt:   createdAt.UTC(),
		members:     restoredMembers,
	}, nil
}

// Rename changes the organization's display name.
func (o *Organization) Rename(name string) error {
	if o == nil {
		return ErrInvalidOrganizationID
	}

	name = strings.TrimSpace(name)

	if name == "" {
		return ErrInvalidOrganizationName
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	o.name = name

	return nil
}
