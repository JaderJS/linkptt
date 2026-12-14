package domain

import (
	"strings"
	"time"
)

type Participant struct {
	ID       string
	UserID   string
	joinedAt time.Time
}

func NewParticipant(
	id string,
	userID string,
	joinedAt time.Time,
) (Participant, error) {
	id = strings.TrimSpace(id)
	userID = strings.TrimSpace(userID)

	if id == "" {
		return Participant{}, ErrInvalidParticipantID
	}
	if userID == "" {
		return Participant{}, ErrInvalidUserID
	}
	if joinedAt.IsZero() {
		return Participant{}, ErrInvalidTime
	}
	return Participant{
		ID:       id,
		UserID:   userID,
		joinedAt: joinedAt.UTC(),
	}, nil
}
