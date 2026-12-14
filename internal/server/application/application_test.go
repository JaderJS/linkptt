package application

import (
	"context"
	"errors"
	"sort"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

// memoryRoomRepository is a test implementation of RoomRepository.
type memoryRoomRepository struct {
	rooms map[string]*domain.Room
}

func (r *memoryRoomRepository) FindByID(
	ctx context.Context,
	roomID string,
) (*domain.Room, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return r.rooms[roomID], nil
}

func (r *memoryRoomRepository) FindAll(
	ctx context.Context,
) ([]*domain.Room, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	roomIDs := make([]string, 0, len(r.rooms))

	for roomID := range r.rooms {
		roomIDs = append(roomIDs, roomID)
	}

	sort.Strings(roomIDs)

	rooms := make([]*domain.Room, 0, len(roomIDs))

	for _, roomID := range roomIDs {
		rooms = append(rooms, r.rooms[roomID])
	}

	return rooms, nil
}

// fixedClock is a controllable clock for tests.
type fixedClock struct {
	now time.Time
}

func (c *fixedClock) Now() time.Time {
	return c.now
}

// sequenceIDGenerator provides predictable IDs during tests.
type sequenceIDGenerator struct {
	ids   []string
	index int
	err   error
}

func (g *sequenceIDGenerator) NewID() (string, error) {
	if g.err != nil {
		return "", g.err
	}

	if g.index >= len(g.ids) {
		return "", errors.New("no more test IDs available")
	}

	id := g.ids[g.index]
	g.index++

	return id, nil
}

func newApplicationFixture(
	t *testing.T,
	participantIDs ...string,
) (
	*domain.Room,
	*memoryRoomRepository,
	*fixedClock,
) {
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

	room, err := domain.NewRoom("room-001")
	if err != nil {
		t.Fatal(err)
	}

	for _, id := range participantIDs {
		participant, err := domain.NewParticipant(id, "user-test-001", now)
		if err != nil {
			t.Fatal(err)
		}

		if err := room.AddParticipant(participant); err != nil {
			t.Fatal(err)
		}
	}

	repository := &memoryRoomRepository{
		rooms: map[string]*domain.Room{
			"room-001": room,
		},
	}

	clock := &fixedClock{
		now: now,
	}

	return room, repository, clock
}

func TestJoinRoom(t *testing.T) {
	_, repository, clock := newApplicationFixture(t)

	uc, err := NewJoinRoom(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		JoinRoomCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			UserID:        "user-test-001",
		},
	)

	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.Participant.ID != "terminal-a" {
		t.Fatalf("unexpected participant: %+v", result.Participant)
	}

	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(result.Events))
	}

	if result.Events[0].Type() != EventParticipantJoined {
		t.Fatalf(
			"event type = %s, want %s",
			result.Events[0].Type(),
			EventParticipantJoined,
		)
	}
}

func TestJoinRoomNotFound(t *testing.T) {
	_, repository, clock := newApplicationFixture(t)

	uc, err := NewJoinRoom(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		JoinRoomCommand{
			RoomID:        "unknown-room",
			ParticipantID: "terminal-a",
			UserID:        "user-test-001",
		},
	)

	if !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("expected ErrRoomNotFound, got %v", err)
	}
}

