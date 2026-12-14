package application

import (
	"context"
	"testing"
)

func TestIdentityContextRoundTrip(t *testing.T) {
	expected := Identity{
		UserID: "user-123",
	}

	ctx := WithIdentity(
		context.Background(),
		expected,
	)

	actual, ok := IdentityFromContext(ctx)
	if !ok {
		t.Fatal("expected identity in context")
	}

	if actual.UserID != expected.UserID {
		t.Fatalf(
			"UserID = %q, want %q",
			actual.UserID,
			expected.UserID,
		)
	}
}

func TestIdentityFromContextRejectsMissingIdentity(t *testing.T) {
	_, ok := IdentityFromContext(context.Background())

	if ok {
		t.Fatal("expected missing identity")
	}
}

func TestIdentityFromContextRejectsEmptyUserID(t *testing.T) {
	ctx := WithIdentity(
		context.Background(),
		Identity{},
	)

	_, ok := IdentityFromContext(ctx)

	if ok {
		t.Fatal("expected empty identity to be rejected")
	}
}
