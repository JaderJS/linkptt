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

func TestIdentityAllowsRoom(t *testing.T) {
	tests := []struct {
		name     string
		identity Identity
		roomID   string
		want     bool
	}{
		{
			name: "unrestricted identity",
			identity: Identity{
				UserID: "user-001",
			},
			roomID: "room-001",
			want:   true,
		},
		{
			name: "authorized room",
			identity: Identity{
				UserID:               "user-001",
				RoomAccessRestricted: true,
				AllowedRoomIDs:       []string{"room-001", "room-002"},
			},
			roomID: "room-001",
			want:   true,
		},
		{
			name: "unauthorized room",
			identity: Identity{
				UserID:               "user-001",
				RoomAccessRestricted: true,
				AllowedRoomIDs:       []string{"room-001"},
			},
			roomID: "room-002",
			want:   false,
		},
		{
			name: "restricted identity without rooms",
			identity: Identity{
				UserID:               "user-001",
				RoomAccessRestricted: true,
			},
			roomID: "room-001",
			want:   false,
		},
		{
			name: "empty room ID",
			identity: Identity{
				UserID:               "user-001",
				RoomAccessRestricted: true,
				AllowedRoomIDs:       []string{"room-001"},
			},
			roomID: " ",
			want:   false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := test.identity.AllowsRoom(test.roomID)

			if got != test.want {
				t.Fatalf("AllowsRoom() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestWithIdentityCopiesAndNormalizesValues(t *testing.T) {
	identity := Identity{
		UserID: " user-001 ",
		AccessTokenIDs: []string{
			" token-001 ",
			"token-001",
			"",
			"token-002",
		},
		AllowedRoomIDs: []string{
			" room-001 ",
			"room-001",
			"",
			"room-002",
		},
		RoomAccessRestricted: true,
	}

	ctx := WithIdentity(context.Background(), identity)

	identity.AccessTokenIDs[0] = "modified"
	identity.AllowedRoomIDs[0] = "modified"

	result, ok := IdentityFromContext(ctx)
	if !ok {
		t.Fatal("expected identity in context")
	}

	if result.UserID != "user-001" {
		t.Fatalf("UserID = %q", result.UserID)
	}

	if len(result.AccessTokenIDs) != 2 ||
		result.AccessTokenIDs[0] != "token-001" ||
		result.AccessTokenIDs[1] != "token-002" {
		t.Fatalf("unexpected access token IDs: %v", result.AccessTokenIDs)
	}

	if len(result.AllowedRoomIDs) != 2 ||
		result.AllowedRoomIDs[0] != "room-001" ||
		result.AllowedRoomIDs[1] != "room-002" {
		t.Fatalf("unexpected room IDs: %v", result.AllowedRoomIDs)
	}

	result.AllowedRoomIDs[0] = "changed"

	again, ok := IdentityFromContext(ctx)
	if !ok {
		t.Fatal("expected identity in context")
	}

	if again.AllowedRoomIDs[0] != "room-001" {
		t.Fatal("IdentityFromContext must return independent slices")
	}
}

func TestIdentityRestrictedSessionDoesNotInheritAccessFromUserID(
	t *testing.T,
) {
	ctx := WithIdentity(
		context.Background(),
		Identity{
			UserID:               "user-001",
			AccessTokenIDs:       []string{"token-001"},
			AllowedRoomIDs:       []string{"room-001"},
			RoomAccessRestricted: true,
		},
	)

	identity, ok := IdentityFromContext(ctx)
	if !ok {
		t.Fatal("expected identity")
	}

	if identity.AllowsRoom("room-002") {
		t.Fatal("user ID must not grant access to an unlisted room")
	}
}
