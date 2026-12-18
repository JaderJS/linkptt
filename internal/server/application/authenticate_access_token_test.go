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

type authenticateAccessTokenTestReader struct {
	token        *domain.AccessToken
	err          error
	calls        int
	receivedHash domain.AccessTokenHash
}

func (r *authenticateAccessTokenTestReader) FindByID(
	context.Context,
	string,
) (*domain.AccessToken, error) {
	return nil, nil
}

func (r *authenticateAccessTokenTestReader) FindByHash(
	ctx context.Context,
	hash domain.AccessTokenHash,
) (*domain.AccessToken, error) {
	r.calls++
	r.receivedHash = hash

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	return r.token, r.err
}

type authenticateAccessTokenTestUsageRecorder struct {
	tokenID string
	now     time.Time
	err     error
	calls   int
}

func (r *authenticateAccessTokenTestUsageRecorder) MarkUsed(
	ctx context.Context,
	tokenID string,
	now time.Time,
) error {
	r.calls++
	r.tokenID = tokenID
	r.now = now

	if err := ctx.Err(); err != nil {
		return err
	}

	return r.err
}

type authenticateAccessTokenTestClock struct {
	now time.Time
}

func (c authenticateAccessTokenTestClock) Now() time.Time {
	return c.now
}

func authenticateAccessTokenTestSecret() string {
	raw := []byte("0123456789abcdef0123456789abcdef")

	return "lptt_" + base64.RawURLEncoding.EncodeToString(raw)
}

func newAuthenticateAccessTokenTestToken(
	t *testing.T,
	secret string,
	createdAt time.Time,
	expiresAt *time.Time,
) *domain.AccessToken {
	t.Helper()

	hash := domain.AccessTokenHash(
		sha256.Sum256([]byte(secret)),
	)

	token, err := domain.NewAccessToken(
		"access-token-001",
		"terminal-user-001",
		"Terminal recepção",
		hash,
		secret[:13],
		"admin-user-001",
		createdAt,
		expiresAt,
		[]string{"room-001", "room-002"},
	)
	if err != nil {
		t.Fatal(err)
	}

	return token
}

func newAuthenticateAccessTokenFixture(
	t *testing.T,
) (
	*AuthenticateAccessToken,
	*authenticateAccessTokenTestReader,
	*authenticateAccessTokenTestUsageRecorder,
	string,
	time.Time,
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

	secret := authenticateAccessTokenTestSecret()

	expiresAt := now.Add(24 * time.Hour)

	token := newAuthenticateAccessTokenTestToken(
		t,
		secret,
		now.Add(-time.Hour),
		&expiresAt,
	)

	reader := &authenticateAccessTokenTestReader{
		token: token,
	}

	usage := &authenticateAccessTokenTestUsageRecorder{}

	uc, err := NewAuthenticateAccessToken(
		reader,
		usage,
		authenticateAccessTokenTestClock{now: now},
	)
	if err != nil {
		t.Fatal(err)
	}

	return uc, reader, usage, secret, now
}

func TestAuthenticateAccessToken(t *testing.T) {
	uc, reader, usage, secret, now :=
		newAuthenticateAccessTokenFixture(t)

	result, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if reader.calls != 1 {
		t.Fatalf("FindByHash calls = %d, want 1", reader.calls)
	}

	expectedHash := domain.AccessTokenHash(
		sha256.Sum256([]byte(secret)),
	)

	if reader.receivedHash != expectedHash {
		t.Fatal("repository received an incorrect token hash")
	}

	if usage.calls != 1 {
		t.Fatalf("MarkUsed calls = %d, want 1", usage.calls)
	}

	if usage.tokenID != "access-token-001" {
		t.Fatalf("token ID = %q", usage.tokenID)
	}

	if !usage.now.Equal(now) {
		t.Fatalf("MarkUsed time = %v, want %v", usage.now, now)
	}

	if result.TokenID != "access-token-001" {
		t.Fatalf("TokenID = %q", result.TokenID)
	}

	if result.UserID != "terminal-user-001" {
		t.Fatalf("UserID = %q", result.UserID)
	}

	if len(result.RoomIDs) != 2 ||
		result.RoomIDs[0] != "room-001" ||
		result.RoomIDs[1] != "room-002" {
		t.Fatalf("unexpected room IDs: %v", result.RoomIDs)
	}

	if result.ExpiresAt == nil {
		t.Fatal("expected expiration")
	}

	if result.CreatedAt.IsZero() {
		t.Fatal("expected creation time")
	}

	// O resultado não transporta o segredo original.
	// Apenas os metadados necessários à identidade da sessão.
}

