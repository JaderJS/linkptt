package domain

import (
	"testing"
	"time"
)

func TestRoomSnapshotEmpty(t *testing.T) {
	room, now := newTestRoom(t)

	snapshot, err := room.Snapshot(now)
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}

	if snapshot.RoomID != "room-001" {
		t.Errorf("RoomID = %s, want room-001", snapshot.RoomID)
	}

	if len(snapshot.Participants) != 0 {
		t.Errorf(
			"Participants length = %d, want 0",
			len(snapshot.Participants),
		)
	}

	if snapshot.Participants == nil {
		t.Fatal("Participants must not be nil")
	}

	if snapshot.Floor != nil {
		t.Fatal("expected no active floor")
	}
}

func TestRoomSnapshotWithParticipantsAndFloor(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-b", now)
	addTestParticipant(t, room, "terminal-a", now)

	_, granted, _, err := room.RequestFloor(
		"terminal-b",
		"lease-b",
		now,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !granted {
		t.Fatal("expected floor grant")
	}

	snapshot, err := room.Snapshot(now.Add(time.Second))
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}

	if len(snapshot.Participants) != 2 {
		t.Fatalf(
			"Participants length = %d, want 2",
			len(snapshot.Participants),
		)
	}

	if snapshot.Participants[0].ID != "terminal-a" ||
		snapshot.Participants[1].ID != "terminal-b" {
		t.Fatalf("participants are not sorted: %+v", snapshot.Participants)
	}

	if snapshot.Floor == nil {
		t.Fatal("expected active floor")
	}

	if snapshot.Floor.ID != "lease-b" {
		t.Errorf(
			"Floor ID = %s, want lease-b",
			snapshot.Floor.ID,
		)
	}

	if snapshot.Floor.ParticipantID != "terminal-b" {
		t.Errorf(
			"Floor ParticipantID = %s, want terminal-b",
			snapshot.Floor.ParticipantID,
		)
	}

	expectedExpiry := now.Add(10 * time.Second)
	if !snapshot.Floor.ExpiresAt.Equal(expectedExpiry) {
		t.Errorf(
			"Floor ExpiresAt = %v, want %v",
			snapshot.Floor.ExpiresAt,
			expectedExpiry,
		)
	}
}

func TestRoomSnapshotOmitsExpiredFloor(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)

	_, _, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		now,
		5*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	snapshot, err := room.Snapshot(now.Add(6 * time.Second))
	if err != nil {
		t.Fatalf("Snapshot() error = %v", err)
	}

	if snapshot.Floor != nil {
		t.Fatal("expired floor must not appear in snapshot")
	}

	if len(snapshot.Participants) != 1 {
		t.Fatal("participants must remain in snapshot")
	}
}

func TestRoomSnapshotReturnsIndependentData(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)

	_, _, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		now,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	first, err := room.Snapshot(now)
	if err != nil {
		t.Fatal(err)
	}

	first.Participants[0].ID = "modified"
	first.Floor.ID = "modified"

	second, err := room.Snapshot(now)
	if err != nil {
		t.Fatal(err)
	}

	if second.Participants[0].ID != "terminal-a" {
		t.Fatal("snapshot participants must be independent")
	}

	if second.Floor.ID != "lease-a" {
		t.Fatal("snapshot floor must be independent")
	}
}

func TestRoomSnapshotRejectsZeroTime(t *testing.T) {
	room, _ := newTestRoom(t)

	_, err := room.Snapshot(time.Time{})

	if err != ErrInvalidTime {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}
}
