package application

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type createAccessTokenTestCreator struct {
	token *domain.AccessToken
	err   error
	calls int
}

func (r *createAccessTokenTestCreator) Create(
	ctx context.Context,
	token *domain.AccessToken,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.calls++

	if r.err != nil {
		return r.err
	}

	r.token = token

	return nil
}

type createAccessTokenTestSecretGenerator struct {
	secret string
	err    error
	calls  int
}

func (g *createAccessTokenTestSecretGenerator) NewSecret() (string, error) {
	g.calls++

	if g.err != nil {
		return "", g.err
	}

	return g.secret, nil
}

func validCreateAccessTokenSecret() string {
	raw := []byte("0123456789abcdef0123456789abcdef")

	return accessTokenSecretPrefix +
		base64.RawURLEncoding.EncodeToString(raw)
}

func newCreateAccessTokenFixture(
	t *testing.T,
) (
	*CreateAccessToken,
	*createAccessTokenTestCreator,
	*createAccessTokenTestSecretGenerator,
	*fixedClock,
) {
	t.Helper()

	now := time.Date(
		2026,
		time.December,
		18,
		12,
		0,
		0,
		0,
		time.UTC,
	)

	repository := &createAccessTokenTestCreator{}
	secrets := &createAccessTokenTestSecretGenerator{
		secret: validCreateAccessTokenSecret(),
	}
	ids := &sequenceIDGenerator{
		ids: []string{"access-token-001"},
	}
	clock := &fixedClock{now: now}

	uc, err := NewCreateAccessToken(
		repository,
		ids,
		secrets,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	return uc, repository, secrets, clock
}

func validCreateAccessTokenCommand(now time.Time) CreateAccessTokenCommand {
	expiresAt := now.Add(24 * time.Hour)

	return CreateAccessTokenCommand{
		UserID:          "user-terminal-001",
		Name:            "Terminal da recepção",
		CreatedByUserID: "admin-user-001",
		RoomIDs: []string{
			"room-002",
			"room-001",
		},
		ExpiresAt: &expiresAt,
	}
}

func TestCreateAccessToken(t *testing.T) {
	uc, repository, secrets, clock := newCreateAccessTokenFixture(t)

	command := validCreateAccessTokenCommand(clock.Now())

	result, err := uc.Execute(context.Background(), command)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if repository.calls != 1 {
		t.Fatalf("repository calls = %d, want 1", repository.calls)
	}

	if secrets.calls != 1 {
		t.Fatalf("secret generator calls = %d, want 1", secrets.calls)
	}

	if repository.token == nil {
		t.Fatal("expected token to be persisted")
	}

	if result.ID != "access-token-001" {
		t.Fatalf("ID = %q", result.ID)
	}

	if result.UserID != command.UserID {
		t.Fatalf("UserID = %q, want %q", result.UserID, command.UserID)
	}

	if result.Name != command.Name {
		t.Fatalf("Name = %q, want %q", result.Name, command.Name)
	}

	if result.CreatedByUserID != command.CreatedByUserID {
		t.Fatalf(
			"CreatedByUserID = %q, want %q",
			result.CreatedByUserID,
			command.CreatedByUserID,
		)
	}

	if result.Token != secrets.secret {
		t.Fatal("result must contain the generated secret")
	}

	expectedHash := domain.AccessTokenHash(
		sha256.Sum256([]byte(secrets.secret)),
	)

	if repository.token.TokenHash() != expectedHash {
		t.Fatal("persisted token hash does not match generated secret")
	}

	if repository.token.TokenPrefix() != result.TokenPrefix {
		t.Fatal("persisted token prefix differs from result")
	}

	if result.TokenPrefix != secrets.secret[:accessTokenLookupPrefixLength] {
		t.Fatal("unexpected lookup prefix")
	}

	if repository.token.TokenHash() == (domain.AccessTokenHash{}) {
		t.Fatal("persisted hash must not be empty")
	}

	if repository.token.TokenPrefix() == secrets.secret {
		t.Fatal("persisted prefix must not contain the full secret")
	}

	if len(result.RoomIDs) != 2 ||
		result.RoomIDs[0] != "room-001" ||
		result.RoomIDs[1] != "room-002" {
		t.Fatalf("unexpected room IDs: %v", result.RoomIDs)
	}

	if result.ExpiresAt == nil ||
		!result.ExpiresAt.Equal(*command.ExpiresAt) {
		t.Fatal("unexpected expiration")
	}
}

func TestCreateAccessTokenWithoutExpiration(t *testing.T) {
	uc, repository, _, clock := newCreateAccessTokenFixture(t)

	command := validCreateAccessTokenCommand(clock.Now())
	command.ExpiresAt = nil

	result, err := uc.Execute(context.Background(), command)
	if err != nil {
		t.Fatal(err)
	}

	if result.ExpiresAt != nil {
		t.Fatal("expected token without expiration")
	}

	if repository.token.ExpiresAt() != nil {
		t.Fatal("persisted token must not have an expiration")
	}
}

func TestCreateAccessTokenRejectsInvalidCommand(t *testing.T) {
	tests := []struct {
		name string
		edit func(*CreateAccessTokenCommand)
	}{
		{
			name: "empty user ID",
			edit: func(command *CreateAccessTokenCommand) {
				command.UserID = " "
			},
		},
		{
			name: "empty creator ID",
			edit: func(command *CreateAccessTokenCommand) {
				command.CreatedByUserID = ""
			},
		},
		{
			name: "empty name",
			edit: func(command *CreateAccessTokenCommand) {
				command.Name = " "
			},
		},
		{
			name: "no rooms",
			edit: func(command *CreateAccessTokenCommand) {
				command.RoomIDs = nil
			},
		},
		{
			name: "empty room ID",
			edit: func(command *CreateAccessTokenCommand) {
				command.RoomIDs = []string{"room-001", " "}
			},
		},
		{
			name: "duplicate room ID",
			edit: func(command *CreateAccessTokenCommand) {
				command.RoomIDs = []string{"room-001", " room-001 "}
			},
		},
		{
			name: "expiration before creation",
			edit: func(command *CreateAccessTokenCommand) {
				expiration := time.Date(
					2026, time.December, 18,
					11, 0, 0, 0, time.UTC,
				)
				command.ExpiresAt = &expiration
			},
		},
		{
			name: "zero expiration",
			edit: func(command *CreateAccessTokenCommand) {
				expiration := time.Time{}
				command.ExpiresAt = &expiration
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			uc, repository, secrets, clock := newCreateAccessTokenFixture(t)

			command := validCreateAccessTokenCommand(clock.Now())
			test.edit(&command)

			_, err := uc.Execute(context.Background(), command)
			if err == nil {
				t.Fatal("expected validation error")
			}

			if repository.calls != 0 {
				t.Fatal("repository must not be called for invalid command")
			}

			if secrets.calls != 0 {
				t.Fatal("secret must not be generated for invalid command")
			}
		})
	}
}

func TestCreateAccessTokenRejectsInvalidGeneratedSecret(t *testing.T) {
	uc, repository, secrets, clock := newCreateAccessTokenFixture(t)
	secrets.secret = "not-a-valid-token"

	_, err := uc.Execute(
		context.Background(),
		validCreateAccessTokenCommand(clock.Now()),
	)

	if !errors.Is(err, ErrInvalidAccessTokenSecret) {
		t.Fatalf("expected ErrInvalidAccessTokenSecret, got %v", err)
	}

	if repository.calls != 0 {
		t.Fatal("repository must not be called")
	}
}

func TestCreateAccessTokenMapsSecretGenerationFailure(t *testing.T) {
	uc, _, secrets, clock := newCreateAccessTokenFixture(t)

	generationErr := errors.New("random source unavailable")
	secrets.err = generationErr

	_, err := uc.Execute(
		context.Background(),
		validCreateAccessTokenCommand(clock.Now()),
	)

	if !errors.Is(err, ErrAccessTokenSecretGeneration) {
		t.Fatalf("expected ErrAccessTokenSecretGeneration, got %v", err)
	}

	if !errors.Is(err, generationErr) {
		t.Fatalf("expected original error, got %v", err)
	}
}

func TestCreateAccessTokenDoesNotReturnSecretWhenPersistenceFails(t *testing.T) {
	uc, repository, _, clock := newCreateAccessTokenFixture(t)

	persistenceErr := errors.New("database unavailable")
	repository.err = persistenceErr

	result, err := uc.Execute(
		context.Background(),
		validCreateAccessTokenCommand(clock.Now()),
	)

	if !errors.Is(err, persistenceErr) {
		t.Fatalf("expected persistence error, got %v", err)
	}

	if result.Token != "" {
		t.Fatal("secret must not be returned when persistence fails")
	}
}

func TestCreateAccessTokenRejectsCanceledContext(t *testing.T) {
	uc, repository, secrets, clock := newCreateAccessTokenFixture(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := uc.Execute(
		ctx,
		validCreateAccessTokenCommand(clock.Now()),
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if repository.calls != 0 || secrets.calls != 0 {
		t.Fatal("dependencies must not be called with canceled context")
	}
}

func TestNewCreateAccessTokenRejectsMissingDependencies(t *testing.T) {
	_, err := NewCreateAccessToken(
		nil,
		&sequenceIDGenerator{},
		&createAccessTokenTestSecretGenerator{},
		&fixedClock{},
	)

	if !errors.Is(err, ErrMissingDependency) {
		t.Fatalf("expected ErrMissingDependency, got %v", err)
	}
}
