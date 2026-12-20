package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type joinRoomWithPasswordTestRooms struct {
	room  *domain.Room
	err   error
	calls int
}

func (r *joinRoomWithPasswordTestRooms) FindByID(
	ctx context.Context,
	roomID string,
) (*domain.Room, error) {
	r.calls++

	if r.err != nil {
		return nil, r.err
	}

	if r.room == nil || r.room.ID() != roomID {
		return nil, nil
	}

	return r.room, nil
}

func (r *joinRoomWithPasswordTestRooms) FindAll(
	context.Context,
) ([]*domain.Room, error) {
	return nil, nil
}

type joinRoomWithPasswordTestCredentials struct {
	passwordHash string
	err          error
	calls        int
}

func (r *joinRoomWithPasswordTestCredentials) StorePasswordHash(
	context.Context,
	string,
	string,
	time.Time,
) error {
	return nil
}

func (r *joinRoomWithPasswordTestCredentials) FindPasswordHash(
	context.Context,
	string,
) (string, error) {
	r.calls++
	return r.passwordHash, r.err
}

type joinRoomWithPasswordTestHasher struct {
	expectedHash     string
	expectedPassword string
	valid            bool
	err              error
	calls            int
}

func (h *joinRoomWithPasswordTestHasher) Hash(
	string,
) (string, error) {
	return "", nil
}

func (h *joinRoomWithPasswordTestHasher) Verify(
	encodedHash string,
	password string,
) (bool, error) {
	h.calls++

	if h.err != nil {
		return false, h.err
	}

	if encodedHash != h.expectedHash ||
		password != h.expectedPassword {
		return false, nil
	}

	return h.valid, nil
}

type joinRoomWithPasswordTestMemberships struct {
	items       map[string]domain.RoomMembership
	createErr   error
	createCalls int
	findCalls   int
}

func newJoinRoomWithPasswordTestMemberships() *joinRoomWithPasswordTestMemberships {
	return &joinRoomWithPasswordTestMemberships{
		items: make(map[string]domain.RoomMembership),
	}
}

func roomMembershipTestKey(
	roomID string,
	userID string,
	sessionID string,
) string {
	return roomID + "\x00" + userID + "\x00" + sessionID
}

func (r *joinRoomWithPasswordTestMemberships) Create(
	ctx context.Context,
	membership domain.RoomMembership,
) error {
	r.createCalls++

	if r.createErr != nil {
		return r.createErr
	}

	key := roomMembershipTestKey(
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
	)

	if _, exists := r.items[key]; exists {
		return domain.ErrRoomMembershipAlreadyExists
	}

	r.items[key] = membership

	return nil
}

func (r *joinRoomWithPasswordTestMemberships) FindByRoomUserSession(
	ctx context.Context,
	roomID string,
	userID string,
	sessionID string,
) (domain.RoomMembership, bool, error) {
	r.findCalls++

	membership, exists := r.items[roomMembershipTestKey(roomID, userID, sessionID)]

	return membership, exists, nil
}

func (r *joinRoomWithPasswordTestMemberships) ListActiveByUserSession(
	context.Context,
	string,
	string,
) ([]domain.RoomMembership, error) {
	return nil, nil
}

func (r *joinRoomWithPasswordTestMemberships) Kick(
	context.Context,
	string,
	string,
	string,
	time.Time,
) error {
	return nil
}

func (r *joinRoomWithPasswordTestMemberships) DeleteByUserSession(
	context.Context,
	string,
	string,
) error {
	return nil
}

type joinRoomWithPasswordTestClock struct {
	now time.Time
}

func (c *joinRoomWithPasswordTestClock) Now() time.Time {
	return c.now
}

type joinRoomWithPasswordFixture struct {
	useCase     *JoinRoomWithPassword
	rooms       *joinRoomWithPasswordTestRooms
	credentials *joinRoomWithPasswordTestCredentials
	memberships *joinRoomWithPasswordTestMemberships
	hasher      *joinRoomWithPasswordTestHasher
	clock       *joinRoomWithPasswordTestClock
	ctx         context.Context
}