func TestAuthenticateAccessTokenRejectsMalformedSecret(t *testing.T) {
	uc, reader, usage, _, _ :=
		newAuthenticateAccessTokenFixture(t)

	_, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: "invalid-secret",
		},
	)

	if !errors.Is(err, ErrInvalidAccessTokenCredential) {
		t.Fatalf(
			"expected ErrInvalidAccessTokenCredential, got %v",
			err,
		)
	}

	if reader.calls != 0 || usage.calls != 0 {
		t.Fatal("dependencies must not be called for malformed secret")
	}
}

func TestAuthenticateAccessTokenRejectsUnknownSecret(t *testing.T) {
	uc, reader, usage, secret, _ :=
		newAuthenticateAccessTokenFixture(t)

	reader.token = nil

	_, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)

	if !errors.Is(err, ErrInvalidAccessTokenCredential) {
		t.Fatalf("unexpected error: %v", err)
	}

	if usage.calls != 0 {
		t.Fatal("MarkUsed must not be called for unknown token")
	}
}

func TestAuthenticateAccessTokenRejectsExpiredToken(t *testing.T) {
	uc, reader, usage, secret, now :=
		newAuthenticateAccessTokenFixture(t)

	expiration := now

	reader.token = newAuthenticateAccessTokenTestToken(
		t,
		secret,
		now.Add(-time.Hour),
		&expiration,
	)

	_, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)

	if !errors.Is(err, ErrInvalidAccessTokenCredential) {
		t.Fatalf("unexpected error: %v", err)
	}

	if usage.calls != 0 {
		t.Fatal("MarkUsed must not be called for expired token")
	}
}

func TestAuthenticateAccessTokenRejectsRevokedToken(t *testing.T) {
	uc, reader, usage, secret, now :=
		newAuthenticateAccessTokenFixture(t)

	if err := reader.token.Revoke(now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}

	_, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)

	if !errors.Is(err, ErrInvalidAccessTokenCredential) {
		t.Fatalf("unexpected error: %v", err)
	}

	if usage.calls != 0 {
		t.Fatal("MarkUsed must not be called for revoked token")
	}
}

func TestAuthenticateAccessTokenRejectsConcurrentRevocation(t *testing.T) {
	uc, _, usage, secret, _ :=
		newAuthenticateAccessTokenFixture(t)

	// Simula uma revogação ocorrida no banco depois da consulta
	// por hash, mas antes da atualização de last_used_at.
	usage.err = domain.ErrAccessTokenRevoked

	_, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)

	if !errors.Is(err, ErrInvalidAccessTokenCredential) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAuthenticateAccessTokenPropagatesRepositoryError(t *testing.T) {
	uc, reader, _, secret, _ :=
		newAuthenticateAccessTokenFixture(t)

	expected := errors.New("database unavailable")
	reader.err = expected

	_, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)

	if !errors.Is(err, expected) {
		t.Fatalf("expected repository error, got %v", err)
	}
}

func TestAuthenticateAccessTokenPropagatesUsageError(t *testing.T) {
	uc, _, usage, secret, _ :=
		newAuthenticateAccessTokenFixture(t)

	expected := errors.New("database write failure")
	usage.err = expected

	_, err := uc.Execute(
		context.Background(),
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)

	if !errors.Is(err, expected) {
		t.Fatalf("expected usage error, got %v", err)
	}
}

func TestAuthenticateAccessTokenRejectsCanceledContext(t *testing.T) {
	uc, reader, usage, secret, _ :=
		newAuthenticateAccessTokenFixture(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := uc.Execute(
		ctx,
		AuthenticateAccessTokenCommand{
			Token: secret,
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if reader.calls != 0 || usage.calls != 0 {
		t.Fatal("dependencies must not be called with canceled context")
	}
}

func TestNewAuthenticateAccessTokenRejectsMissingDependencies(t *testing.T) {
	_, err := NewAuthenticateAccessToken(
		nil,
		&authenticateAccessTokenTestUsageRecorder{},
		authenticateAccessTokenTestClock{},
	)

	if !errors.Is(err, ErrMissingDependency) {
		t.Fatalf("expected ErrMissingDependency, got %v", err)
	}
}
