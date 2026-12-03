package application

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAuthorizeAudioAllowsValidLease(t *testing.T) {
	room, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
		"terminal-b",
	)

	lease, granted, expired, err := room.RequestFloor(
		"terminal-a",
		"lease-a",
		clock.Now(),
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !granted || expired != nil {
		t.Fatal("expected a valid floor grant")
	}

	uc, err := NewAuthorizeAudio(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		AuthorizeAudioCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       lease.ID,
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if !result.Authorized {
		t.Fatal("expected transmission to be authorized")
	}
}

func TestAuthorizeAudioRejectsDifferentParticipant(t *testing.T) {
	room, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
		"terminal-b",
	)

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

	uc, err := NewAuthorizeAudio(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		AuthorizeAudioCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-b",
			LeaseID:       "lease-a",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Authorized {
		t.Fatal("different participant must not be authorized")
	}
}

func TestAuthorizeAudioRejectsDifferentLease(t *testing.T) {
	room, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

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

	uc, err := NewAuthorizeAudio(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		AuthorizeAudioCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "another-lease",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Authorized {
		t.Fatal("different lease must not be authorized")
	}
}

func TestAuthorizeAudioRejectsExpiredLease(t *testing.T) {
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

	uc, err := NewAuthorizeAudio(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		AuthorizeAudioCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Authorized {
		t.Fatal("expired lease must not authorize transmission")
	}
}

func TestAuthorizeAudioRejectsMissingFloor(t *testing.T) {
	_, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	uc, err := NewAuthorizeAudio(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		AuthorizeAudioCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Authorized {
		t.Fatal("expected transmission to be denied without active floor")
	}
}

func TestAuthorizeAudioReturnsRoomNotFound(t *testing.T) {
	_, repository, clock := newApplicationFixture(t)

	uc, err := NewAuthorizeAudio(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		AuthorizeAudioCommand{
			RoomID:        "unknown-room",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)

	if !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("expected ErrRoomNotFound, got %v", err)
	}
}

func TestAuthorizeAudioRejectsInvalidCommand(t *testing.T) {
	tests := []struct {
		name    string
		command AuthorizeAudioCommand
	}{
		{
			name: "empty room ID",
			command: AuthorizeAudioCommand{
				ParticipantID: "terminal-a",
				LeaseID:       "lease-a",
			},
		},
		{
			name: "empty participant ID",
			command: AuthorizeAudioCommand{
				RoomID:  "room-001",
				LeaseID: "lease-a",
			},
		},
		{
			name: "empty lease ID",
			command: AuthorizeAudioCommand{
				RoomID:        "room-001",
				ParticipantID: "terminal-a",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, repository, clock := newApplicationFixture(t)

			uc, err := NewAuthorizeAudio(repository, clock)
			if err != nil {
				t.Fatal(err)
			}

			_, err = uc.Execute(context.Background(), tt.command)

			if !errors.Is(err, ErrInvalidCommand) {
				t.Fatalf("expected ErrInvalidCommand, got %v", err)
			}
		})
	}
}

func TestAuthorizeAudioRespectsCanceledContext(t *testing.T) {
	_, repository, clock := newApplicationFixture(
		t,
		"terminal-a",
	)

	uc, err := NewAuthorizeAudio(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = uc.Execute(
		ctx,
		AuthorizeAudioCommand{
			RoomID:        "room-001",
			ParticipantID: "terminal-a",
			LeaseID:       "lease-a",
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestNewAuthorizeAudioRejectsMissingDependencies(t *testing.T) {
	_, repository, clock := newApplicationFixture(t)

	if _, err := NewAuthorizeAudio(nil, clock); !errors.Is(
		err,
		ErrMissingDependency,
	) {
		t.Fatalf("expected ErrMissingDependency, got %v", err)
	}

	if _, err := NewAuthorizeAudio(repository, nil); !errors.Is(
		err,
		ErrMissingDependency,
	) {
		t.Fatalf("expected ErrMissingDependency, got %v", err)
	}
}
