package domain

import (
	"strings"
	"time"
)

type Participant struct {
	ID          string
	UserID      string
	DisplayName string
	joinedAt    time.Time
}

func NewParticipant(
	id string,
	userID string,
	joinedAt time.Time,
) (Participant, error) {
	return NewParticipantWithDisplayName(
		id,
		userID,
		userID,
		joinedAt,
	)
}

func NewParticipantWithDisplayName(
	id string,
	userID string,
	displayName string,
	joinedAt time.Time,
) (Participant, error) {
	id = strings.TrimSpace(id)
	userID = strings.TrimSpace(userID)
	displayName = strings.TrimSpace(displayName)

	if id == "" {
		return Participant{}, ErrInvalidParticipantID
	}

	if userID == "" {
		return Participant{}, ErrInvalidUserID
	}

	if joinedAt.IsZero() {
		return Participant{}, ErrInvalidTime
	}

	if displayName == "" {
		displayName = userID
	}

	return Participant{
		ID:          id,
		UserID:      userID,
		DisplayName: displayName,
		joinedAt:    joinedAt.UTC(),
	}, nil
}
