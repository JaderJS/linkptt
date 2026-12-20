package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type listMyRoomMembershipsRepositoryFake struct {
	memberships []domain.RoomMembership
	err         error

	userID    string
	sessionID string
	calls     int
}

func (f *listMyRoomMembershipsRepositoryFake) Create(
	context.Context,
	domain.RoomMembership,
) error {
	return nil
}

func (f *listMyRoomMembershipsRepositoryFake) FindByRoomUserSession(
	context.Context,
	string,
	string,
	string,
) (domain.RoomMembership, bool, error) {
	return domain.RoomMembership{}, false, nil
}

func (f *listMyRoomMembershipsRepositoryFake) ListActiveByUserSession(
	_ context.Context,
	userID string,
	sessionID string,
) ([]domain.RoomMembership, error) {
	f.calls++
	f.userID = userID
	f.sessionID = sessionID

	return f.memberships, f.err
}

func (f *listMyRoomMembershipsRepositoryFake) Kick(
	context.Context,
	string,
	string,
	string,
	time.Time,
) error {
	return nil
}

func (f *listMyRoomMembershipsRepositoryFake) DeleteByUserSession(
	context.Context,
	string,
	string,
) error {
	return nil
}

func newListMyRoomMembershipsTestMembership(
	t *testing.T,
	roomID string,
	userID string,
	kickedAt *time.Time,
) domain.RoomMembership {
	t.Helper()

	joinedAt := time.Date(
		2026, time.December, 20,
		10, 0, 0, 0,
		time.UTC,
	)

	membership, err := domain.RestoreRoomMembership(
		roomID,
		userID,
		joinedAt,
		kickedAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	return membership
}

func TestListMyRoomMembershipsReturnsOnlyCurrentUser(t *testing.T) {
	kickedAt := time.Date(
		2026, time.December, 20,
		10, 30, 0, 0,
		time.UTC,
	)

	repository := &listMyRoomMembershipsRepositoryFake{
		memberships: []domain.RoomMembership{
			newListMyRoomMembershipsTestMembership(
				t, "room-001", "user-001", nil,
			),
			newListMyRoomMembershipsTestMembership(
				t, "room-002", "user-001", nil,
			),
			newListMyRoomMembershipsTestMembership(
				t, "room-003", "user-002", nil,
			),
			newListMyRoomMembershipsTestMembership(
				t, "room-004", "user-001", &kickedAt,
			),
		},
	}

	useCase, err := NewListMyRoomMemberships(repository)
	if err != nil {
		t.Fatal(err)
	}

	ctx := WithIdentity(
		context.Background(),
		Identity{
			UserID: "user-001",
		},
	)

	result, err := useCase.Execute(ctx)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if len(result) != 2 {
		t.Fatalf("result length = %d, want 2", len(result))
	}

	if result[0].RoomID != "room-001" ||
		result[1].RoomID != "room-002" {
		t.Fatalf("unexpected rooms: %+v", result)
	}

	if repository.calls != 1 {
		t.Fatalf("repository calls = %d, want 1", repository.calls)
	}

	if repository.userID != "user-001" {
		t.Fatalf("repository user ID = %q, want user-001", repository.userID)
	}
}

func TestListMyRoomMembershipsDoesNotRequireSessionID(t *testing.T) {
	repository := &listMyRoomMembershipsRepositoryFake{
		memberships: []domain.RoomMembership{
			newListMyRoomMembershipsTestMembership(
				t, "room-001", "user-001", nil,
			),
		},
	}

	useCase, err := NewListMyRoomMemberships(repository)
	if err != nil {
		t.Fatal(err)
	}

	ctx := WithIdentity(
		context.Background(),
		Identity{
			UserID: "user-001",
		},
	)

	result, err := useCase.Execute(ctx)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if len(result) != 1 || result[0].RoomID != "room-001" {
		t.Fatalf("unexpected memberships: %+v", result)
	}
}

func TestListMyRoomMembershipsRequiresIdentity(t *testing.T) {
	repository := &listMyRoomMembershipsRepositoryFake{}

	useCase, err := NewListMyRoomMemberships(repository)
	if err != nil {
		t.Fatal(err)
	}

	_, err = useCase.Execute(context.Background())

	if !errors.Is(err, ErrMissingIdentity) {
		t.Fatalf("error = %v, want ErrMissingIdentity", err)
	}

	if repository.calls != 0 {
		t.Fatal("repository must not be called without identity")
	}
}

func TestListMyRoomMembershipsReturnsRepositoryError(t *testing.T) {
	repositoryErr := errors.New("database unavailable")

	repository := &listMyRoomMembershipsRepositoryFake{
		err: repositoryErr,
	}

	useCase, err := NewListMyRoomMemberships(repository)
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

	_, err = useCase.Execute(ctx)

	if !errors.Is(err, repositoryErr) {
		t.Fatalf("error = %v, want repository error", err)
	}
}

func TestListMyRoomMembershipsRejectsCanceledContext(t *testing.T) {
	repository := &listMyRoomMembershipsRepositoryFake{}

	useCase, err := NewListMyRoomMemberships(repository)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(
		WithIdentity(
			context.Background(),
			Identity{
				UserID:    "user-001",
				SessionID: "session-001",
			},
		),
	)
	cancel()

	_, err = useCase.Execute(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}

	if repository.calls != 0 {
		t.Fatal("repository must not be called with canceled context")
	}
}
