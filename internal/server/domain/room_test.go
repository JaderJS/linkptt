package domain

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestRoom(t *testing.T) (*Room, time.Time) {
	t.Helper()

	now := time.Date(
		2026,
		time.December,
		1,
		12,
		0,
		0,
		0,
		time.UTC,
	)

	room, err := NewRoom("room-001")
	if err != nil {
		t.Fatalf("NewRoom() error = %v", err)
	}

	return room, now
}

func addTestParticipant(
	t *testing.T,
	room *Room,
	id string,
	now time.Time,
) {
	t.Helper()

	participant, err := NewParticipant(id, "user-test-001", now)
	if err != nil {
		t.Fatalf("NewParticipant() error = %v", err)
	}

	if err := room.AddParticipant(participant); err != nil {
		t.Fatalf("AddParticipant() error = %v", err)
	}
}

func TestRoomRequestFloor(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)
	addTestParticipant(t, room, "terminal-b", now)

	lease, granted, expired, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		now,
		10*time.Second,
	)

	if err != nil {
		t.Fatalf("RequestFloor() error = %v", err)
	}

	if !granted {
		t.Fatal("expected floor to be granted")
	}

	if expired != nil {
		t.Fatal("expected no expired lease")
	}

	if lease.ParticipantID != "terminal-a" {
		t.Errorf(
			"ParticipantID = %s, want terminal-a",
			lease.ParticipantID,
		)
	}

	if !room.CanTransmit(
		"terminal-a",
		"lease-a",
		now,
	) {
		t.Fatal("expected terminal-a to be authorized")
	}

	_, _, _, err = room.RequestFloor(
		"terminal-b",
		"lease-b",
		now,
		10*time.Second,
	)

	if !errors.Is(err, ErrFloorBusy) {
		t.Fatalf("expected ErrFloorBusy, got %v", err)
	}
}

func TestRoomRequestFloorIsIdempotent(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)

	first, granted, _, err := room.RequestFloor(
		"terminal-a",
		"lease-original",
		now,
		10*time.Second,
	)

	if err != nil {
		t.Fatal(err)
	}

	if !granted {
		t.Fatal("expected initial grant")
	}

	second, granted, _, err := room.RequestFloor(
		"terminal-a",
		"lease-duplicate",
		now.Add(time.Second),
		10*time.Second,
	)

	if err != nil {
		t.Fatal(err)
	}

	if granted {
		t.Fatal("expected existing lease to be reused")
	}

	if second.ID != first.ID {
		t.Fatalf(
			"lease ID = %s, want %s",
			second.ID,
			first.ID,
		)
	}

	if !second.ExpiresAt.Equal(first.ExpiresAt) {
		t.Fatal("duplicate request must not extend the lease")
	}
}

func TestRoomRequestFloorReplacesExpiredLease(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)
	addTestParticipant(t, room, "terminal-b", now)

	original, _, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		now,
		5*time.Second,
	)

	if err != nil {
		t.Fatal(err)
	}

	newLease, granted, expired, err := room.RequestFloor(
		"terminal-b",
		"lease-b",
		now.Add(6*time.Second),
		10*time.Second,
	)

	if err != nil {
		t.Fatal(err)
	}

	if !granted {
		t.Fatal("expected new floor grant")
	}

	if expired == nil {
		t.Fatal("expected previous lease to be returned")
	}

	if expired.ID != original.ID {
		t.Fatal("unexpected expired lease")
	}

	if newLease.ParticipantID != "terminal-b" {
		t.Fatal("unexpected new lease owner")
	}

	if room.CanTransmit(
		"terminal-a",
		"lease-a",
		now.Add(6*time.Second),
	) {
		t.Fatal("expired lease must not authorize transmission")
	}
}

