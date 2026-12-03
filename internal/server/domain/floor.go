package domain

import (
	"strings"
	"time"
)

type FloorLease struct {
	ID            string
	ParticipantID string
	GrantedAt     time.Time
	ExpiresAt     time.Time
}

func NewFloorLease(
	id string,
	participantID string,
	now time.Time,
	ttl time.Duration,
) (FloorLease, error) {
	id = strings.TrimSpace(id)
	participantID = strings.TrimSpace(participantID)

	if id == "" {
		return FloorLease{}, ErrInvalidLeaseID
	}

	if participantID == "" {
		return FloorLease{}, ErrInvalidParticipantID
	}

	if now.IsZero() {
		return FloorLease{}, ErrInvalidTime
	}

	if ttl <= 0 {
		return FloorLease{}, ErrInvalidLeaseTTL
	}

	now = now.UTC()

	return FloorLease{
		ID:            id,
		ParticipantID: participantID,
		GrantedAt:     now,
		ExpiresAt:     now.Add(ttl),
	}, nil
}

// IsExpired reports whether the lease has expired.
func (l FloorLease) IsExpired(now time.Time) bool {
	if now.IsZero() {
		return true
	}

	return !now.Before(l.ExpiresAt)
}
