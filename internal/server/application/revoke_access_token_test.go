package application

import (
	"context"
	"errors"
	"testing"
	"time"
)

type revokeAccessTokenTestRevoker struct {
	tokenID string
	now     time.Time
	err     error
	calls   int
}

func (r *revokeAccessTokenTestRevoker) Revoke(
	ctx context.Context,
	tokenID string,
	now time.Time,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.calls++
	r.tokenID = tokenID
	r.now = now

	return r.err
}

func TestRevokeAccessToken(t *testing.T) {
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

	revoker := &revokeAccessTokenTestRevoker{}
	clock := &fixedClock{now: now}

	uc, err := NewRevokeAccessToken(revoker, clock)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		RevokeAccessTokenCommand{
			TokenID: " access-token-001 ",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.TokenID != "access-token-001" {
		t.Fatalf("TokenID = %q", result.TokenID)
	}

	if revoker.calls != 1 {
		t.Fatalf("repository calls = %d, want 1", revoker.calls)
	}

	if revoker.tokenID != "access-token-001" {
		t.Fatalf("repository token ID = %q", revoker.tokenID)
	}

	if !revoker.now.Equal(now) {
		t.Fatalf("revocation time = %v, want %v", revoker.now, now)
	}
}

func TestRevokeAccessTokenPropagatesNotFound(t *testing.T) {
	revoker := &revokeAccessTokenTestRevoker{
		err: ErrAccessTokenNotFound,
	}

	clock := &fixedClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}

	uc, err := NewRevokeAccessToken(revoker, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		RevokeAccessTokenCommand{
			TokenID: "unknown-token",
		},
	)

	if !errors.Is(err, ErrAccessTokenNotFound) {
		t.Fatalf("expected ErrAccessTokenNotFound, got %v", err)
	}
}

func TestRevokeAccessTokenRejectsEmptyTokenID(t *testing.T) {
	revoker := &revokeAccessTokenTestRevoker{}
	clock := &fixedClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}

	uc, err := NewRevokeAccessToken(revoker, clock)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		RevokeAccessTokenCommand{
			TokenID: " ",
		},
	)

	if err == nil {
		t.Fatal("expected validation error")
	}

	if revoker.calls != 0 {
		t.Fatal("repository must not be called")
	}
}

func TestRevokeAccessTokenRejectsCanceledContext(t *testing.T) {
	revoker := &revokeAccessTokenTestRevoker{}
	clock := &fixedClock{
		now: time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC),
	}

	uc, err := NewRevokeAccessToken(revoker, clock)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = uc.Execute(
		ctx,
		RevokeAccessTokenCommand{
			TokenID: "access-token-001",
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}

	if revoker.calls != 0 {
		t.Fatal("repository must not be called")
	}
}

func TestNewRevokeAccessTokenRejectsMissingDependencies(t *testing.T) {
	_, err := NewRevokeAccessToken(
		nil,
		&fixedClock{},
	)

	if !errors.Is(err, ErrMissingDependency) {
		t.Fatalf("expected ErrMissingDependency, got %v", err)
	}
}