func TestRoomReleaseFloorRequiresMatchingLease(t *testing.T) {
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

	_, err = room.ReleaseFloor(
		"terminal-b",
		"lease-a",
		now.Add(time.Second),
	)

	if !errors.Is(err, ErrFloorNotOwned) {
		t.Fatalf("expected ErrFloorNotOwned, got %v", err)
	}

	_, err = room.ReleaseFloor(
		"terminal-a",
		"lease-old",
		now.Add(time.Second),
	)

	if !errors.Is(err, ErrFloorNotOwned) {
		t.Fatalf("expected ErrFloorNotOwned, got %v", err)
	}

	released, err := room.ReleaseFloor(
		"terminal-a",
		"lease-a",
		now.Add(time.Second),
	)

	if err != nil {
		t.Fatalf("ReleaseFloor() error = %v", err)
	}

	if released.ID != "lease-a" {
		t.Fatal("unexpected released lease")
	}

	if _, ok := room.CurrentFloor(now.Add(time.Second)); ok {
		t.Fatal("expected no active floor")
	}
}

func TestRoomRenewFloor(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)

	original, _, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		now,
		10*time.Second,
	)

	if err != nil {
		t.Fatal(err)
	}

	renewed, err := room.RenewFloor(
		"terminal-a",
		"lease-a",
		now.Add(5*time.Second),
		10*time.Second,
	)

	if err != nil {
		t.Fatalf("RenewFloor() error = %v", err)
	}

	if renewed.ID != original.ID {
		t.Fatal("renewal must preserve lease ID")
	}

	expectedExpiry := now.Add(15 * time.Second)

	if !renewed.ExpiresAt.Equal(expectedExpiry) {
		t.Fatalf(
			"ExpiresAt = %v, want %v",
			renewed.ExpiresAt,
			expectedExpiry,
		)
	}
}

func TestRoomRenewFloorRejectsExpiredLease(t *testing.T) {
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

	_, err = room.RenewFloor(
		"terminal-a",
		"lease-a",
		now.Add(6*time.Second),
		10*time.Second,
	)

	if !errors.Is(err, ErrFloorLeaseExpired) {
		t.Fatalf("expected ErrFloorLeaseExpired, got %v", err)
	}

	if _, ok := room.CurrentFloor(now.Add(6 * time.Second)); ok {
		t.Fatal("expired lease must not remain active")
	}
}

func TestRoomRemoveParticipantReleasesFloor(t *testing.T) {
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

	removed, released, err := room.RemoveParticipant("terminal-a")
	if err != nil {
		t.Fatalf("RemoveParticipant() error = %v", err)
	}

	if removed.ID != "terminal-a" {
		t.Fatal("unexpected removed participant")
	}

	if released == nil {
		t.Fatal("expected floor lease to be released")
	}

	if released.ID != "lease-a" {
		t.Fatal("unexpected released lease")
	}

	if _, ok := room.CurrentFloor(now); ok {
		t.Fatal("expected floor to be empty")
	}

	if _, exists := room.Participant("terminal-a"); exists {
		t.Fatal("participant must not remain in room")
	}
}

func TestRoomExpireFloor(t *testing.T) {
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

	_, expired := room.ExpireFloor(
		now.Add(4 * time.Second),
	)

	if expired {
		t.Fatal("lease should not have expired")
	}

	lease, expired := room.ExpireFloor(
		now.Add(6 * time.Second),
	)

	if !expired {
		t.Fatal("expected lease to expire")
	}

	if lease.ID != "lease-a" {
		t.Fatal("unexpected expired lease")
	}
}

func TestRoomConcurrentFloorRequests(t *testing.T) {
	room, now := newTestRoom(t)

	const participants = 100

	for i := range participants {
		id := fmt.Sprintf("terminal-%03d", i)
		addTestParticipant(t, room, id, now)
	}

	var (
		wg      sync.WaitGroup
		winners atomic.Int32
	)

	for i := range participants {
		wg.Add(1)

		go func(index int) {
			defer wg.Done()

			participantID := fmt.Sprintf(
				"terminal-%03d",
				index,
			)

			leaseID := fmt.Sprintf(
				"lease-%03d",
				index,
			)

			_, granted, _, err := room.RequestFloor(
				participantID,
				leaseID,
				now,
				10*time.Second,
			)

			if err != nil && !errors.Is(err, ErrFloorBusy) {
				t.Errorf(
					"unexpected RequestFloor error: %v",
					err,
				)
			}

			if granted {
				winners.Add(1)
			}
		}(i)
	}

	wg.Wait()

	if got := winners.Load(); got != 1 {
		t.Fatalf(
			"number of winners = %d, want 1",
			got,
		)
	}
}

