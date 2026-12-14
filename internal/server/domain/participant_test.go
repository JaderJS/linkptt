package domain

import (
	"errors"
	"testing"
	"time"
)

func TestNewParticipantAssociatesUser(t *testing.T) {
	now := time.Date(
		2026, 12, 14, 12, 0, 0, 0, time.UTC,
	)

	participant, err := NewParticipant(
		"participant-001",
		"user-123",
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	if participant.ID != "participant-001" {
		t.Fatalf("unexpected participant ID: %s", participant.ID)
	}

	if participant.UserID != "user-123" {
		t.Fatalf("UserID = %q, want user-123", participant.UserID)
	}
}

func TestNewParticipantRejectsEmptyUserID(t *testing.T) {
	now := time.Now()

	_, err := NewParticipant(
		"participant-001",
		" ",
		now,
	)

	if !errors.Is(err, ErrInvalidUserID) {
		t.Fatalf("error = %v, want ErrInvalidUserID", err)
	}
}