func TestRequestFloorGrantDenyAndIdempotency(t *testing.T) {
	_, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
		"terminal-b",
	)

	ids := &sequenceIDGenerator{
		ids: []string{
			"lease-a",
			"lease-a-retry",
			"lease-b",
		},
	}

	uc, err := NewRequestFloor(
		repository,
		ids,
		clock,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	// First request from terminal A.
	first, err := uc.Execute(
		context.Background(),
		RequestFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !first.Authorized || !first.NewlyGranted {
		t.Fatal("expected a new floor grant")
	}

	if first.Lease.ID != "lease-a" {
		t.Fatalf("unexpected lease ID: %s", first.Lease.ID)
	}

	if len(first.Events) != 1 ||
		first.Events[0].Type() != EventFloorGranted {
		t.Fatal("expected FloorGranted event")
	}

	// Repeated request from terminal A.
	retry, err := uc.Execute(
		context.Background(),
		RequestFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !retry.Authorized {
		t.Fatal("terminal A must remain authorized")
	}

	if retry.NewlyGranted {
		t.Fatal("retry must not create another grant")
	}

	if retry.Lease.ID != first.Lease.ID {
		t.Fatal("retry must return the original lease")
	}

	if len(retry.Events) != 0 {
		t.Fatal("retry must not emit another grant event")
	}

	// Terminal B tries to acquire the occupied floor.
	denied, err := uc.Execute(
		context.Background(),
		RequestFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-b",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !denied.Denied {
		t.Fatal("expected floor request to be denied")
	}

	if denied.DenialCode != FloorDenialCodeBusy {
		t.Fatalf("unexpected denial code: %s", denied.DenialCode)
	}
}

func TestLeaveRoomReleasesOwnedFloor(t *testing.T) {
	_, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	ids := &sequenceIDGenerator{
		ids: []string{"lease-a"},
	}

	requestUC, err := NewRequestFloor(
		repository,
		ids,
		clock,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = requestUC.Execute(
		context.Background(),
		RequestFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	leaveUC, err := NewLeaveRoom(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := leaveUC.Execute(
		context.Background(),
		LeaveRoomCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if len(result.Events) != 2 {
		t.Fatalf("events = %d, want 2", len(result.Events))
	}

	if result.Events[0].Type() != EventFloorReleased {
		t.Fatal("expected FloorReleased as first event")
	}

	if result.Events[1].Type() != EventParticipantLeft {
		t.Fatal("expected ParticipantLeft as second event")
	}
}

func TestReleaseFloor(t *testing.T) {
	_, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	requestUC, err := NewRequestFloor(
		repository,
		&sequenceIDGenerator{
			ids: []string{"lease-a"},
		},
		clock,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = requestUC.Execute(
		context.Background(),
		RequestFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	releaseUC, err := NewReleaseFloor(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := releaseUC.Execute(
		context.Background(),
		ReleaseFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !result.Released {
		t.Fatal("expected floor to be released")
	}

	if len(result.Events) != 1 ||
		result.Events[0].Type() != EventFloorReleased {
		t.Fatal("expected FloorReleased event")
	}
}

func TestReleaseFloorReportsExpiredLease(t *testing.T) {
	_, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	requestUC, err := NewRequestFloor(
		repository,
		&sequenceIDGenerator{
			ids: []string{"lease-a"},
		},
		clock,
		time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = requestUC.Execute(
		context.Background(),
		RequestFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	clock.now = clock.now.Add(2 * time.Second)

	releaseUC, err := NewReleaseFloor(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := releaseUC.Execute(
		context.Background(),
		ReleaseFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !result.Expired {
		t.Fatal("expected expired lease")
	}

	if result.Released {
		t.Fatal("expired lease must not be reported as released")
	}

	if len(result.Events) != 1 ||
		result.Events[0].Type() != EventFloorExpired {
		t.Fatal("expected FloorExpired event")
	}
}

func TestRequestFloorMapsBusyToDenial(t *testing.T) {
	room, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
		"terminal-b",
	)

	_, _, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		clock.Now(),
		10*time.Second,
	)

	if err != nil {
		t.Fatal(err)
	}

	uc, err := NewRequestFloor(
		repository,
		&sequenceIDGenerator{
			ids: []string{"lease-b"},
		},
		clock,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		RequestFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-b",
		},
	)

	if err != nil {
		t.Fatal(err)
	}

	if !result.Denied || result.Authorized {
		t.Fatal("expected a denied request")
	}
}

func TestRenewFloor(t *testing.T) {
	room, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	initialLease, granted, expired, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		clock.Now(),
		5*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !granted || expired != nil {
		t.Fatal("expected initial floor grant")
	}

	clock.now = clock.now.Add(3 * time.Second)

	uc, err := NewRenewFloor(
		repository,
		clock,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		RenewFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Renewed {
		t.Fatal("expected floor lease to be renewed")
	}

	if result.Expired {
		t.Fatal("renewed lease must not be expired")
	}

	if result.Lease == nil {
		t.Fatal("expected renewed lease")
	}

	if result.Lease.ID != initialLease.ID {
		t.Fatal("renewal must preserve lease ID")
	}

	if !result.Lease.GrantedAt.Equal(initialLease.GrantedAt) {
		t.Fatal("renewal must preserve original grant time")
	}

	expectedExpiry := clock.Now().Add(10 * time.Second)

	if !result.Lease.ExpiresAt.Equal(expectedExpiry) {
		t.Fatalf(
			"ExpiresAt = %v, want %v",
			result.Lease.ExpiresAt,
			expectedExpiry,
		)
	}

	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(result.Events))
	}

	if result.Events[0].Type() != EventFloorRenewed {
		t.Fatalf(
			"event type = %s, want %s",
			result.Events[0].Type(),
			EventFloorRenewed,
		)
	}
}

func TestRenewFloorReportsExpiredLease(t *testing.T) {
	room, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	_, granted, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		clock.Now(),
		2*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !granted {
		t.Fatal("expected initial floor grant")
	}

	clock.now = clock.now.Add(3 * time.Second)

	uc, err := NewRenewFloor(
		repository,
		clock,
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		RenewFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Expired {
		t.Fatal("expected expired lease")
	}

	if result.Renewed {
		t.Fatal("expired lease must not be renewed")
	}

	if result.Lease != nil {
		t.Fatal("expired lease must not be returned as active")
	}

	if len(result.Events) != 1 {
		t.Fatalf("events = %d, want 1", len(result.Events))
	}

	if result.Events[0].Type() != EventFloorExpired {
		t.Fatal("expected FloorExpired event")
	}

	if _, exists := room.CurrentFloor(clock.Now()); exists {
		t.Fatal("expired lease must no longer be active")
	}
}

func TestRenewFloorRejectsDifferentLease(t *testing.T) {
	_, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	room, err := repository.FindByID(
		context.Background(),
		"room-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	_, granted, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		clock.Now(),
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !granted {
		t.Fatal("expected initial floor grant")
	}

	uc, err := NewRenewFloor(repository, clock, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		RenewFloorCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "another-lease",
		},
	)

	if !errors.Is(err, domain.ErrFloorNotOwned) {
		t.Fatalf(
			"expected ErrFloorNotOwned, got %v",
			err,
		)
	}
}

func TestJoinRoomReturnsRoomSnapshot(t *testing.T) {
	room, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	// Simula uma concessão existente antes da entrada.
	_, granted, _, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		clock.Now(),
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !granted {
		t.Fatal("expected initial floor grant")
	}

	uc, err := NewJoinRoom(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		JoinRoomCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-b",
			UserID:        "user-test-001",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	snapshot := result.Snapshot

	if snapshot.RoomID != "room-001" {
		t.Fatalf(
			"Snapshot RoomID = %s, want room-001",
			snapshot.RoomID,
		)
	}

	if len(snapshot.Participants) != 2 {
		t.Fatalf(
			"Snapshot participants = %d, want 2",
			len(snapshot.Participants),
		)
	}

	if snapshot.Participants[0].ID != "terminal-a" ||
		snapshot.Participants[1].ID != "terminal-b" {
		t.Fatalf(
			"unexpected snapshot participants: %+v",
			snapshot.Participants,
		)
	}

	if snapshot.Floor == nil {
		t.Fatal("expected active floor in snapshot")
	}

	if snapshot.Floor.ParticipantID != "terminal-a" {
		t.Fatalf(
			"Floor owner = %s, want terminal-a",
			snapshot.Floor.ParticipantID,
		)
	}

	if snapshot.Floor.ID != "lease-a" {
		t.Fatalf(
			"Floor ID = %s, want lease-a",
			snapshot.Floor.ID,
		)
	}
}