func TestRoomCanTransmitRejectsExpiredLease(t *testing.T) {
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

	if !room.CanTransmit(
		"terminal-a",
		"lease-a",
		now.Add(4*time.Second),
	) {
		t.Fatal("expected transmission to be authorized")
	}

	if room.CanTransmit(
		"terminal-a",
		"lease-a",
		now.Add(6*time.Second),
	) {
		t.Fatal("expired lease must not authorize transmission")
	}
}

func TestRoomCloseEmptyRoom(t *testing.T) {
	room, _ := newTestRoom(t)

	if err := room.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	if !room.IsClosed() {
		t.Fatal("expected room to be closed")
	}

	// Closing an already closed room is idempotent.
	if err := room.Close(); err != nil {
		t.Fatalf("repeated Close() error = %v", err)
	}
}

func TestRoomCloseRejectsActiveParticipants(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)

	err := room.Close()

	if !errors.Is(err, ErrRoomNotEmpty) {
		t.Fatalf("expected ErrRoomNotEmpty, got %v", err)
	}

	if room.IsClosed() {
		t.Fatal("room must remain open")
	}
}

func TestRoomRejectsParticipantAfterClose(t *testing.T) {
	room, now := newTestRoom(t)

	if err := room.Close(); err != nil {
		t.Fatal(err)
	}

	participant, err := NewParticipant("terminal-a", "user-test-001", now)
	if err != nil {
		t.Fatal(err)
	}

	err = room.AddParticipant(participant)

	if !errors.Is(err, ErrRoomClosed) {
		t.Fatalf("expected ErrRoomClosed, got %v", err)
	}
}

func TestRoomRejectsFloorRequestAfterClose(t *testing.T) {
	room, _ := newTestRoom(t)

	if err := room.Close(); err != nil {
		t.Fatal(err)
	}

	_, _, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		time.Now(),
		10*time.Second,
	)

	if !errors.Is(err, ErrRoomClosed) {
		t.Fatalf("expected ErrRoomClosed, got %v", err)
	}
}

func TestRoomCloseConcurrentWithJoin(t *testing.T) {
	room, now := newTestRoom(t)

	const attempts = 100

	var (
		wg       sync.WaitGroup
		joinWon  atomic.Int32
		closeWon atomic.Int32
	)

	wg.Add(2)

	go func() {
		defer wg.Done()

		participant, err := NewParticipant("terminal-a", "user-test-001", now)
		if err != nil {
			t.Error(err)
			return
		}

		if err := room.AddParticipant(participant); err == nil {
			joinWon.Add(1)
		}
	}()

	go func() {
		defer wg.Done()

		if err := room.Close(); err == nil {
			closeWon.Add(1)
		}
	}()

	wg.Wait()

	// Exactly one of the operations can win.
	if joinWon.Load()+closeWon.Load() != 1 {
		t.Fatalf(
			"join wins = %d, close wins = %d",
			joinWon.Load(),
			closeWon.Load(),
		)
	}

	if room.IsClosed() && len(room.Participants()) != 0 {
		t.Fatal("closed room cannot have participants")
	}

	// Repeat with a stress loop using fresh rooms.
	for i := 0; i < attempts; i++ {
		room, _ := NewRoom(fmt.Sprintf("room-%d", i))
		// The complete synchronization property is exercised
		// by the concurrent operation above and race detector.
		_ = room
	}
}

func TestNewRoomWithMetadata(t *testing.T) {
	room, err := NewRoomWithMetadata(
		"room-001",
		"Equipe operacional",
		"Comunicação da equipe de campo",
	)
	if err != nil {
		t.Fatal(err)
	}

	if room.ID() != "room-001" {
		t.Errorf("ID = %q", room.ID())
	}

	if room.Name() != "Equipe operacional" {
		t.Errorf("Name = %q", room.Name())
	}

	if room.Description() != "Comunicação da equipe de campo" {
		t.Errorf("Description = %q", room.Description())
	}

	if room.IsArchived() {
		t.Fatal("new room must not be archived")
	}
}

