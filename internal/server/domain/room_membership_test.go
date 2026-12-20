package domain

import (
	"errors"
	"testing"
	"time"
)

func TestNewRoomMembership(t *testing.T) {
	now := time.Date(
		2026, time.December, 20,
		12, 0, 0, 0,
		time.FixedZone("UTC-4", -4*60*60),
	)

	membership, err := NewRoomMembership(
		" room-001 ",
		" user-001 ",
		" session-001 ",
		now,
	)
	if err != nil {
		t.Fatalf("NewRoomMembership() error = %v", err)
	}

	if membership.RoomID != "room-001" {
		t.Errorf("RoomID = %q", membership.RoomID)
	}

	if membership.UserID != "user-001" {
		t.Errorf("UserID = %q", membership.UserID)
	}

	if membership.SessionID != "session-001" {
		t.Errorf("SessionID = %q", membership.SessionID)
	}

	if membership.JoinedAt.Location() != time.UTC {
		t.Error("JoinedAt must be normalized to UTC")
	}

	if !membership.IsActive() {
		t.Error("new membership must be active")
	}
}

func TestNewRoomMembershipRejectsInvalidData(t *testing.T) {
	now := time.Now().UTC()

	tests := []struct {
		name      string
		roomID    string
		userID    string
		sessionID string
		joinedAt  time.Time
		wantErr   error
	}{
		{
			name:      "missing room",
			userID:    "user-001",
			sessionID: "session-001",
			joinedAt:  now,
			wantErr:   ErrInvalidRoomMembership,
		},
		{
			name:      "missing user",
			roomID:    "room-001",
			sessionID: "session-001",
			joinedAt:  now,
			wantErr:   ErrInvalidRoomMembership,
		},
		{
			name:     "missing session",
			roomID:   "room-001",
			userID:   "user-001",
			joinedAt: now,
			wantErr:  ErrInvalidRoomMembership,
		},
		{
			name:      "missing join time",
			roomID:    "room-001",
			userID:    "user-001",
			sessionID: "session-001",
			wantErr:   ErrInvalidTime,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewRoomMembership(
				test.roomID,
				test.userID,
				test.sessionID,
				test.joinedAt,
			)

			if !errors.Is(err, test.wantErr) {
				t.Fatalf("error = %v, want %v", err, test.wantErr)
			}
		})
	}
}

func TestRoomMembershipKick(t *testing.T) {
	joinedAt := time.Date(
		2026, time.December, 20,
		12, 0, 0, 0,
		time.UTC,
	)

	kickedAt := joinedAt.Add(time.Hour)

	membership, err := NewRoomMembership(
		"room-001",
		"user-001",
		"session-001",
		joinedAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := membership.Kick(kickedAt); err != nil {
		t.Fatalf("Kick() error = %v", err)
	}

	if membership.IsActive() {
		t.Fatal("kicked membership must not be active")
	}

	if membership.KickedAt == nil ||
		!membership.KickedAt.Equal(kickedAt) {
		t.Fatal("unexpected kicked timestamp")
	}

	// Expulsar novamente não deve alterar o primeiro registro.
	if err := membership.Kick(kickedAt.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	if !membership.KickedAt.Equal(kickedAt) {
		t.Fatal("repeated kick changed the original timestamp")
	}
}

func TestRoomMembershipKickRejectsInvalidTime(t *testing.T) {
	joinedAt := time.Now().UTC()

	membership, err := NewRoomMembership(
		"room-001",
		"user-001",
		"session-001",
		joinedAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	err = membership.Kick(joinedAt.Add(-time.Second))
	if !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}
}

func TestRestoreRoomMembership(t *testing.T) {
	joinedAt := time.Now().UTC()
	kickedAt := joinedAt.Add(time.Hour)

	membership, err := RestoreRoomMembership(
		"room-001",
		"user-001",
		"session-001",
		joinedAt,
		&kickedAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	if membership.IsActive() {
		t.Fatal("restored kicked membership must be inactive")
	}

	_, err = RestoreRoomMembership(
		"room-001",
		"user-001",
		"session-001",
		kickedAt,
		&joinedAt,
	)
	if !errors.Is(err, ErrInvalidRoomMembership) {
		t.Fatalf("error = %v, want ErrInvalidRoomMembership", err)
	}
}
