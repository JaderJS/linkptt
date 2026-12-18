package application

import (
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type listAccessTokensTestLister struct {
	tokens []*domain.AccessToken
	userID string
	err    error
	calls  int
}

func (r *listAccessTokensTestLister) FindByUserID(
	ctx context.Context,
	userID string,
) ([]*domain.AccessToken, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	r.calls++
	r.userID = userID

	if r.err != nil {
		return nil, r.err
	}

	return r.tokens, nil
}

func newListAccessTokenFixture(
	t *testing.T,
	now time.Time,
) (*domain.AccessToken, *domain.AccessToken, *domain.AccessToken) {
	t.Helper()

	createdAt := now.Add(-2 * time.Hour)

	newToken := func(
		id string,
		expiresAt *time.Time,
		revokedAt *time.Time,
	) *domain.AccessToken {
		hash := domain.AccessTokenHash(
			sha256.Sum256([]byte(id)),
		)

		token, err := domain.RestoreAccessToken(
			id,
			"user-001",
			"Terminal "+id,
			hash,
			"lptt_12345678",
			"admin-001",
			createdAt,
			expiresAt,
			revokedAt,
			nil,
			[]string{"room-001", "room-002"},
		)
		if err != nil {
			t.Fatal(err)
		}

		return token
	}

	activeExpiration := now.Add(time.Hour)
	expiredExpiration := now.Add(-time.Second)
	revokedAt := now.Add(-time.Minute)
	revokedExpiration := now.Add(time.Hour)

	return newToken("active-001", &activeExpiration, nil),
		newToken("expired-001", &expiredExpiration, nil),
		newToken("revoked-001", &revokedExpiration, &revokedAt)
}

func TestListAccessTokens(t *testing.T) {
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

	active, expired, revoked := newListAccessTokenFixture(t, now)

	lister := &listAccessTokensTestLister{
		tokens: []*domain.AccessToken{
			active,
			expired,
			revoked,
		},
	}

	clock := &fixedClock{now: now}

	uc, err := NewListAccessTokens(lister, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		ListAccessTokensCommand{
			UserID: " user-001 ",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if lister.calls != 1 {
		t.Fatalf("repository calls = %d, want 1", lister.calls)
	}

	if lister.userID != "user-001" {
		t.Fatalf("queried user ID = %q", lister.userID)
	}

	if result.UserID != "user-001" {
		t.Fatalf("result user ID = %q", result.UserID)
	}

	if len(result.Tokens) != 3 {
		t.Fatalf("tokens = %d, want 3", len(result.Tokens))
	}

	if !result.Tokens[0].Active {
		t.Fatal("first token must be active")
	}

	if result.Tokens[1].Active {
		t.Fatal("expired token must not be active")
	}

	if result.Tokens[2].Active {
		t.Fatal("revoked token must not be active")
	}

	if result.Tokens[0].TokenPrefix != active.TokenPrefix() {
		t.Fatal("unexpected token prefix")
	}

	if len(result.Tokens[0].RoomIDs) != 2 {
		t.Fatal("expected two authorized rooms")
	}

	if result.Tokens[0].ID != active.ID() {
		t.Fatal("unexpected token ID")
	}

	if result.Tokens[2].RevokedAt == nil {
		t.Fatal("revoked token must include revocation time")
	}
}

func TestListAccessTokensReturnsEmptyList(t *testing.T) {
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

	lister := &listAccessTokensTestLister{}
	clock := &fixedClock{now: now}

	uc, err := NewListAccessTokens(lister, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		ListAccessTokensCommand{
			UserID: "user-001",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Tokens == nil {
		t.Fatal("expected an empty list, not nil")
	}

	if len(result.Tokens) != 0 {
		t.Fatalf("tokens = %d, want 0", len(result.Tokens))
	}
}

func TestListAccessTokensRejectsMissingUserID(t *testing.T) {
	lister := &listAccessTokensTestLister{}
	clock := &fixedClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}

	uc, err := NewListAccessTokens(lister, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		ListAccessTokensCommand{
			UserID: " ",
		},
	)

	if !errors.Is(err, domain.ErrInvalidUserID) {
		t.Fatalf("expected ErrInvalidUserID, got %v", err)
	}

	if lister.calls != 0 {
		t.Fatal("repository must not be called")
	}
}

func TestListAccessTokensPropagatesRepositoryError(t *testing.T) {
	expectedErr := errors.New("database unavailable")

	lister := &listAccessTokensTestLister{
		err: expectedErr,
	}

	clock := &fixedClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}

	uc, err := NewListAccessTokens(lister, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		ListAccessTokensCommand{
			UserID: "user-001",
		},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("expected repository error, got %v", err)
	}
}

func TestListAccessTokensRejectsInvalidRecord(t *testing.T) {
	lister := &listAccessTokensTestLister{
		tokens: []*domain.AccessToken{nil},
	}

	clock := &fixedClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}

	uc, err := NewListAccessTokens(lister, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		ListAccessTokensCommand{
			UserID: "user-001",
		},
	)

	if !errors.Is(err, ErrInvalidAccessTokenRecord) {
		t.Fatalf("expected ErrInvalidAccessTokenRecord, got %v", err)
	}
}

func TestListAccessTokensRejectsCanceledContext(t *testing.T) {
	lister := &listAccessTokensTestLister{}
	clock := &fixedClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}

	uc, err := NewListAccessTokens(lister, clock)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = uc.Execute(
		ctx,
		ListAccessTokensCommand{
			UserID: "user-001",
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if lister.calls != 0 {
		t.Fatal("repository must not be called")
	}
}

func TestNewListAccessTokensRejectsMissingDependencies(t *testing.T) {
	_, err := NewListAccessTokens(
		nil,
		&fixedClock{},
	)

	if !errors.Is(err, ErrMissingDependency) {
		t.Fatalf("expected ErrMissingDependency, got %v", err)
	}
}