func newJoinRoomWithPasswordFixture(
	t *testing.T,
) *joinRoomWithPasswordFixture {
	t.Helper()

	room, err := domain.NewRoomWithMetadata(
		"room-001",
		"Equipe Alfa",
		"",
	)
	if err != nil {
		t.Fatal(err)
	}

	rooms := &joinRoomWithPasswordTestRooms{
		room: room,
	}

	credentials := &joinRoomWithPasswordTestCredentials{
		err: domain.ErrRoomCredentialNotFound,
	}

	memberships := newJoinRoomWithPasswordTestMemberships()

	hasher := &joinRoomWithPasswordTestHasher{}

	clock := &joinRoomWithPasswordTestClock{
		now: time.Date(
			2026, time.December, 20,
			12, 0, 0, 0,
			time.UTC,
		),
	}

	useCase, err := NewJoinRoomWithPassword(
		rooms,
		credentials,
		memberships,
		hasher,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := WithIdentity(
		context.Background(),
		Identity{
			UserID:    "user-001",
			SessionID: "session-001",
		},
	)

	return &joinRoomWithPasswordFixture{
		useCase:     useCase,
		rooms:       rooms,
		credentials: credentials,
		memberships: memberships,
		hasher:      hasher,
		clock:       clock,
		ctx:         ctx,
	}
}

func TestJoinRoomWithPasswordJoinsPublicRoom(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	result, err := f.useCase.Execute(
		f.ctx,
		JoinRoomWithPasswordCommand{
			RoomID: " room-001 ",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Created {
		t.Fatal("expected membership to be created")
	}

	if result.Membership.RoomID != "room-001" ||
		result.Membership.UserID != "user-001" ||
		result.Membership.SessionID != "session-001" {
		t.Fatalf("unexpected membership: %+v", result.Membership)
	}

	if !result.Membership.IsActive() {
		t.Fatal("expected active membership")
	}

	if f.hasher.calls != 0 {
		t.Fatalf("hasher calls = %d, want 0", f.hasher.calls)
	}

	if f.memberships.createCalls != 1 {
		t.Fatalf(
			"membership create calls = %d, want 1",
			f.memberships.createCalls,
		)
	}
}

func TestJoinRoomWithPasswordJoinsProtectedRoom(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	f.credentials.passwordHash = "argon2id-test-hash"
	f.credentials.err = nil

	f.hasher.expectedHash = "argon2id-test-hash"
	f.hasher.expectedPassword = "senha correta"
	f.hasher.valid = true

	result, err := f.useCase.Execute(
		f.ctx,
		JoinRoomWithPasswordCommand{
			RoomID:   "room-001",
			Password: "senha correta",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Created {
		t.Fatal("expected membership to be created")
	}

	if f.hasher.calls != 1 {
		t.Fatalf("hasher calls = %d, want 1", f.hasher.calls)
	}
}

func TestJoinRoomWithPasswordRejectsInvalidPassword(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	f.credentials.passwordHash = "argon2id-test-hash"
	f.credentials.err = nil

	f.hasher.expectedHash = "argon2id-test-hash"
	f.hasher.expectedPassword = "senha correta"
	f.hasher.valid = false

	_, err := f.useCase.Execute(
		f.ctx,
		JoinRoomWithPasswordCommand{
			RoomID:   "room-001",
			Password: "senha errada",
		},
	)

	if !errors.Is(err, ErrInvalidRoomPassword) {
		t.Fatalf(
			"error = %v, want ErrInvalidRoomPassword",
			err,
		)
	}

	if f.memberships.createCalls != 0 {
		t.Fatal("membership must not be created for invalid password")
	}
}

func TestJoinRoomWithPasswordReusesActiveMembership(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	existing, err := domain.NewRoomMembership(
		"room-001",
		"user-001",
		"session-001",
		f.clock.now.Add(-time.Minute),
	)
	if err != nil {
		t.Fatal(err)
	}

	f.memberships.items[roomMembershipTestKey(
		"room-001",
		"user-001",
		"session-001",
	)] = existing

	result, err := f.useCase.Execute(
		f.ctx,
		JoinRoomWithPasswordCommand{
			RoomID: "room-001",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.Created {
		t.Fatal("existing membership must not be recreated")
	}

	if !result.Membership.JoinedAt.Equal(existing.JoinedAt) {
		t.Fatal("existing membership timestamp must be preserved")
	}

	if f.credentials.calls != 0 {
		t.Fatal("password must not be checked for an active membership")
	}

	if f.memberships.createCalls != 0 {
		t.Fatal("membership must not be created again")
	}
}

func TestJoinRoomWithPasswordRejectsKickedMembership(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	joinedAt := f.clock.now.Add(-time.Minute)
	kickedAt := f.clock.now.Add(-time.Second)

	existing, err := domain.RestoreRoomMembership(
		"room-001",
		"user-001",
		"session-001",
		joinedAt,
		&kickedAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	f.memberships.items[roomMembershipTestKey(
		"room-001",
		"user-001",
		"session-001",
	)] = existing

	_, err = f.useCase.Execute(
		f.ctx,
		JoinRoomWithPasswordCommand{
			RoomID:   "room-001",
			Password: "senha correta",
		},
	)

	if !errors.Is(err, ErrRoomMembershipKicked) {
		t.Fatalf(
			"error = %v, want ErrRoomMembershipKicked",
			err,
		)
	}

	if f.credentials.calls != 0 {
		t.Fatal("password must not be checked after a kick")
	}

	if f.memberships.createCalls != 0 {
		t.Fatal("kicked membership must not be recreated")
	}
}

func TestJoinRoomWithPasswordRequiresSessionID(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	ctx := WithIdentity(
		context.Background(),
		Identity{
			UserID: "user-001",
		},
	)

	_, err := f.useCase.Execute(
		ctx,
		JoinRoomWithPasswordCommand{
			RoomID: "room-001",
		},
	)

	if !errors.Is(err, ErrRoomMembershipSessionRequired) {
		t.Fatalf(
			"error = %v, want ErrRoomMembershipSessionRequired",
			err,
		)
	}

	if f.rooms.calls != 0 {
		t.Fatal("room repository must not be called without a session")
	}
}

func TestJoinRoomWithPasswordRejectsClosedRoom(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	if err := f.rooms.room.Close(); err != nil {
		t.Fatal(err)
	}

	_, err := f.useCase.Execute(
		f.ctx,
		JoinRoomWithPasswordCommand{
			RoomID: "room-001",
		},
	)

	if !errors.Is(err, ErrRoomNotJoinable) {
		t.Fatalf("error = %v, want ErrRoomNotJoinable", err)
	}

	if f.memberships.createCalls != 0 {
		t.Fatal("membership must not be created for a closed room")
	}
}

func TestJoinRoomWithPasswordRejectsCanceledContext(t *testing.T) {
	f := newJoinRoomWithPasswordFixture(t)

	ctx, cancel := context.WithCancel(f.ctx)
	cancel()

	_, err := f.useCase.Execute(
		ctx,
		JoinRoomWithPasswordCommand{
			RoomID: "room-001",
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}

	if f.rooms.calls != 0 {
		t.Fatal("room repository must not be called with canceled context")
	}
}
