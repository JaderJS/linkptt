package domain

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// Room represents a PTT communication room.
//
// Room is an aggregate root. All state transitions must pass through
// its methods to preserve domain invariants.
//
// Room must not be copied after its first use.
type Room struct {
	mu sync.RWMutex

	id          string
	name        string
	description string
	archivedAt  *time.Time

	participants map[string]Participant
	floor        *FloorLease
	closed       bool
}

func NewRoom(id string) (*Room, error) {
	id = strings.TrimSpace(id)

	return NewRoomWithMetadata(id, id, "")
}

// NewRoomWithMetadata creates a room with its identifying metadata.
func NewRoomWithMetadata(
	id string,
	name string,
	description string,
) (*Room, error) {
	id = strings.TrimSpace(id)
	name = strings.TrimSpace(name)
	description = strings.TrimSpace(description)

	if id == "" {
		return nil, ErrInvalidRoomID
	}

	if name == "" {
		return nil, ErrInvalidRoomName
	}

	return &Room{
		id:           id,
		name:         name,
		description:  description,
		participants: make(map[string]Participant),
	}, nil
}

// ID returns the room identifier.
func (r *Room) ID() string {
	return r.id
}

// AddParticipant adds a participant to the room.
func (r *Room) AddParticipant(
	participant Participant,
) error {
	normalized, err := NewParticipantWithDisplayName(
		participant.ID,
		participant.UserID,
		participant.DisplayName,
		participant.joinedAt,
	)
	if err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return ErrRoomClosed
	}

	if _, exists := r.participants[normalized.ID]; exists {
		return ErrParticipantAlreadyJoined
	}

	r.participants[normalized.ID] = normalized

	return nil
}

// Name returns the room name.
func (r *Room) Name() string {
	return r.name
}

// Description returns the room description.
func (r *Room) Description() string {
	return r.description
}

// IsArchived reports whether the room has been archived.
func (r *Room) IsArchived() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.archivedAt != nil
}

// ArchivedAt returns an independent copy of the archive timestamp.
func (r *Room) ArchivedAt() *time.Time {
	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.archivedAt == nil {
		return nil
	}

	archivedAt := *r.archivedAt
	return &archivedAt
}

// RemoveParticipant removes a participant from the room.
//
// If the participant currently owns the floor, the associated lease
// is also released.
//
// The released lease is returned so the application layer can publish
// the corresponding domain event.
func (r *Room) RemoveParticipant(
	participantID string,
) (Participant, *FloorLease, error) {
	participantID = strings.TrimSpace(participantID)

	if participantID == "" {
		return Participant{}, nil, ErrInvalidParticipantID
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return Participant{}, nil, ErrRoomClosed
	}

	participant, exists := r.participants[participantID]
	if !exists {
		return Participant{}, nil, ErrParticipantNotFound
	}

	delete(r.participants, participantID)

	var releasedLease *FloorLease

	if r.floor != nil &&
		r.floor.ParticipantID == participantID {

		lease := *r.floor
		releasedLease = &lease

		r.floor = nil
	}

	return participant, releasedLease, nil
}

// Participant returns a participant by ID.
func (r *Room) Participant(
	participantID string,
) (Participant, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	participant, exists := r.participants[participantID]

	return participant, exists
}

// Participants returns a snapshot of the room participants.
//
// The returned slice is independent of the internal map.
func (r *Room) Participants() []Participant {
	r.mu.RLock()
	defer r.mu.RUnlock()

	result := make(
		[]Participant,
		0,
		len(r.participants),
	)

	for _, participant := range r.participants {
		result = append(result, participant)
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})

	return result
}

// RequestFloor requests transmission permission.
//
// Returns:
//   - lease: the granted or existing lease.
//   - granted: true if a new lease was created.
//   - expired: a previous expired lease, if one was replaced.
//   - error: the reason why the request failed.
func (r *Room) RequestFloor(
	participantID string,
	leaseID string,
	now time.Time,
	ttl time.Duration,
) (
	lease FloorLease,
	granted bool,
	expired *FloorLease,
	err error,
) {
	participantID = strings.TrimSpace(participantID)
	leaseID = strings.TrimSpace(leaseID)

	if participantID == "" {
		return FloorLease{}, false, nil, ErrInvalidParticipantID
	}

	if leaseID == "" {
		return FloorLease{}, false, nil, ErrInvalidLeaseID
	}

	if now.IsZero() {
		return FloorLease{}, false, nil, ErrInvalidTime
	}

	if ttl <= 0 {
		return FloorLease{}, false, nil, ErrInvalidLeaseTTL
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return FloorLease{}, false, nil, ErrRoomClosed
	}

	// Only room members can request transmission.
	if _, exists := r.participants[participantID]; !exists {
		return FloorLease{}, false, nil, ErrParticipantNotFound
	}

	// Check whether the floor is already occupied.
	if r.floor != nil {
		if r.floor.IsExpired(now) {
			previous := *r.floor

			expired = &previous
			r.floor = nil

		} else if r.floor.ParticipantID == participantID {
			// Repeated request from the current owner.
			//
			// Return the existing lease without creating another one.
			return *r.floor, false, nil, nil

		} else {
			// Another participant currently owns the floor.
			return FloorLease{}, false, nil, ErrFloorBusy
		}
	}

	newLease, err := NewFloorLease(
		leaseID,
		participantID,
		now,
		ttl,
	)
	if err != nil {
		return FloorLease{}, false, expired, err
	}

	r.floor = &newLease

	return newLease, true, expired, nil
}

