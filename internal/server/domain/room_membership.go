package domain

import (
	"strings"
	"time"
)

type RoomMembership struct {
	RoomID    string
	UserID    string
	SessionID string
	JoinedAt  time.Time
	KickedAt  *time.Time
}

func NewRoomMembership(
	roomID string,
	userID string,
	sessionID string,
	joinedAt time.Time,
) (RoomMembership, error) {
	roomID = strings.TrimSpace(roomID)
	userID = strings.TrimSpace(userID)
	sessionID = strings.TrimSpace(sessionID)

	if roomID == "" || userID == "" || sessionID == "" {
		return RoomMembership{}, ErrInvalidRoomMembership
	}

	if joinedAt.IsZero() {
		return RoomMembership{}, ErrInvalidTime
	}

	return RoomMembership{
		RoomID:    roomID,
		UserID:    userID,
		SessionID: sessionID,
		JoinedAt:  joinedAt.UTC(),
	}, nil
}

// RestoreRoomMembership reconstrói uma associação persistida.
func RestoreRoomMembership(
	roomID string,
	userID string,
	sessionID string,
	joinedAt time.Time,
	kickedAt *time.Time,
) (RoomMembership, error) {
	membership, err := NewRoomMembership(
		roomID,
		userID,
		sessionID,
		joinedAt,
	)
	if err != nil {
		return RoomMembership{}, err
	}

	if kickedAt != nil {
		if kickedAt.IsZero() || kickedAt.Before(membership.JoinedAt) {
			return RoomMembership{}, ErrInvalidRoomMembership
		}

		value := kickedAt.UTC()
		membership.KickedAt = &value
	}

	return membership, nil
}

func (m RoomMembership) IsActive() bool {
	return m.KickedAt == nil
}

// Kick revoga a associação de forma idempotente.
func (m *RoomMembership) Kick(now time.Time) error {
	if m == nil || m.RoomID == "" ||
		m.UserID == "" || m.SessionID == "" {
		return ErrInvalidRoomMembership
	}

	if now.IsZero() || now.Before(m.JoinedAt) {
		return ErrInvalidTime
	}

	if m.KickedAt != nil {
		return nil
	}

	kickedAt := now.UTC()
	m.KickedAt = &kickedAt

	return nil
}