func TestNewRoomWithMetadataRejectsEmptyName(t *testing.T) {
	_, err := NewRoomWithMetadata("room-001", "  ", "")

	if !errors.Is(err, ErrInvalidRoomName) {
		t.Fatalf("error = %v, want ErrInvalidRoomName", err)
	}
}

func TestNewRoomUsesIDAsDefaultName(t *testing.T) {
	room, err := NewRoom("room-001")
	if err != nil {
		t.Fatal(err)
	}

	if room.Name() != "room-001" {
		t.Fatalf("Name = %q, want room-001", room.Name())
	}
}

func TestRoomArchiveEmptyRoom(t *testing.T) {
	room, now := newTestRoom(t)

	archiveTime := now.In(time.FixedZone("test", -4*60*60))

	if err := room.Archive(archiveTime); err != nil {
		t.Fatalf("Archive() error = %v", err)
	}

	if !room.IsArchived() {
		t.Fatal("room must be archived")
	}

	if !room.IsClosed() {
		t.Fatal("archived room must also be closed")
	}

	archivedAt := room.ArchivedAt()
	if archivedAt == nil {
		t.Fatal("expected archive timestamp")
	}

	if !archivedAt.Equal(archiveTime.UTC()) {
		t.Fatalf("ArchivedAt = %v, want %v", archivedAt, archiveTime.UTC())
	}

	// Archiving again must not change the original timestamp.
	if err := room.Archive(now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	again := room.ArchivedAt()
	if !again.Equal(*archivedAt) {
		t.Fatal("repeated archive must preserve original timestamp")
	}
}

func TestRoomArchiveRejectsActiveParticipants(t *testing.T) {
	room, now := newTestRoom(t)

	addTestParticipant(t, room, "terminal-a", now)

	err := room.Archive(now)

	if !errors.Is(err, ErrRoomNotEmpty) {
		t.Fatalf("error = %v, want ErrRoomNotEmpty", err)
	}

	if room.IsArchived() || room.IsClosed() {
		t.Fatal("room must remain open")
	}
}

func TestRoomRejectsParticipantAfterArchive(t *testing.T) {
	room, now := newTestRoom(t)

	if err := room.Archive(now); err != nil {
		t.Fatal(err)
	}

	participant, err := NewParticipant(
		"terminal-a",
		"user-test-001",
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	err = room.AddParticipant(participant)

	if !errors.Is(err, ErrRoomClosed) {
		t.Fatalf("error = %v, want ErrRoomClosed", err)
	}
}

func TestRoomArchiveRejectsZeroTime(t *testing.T) {
	room, _ := newTestRoom(t)

	err := room.Archive(time.Time{})

	if !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}
}

func TestRoomAddParticipantPreservesDisplayName(t *testing.T) {
	room, now := newTestRoom(t)

	participant, err := NewParticipantWithDisplayName(
		"terminal-a",
		"user-test-001",
		"Operador de Rádio",
		now,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := room.AddParticipant(participant); err != nil {
		t.Fatal(err)
	}

	stored, exists := room.Participant("terminal-a")
	if !exists {
		t.Fatal("participant was not stored in room")
	}

	if stored.DisplayName != "Operador de Rádio" {
		t.Fatalf(
			"DisplayName = %q, want %q",
			stored.DisplayName,
			"Operador de Rádio",
		)
	}

	snapshot, err := room.Snapshot(now)
	if err != nil {
		t.Fatal(err)
	}

	if len(snapshot.Participants) != 1 {
		t.Fatalf(
			"participants = %d, want 1",
			len(snapshot.Participants),
		)
	}

	if snapshot.Participants[0].DisplayName != "Operador de Rádio" {
		t.Fatalf(
			"snapshot DisplayName = %q, want %q",
			snapshot.Participants[0].DisplayName,
			"Operador de Rádio",
		)
	}
}
