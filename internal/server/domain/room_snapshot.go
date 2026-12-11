package domain

import (
	"sort"
	"time"
)

// RoomSnapshot represents a consistent view of a room at a given time.
//
// Participants and Floor are captured under the same read lock,
// preventing inconsistent combinations during concurrent updates.
type RoomSnapshot struct {
	RoomID       string
	Participants []Participant
	Floor        *FloorLease
}

// Snapshot returns an independent snapshot of the room.
//
// Expired floor leases are omitted from the snapshot.
// The room itself is never modified by this operation.
func (r *Room) Snapshot(now time.Time) (RoomSnapshot, error) {
	if now.IsZero() {
		return RoomSnapshot{}, ErrInvalidTime
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	snapshot := RoomSnapshot{
		RoomID:       r.id,
		Participants: make([]Participant, 0, len(r.participants)),
	}

	for _, participant := range r.participants {
		snapshot.Participants = append(
			snapshot.Participants,
			participant,
		)
	}

	sort.Slice(
		snapshot.Participants,
		func(i, j int) bool {
			return snapshot.Participants[i].ID <
				snapshot.Participants[j].ID
		},
	)

	if r.floor != nil && !r.floor.IsExpired(now) {
		lease := *r.floor
		snapshot.Floor = &lease
	}

	return snapshot, nil
}