// RenewFloor extends the expiration of an active lease.
//
// The lease ID and participant ID must match the current owner.
func (r *Room) RenewFloor(
	participantID string,
	leaseID string,
	now time.Time,
	ttl time.Duration,
) (FloorLease, error) {
	participantID = strings.TrimSpace(participantID)
	leaseID = strings.TrimSpace(leaseID)

	if participantID == "" {
		return FloorLease{}, ErrInvalidParticipantID
	}

	if leaseID == "" {
		return FloorLease{}, ErrInvalidLeaseID
	}

	if now.IsZero() {
		return FloorLease{}, ErrInvalidTime
	}

	if ttl <= 0 {
		return FloorLease{}, ErrInvalidLeaseTTL
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return FloorLease{}, ErrRoomClosed
	}

	if r.floor == nil {
		return FloorLease{}, ErrFloorNotActive
	}

	if r.floor.IsExpired(now) {
		expired := *r.floor

		r.floor = nil

		return expired, ErrFloorLeaseExpired
	}

	if r.floor.ParticipantID != participantID ||
		r.floor.ID != leaseID {
		return FloorLease{}, ErrFloorNotOwned
	}

	r.floor.ExpiresAt = now.UTC().Add(ttl)

	return *r.floor, nil
}

// ReleaseFloor releases an active transmission lease.
func (r *Room) ReleaseFloor(
	participantID string,
	leaseID string,
	now time.Time,
) (FloorLease, error) {
	participantID = strings.TrimSpace(participantID)
	leaseID = strings.TrimSpace(leaseID)

	if participantID == "" {
		return FloorLease{}, ErrInvalidParticipantID
	}

	if leaseID == "" {
		return FloorLease{}, ErrInvalidLeaseID
	}

	if now.IsZero() {
		return FloorLease{}, ErrInvalidTime
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return FloorLease{}, ErrRoomClosed
	}

	if r.floor == nil {
		return FloorLease{}, ErrFloorNotActive
	}

	if r.floor.IsExpired(now) {
		expired := *r.floor

		r.floor = nil

		return expired, ErrFloorLeaseExpired
	}

	if r.floor.ParticipantID != participantID ||
		r.floor.ID != leaseID {
		return FloorLease{}, ErrFloorNotOwned
	}

	released := *r.floor

	r.floor = nil

	return released, nil
}

// ExpireFloor removes an expired transmission lease.
//
// This method will later be called by an application-level scheduler.
func (r *Room) ExpireFloor(
	now time.Time,
) (FloorLease, bool) {
	if now.IsZero() {
		return FloorLease{}, false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return FloorLease{}, false
	}

	if r.floor == nil || !r.floor.IsExpired(now) {
		return FloorLease{}, false
	}

	expired := *r.floor

	r.floor = nil

	return expired, true
}

// CurrentFloor returns the current lease if it has not expired.
func (r *Room) CurrentFloor(
	now time.Time,
) (FloorLease, bool) {
	if now.IsZero() {
		return FloorLease{}, false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.closed {
		return FloorLease{}, false
	}

	if r.floor == nil || r.floor.IsExpired(now) {
		return FloorLease{}, false
	}

	return *r.floor, true
}

// CanTransmit reports whether a participant currently owns the floor.
func (r *Room) CanTransmit(
	participantID string,
	leaseID string,
	now time.Time,
) bool {
	participantID = strings.TrimSpace(participantID)
	leaseID = strings.TrimSpace(leaseID)

	if participantID == "" || leaseID == "" || now.IsZero() {
		return false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	if r.closed {
		return false
	}

	if r.floor == nil {
		return false
	}

	if r.floor.IsExpired(now) {
		return false
	}

	return r.floor.ParticipantID == participantID &&
		r.floor.ID == leaseID
}

// IsClosed reports whether the room has been closed.
func (r *Room) IsClosed() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return r.closed
}

// Close closes the room.
//
// A room can only be closed when it has no participants
// and no active transmission lease.
//
// Closing an already closed room is idempotent.
func (r *Room) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return nil
	}

	if len(r.participants) > 0 || r.floor != nil {
		return ErrRoomNotEmpty
	}

	r.closed = true

	return nil
}

// Archive archives the room without removing its historical data.
//
// A room can only be archived when it has no participants
// and no active transmission lease.
//
// Archiving an already archived room is idempotent.
func (r *Room) Archive(now time.Time) error {
	if now.IsZero() {
		return ErrInvalidTime
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.archivedAt != nil {
		return nil
	}

	if r.closed {
		return ErrRoomClosed
	}

	if len(r.participants) > 0 || r.floor != nil {
		return ErrRoomNotEmpty
	}

	archivedAt := now.UTC()

	r.archivedAt = &archivedAt
	r.closed = true

	return nil
}
