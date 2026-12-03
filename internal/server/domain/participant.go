package domain

import (
	"strings"
	"time"
)

type Participant struct {
	ID       string
	joinedAt time.Time
}

func NewParticipant(
	id string,
	joinedAt time.Time,
) (Participant, error) {
	id = strings.TrimSpace(id)

	if id == "" {
		return Participant{}, ErrInvalidParticipantID
	}
	if joinedAt.IsZero() {
		return Participant{}, ErrInvalidTime
	}
	return Participant{
		ID:       id,
		joinedAt: joinedAt.UTC(),
	}, nil
}
