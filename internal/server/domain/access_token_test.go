package domain

import (
	"crypto/sha256"
	"errors"
	"testing"
	"time"
)

func newTestAccessToken(t *testing.T) (*AccessToken, time.Time) {
	t.Helper()

	createdAt := time.Date(
		2026, time.December, 18,
		12, 0, 0, 0,
		time.UTC,
	)

	expiresAt := createdAt.Add(24 * time.Hour)
	hash := AccessTokenHash(
		sha256.Sum256([]byte("test-device-secret")),
	)

	token, err := NewAccessToken(
		"token-001",
		"user-001",
		"Terminal Norte",
		hash,
		"lptt_abcd1234",
		"admin-001",
		createdAt,
		&expiresAt,
		[]string{"room-002", "room-001"},
	)
	if err != nil {
		t.Fatal(err)
	}

	return token, createdAt
}

func TestNewAccessToken(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	if token.ID() != "token-001" {
		t.Fatalf("ID = %q", token.ID())
	}

	if token.UserID() != "user-001" {
		t.Fatalf("UserID = %q", token.UserID())
	}

	if token.Name() != "Terminal Norte" {
		t.Fatalf("Name = %q", token.Name())
	}

	if token.CreatedByUserID() != "admin-001" {
		t.Fatalf("CreatedByUserID = %q", token.CreatedByUserID())
	}

	if !token.CreatedAt().Equal(createdAt) {
		t.Fatalf("CreatedAt = %v, want %v", token.CreatedAt(), createdAt)
	}

	if token.RevokedAt() != nil {
		t.Fatal("new token must not be revoked")
	}

	if token.LastUsedAt() != nil {
		t.Fatal("new token must not have last_used_at")
	}

	if token.TokenHash() == (AccessTokenHash{}) {
		t.Fatal("token hash must not be empty")
	}
}

func TestNewAccessTokenNormalizesRoomIDs(t *testing.T) {
	token, _ := newTestAccessToken(t)

	rooms := token.RoomIDs()

	if len(rooms) != 2 {
		t.Fatalf("room count = %d, want 2", len(rooms))
	}

	if rooms[0] != "room-001" || rooms[1] != "room-002" {
		t.Fatalf("unexpected room order: %v", rooms)
	}

	// O chamador não pode modificar o estado interno do agregado.
	rooms[0] = "room-modified"

	if token.RoomIDs()[0] != "room-001" {
		t.Fatal("RoomIDs must return an independent copy")
	}
}

func TestNewAccessTokenRejectsInvalidInput(t *testing.T) {
	createdAt := time.Date(
		2026, time.December, 18,
		12, 0, 0, 0,
		time.UTC,
	)
	invalidExpiresAt := createdAt.Add(-time.Second)
	hash := AccessTokenHash(
		sha256.Sum256([]byte("test-device-secret")),
	)

	tests := []struct {
		name      string
		id        string
		userID    string
		tokenName string
		tokenHash AccessTokenHash
		prefix    string
		createdBy string
		created   time.Time
		expires   *time.Time
		rooms     []string
		want      error
	}{
		{
			name:      "empty ID",
			id:        " ",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			rooms:     []string{"room-001"},
			want:      ErrInvalidAccessTokenID,
		},
		{
			name:      "empty user",
			id:        "token-001",
			userID:    " ",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			rooms:     []string{"room-001"},
			want:      ErrInvalidUserID,
		},
		{
			name:      "empty name",
			id:        "token-001",
			userID:    "user-001",
			tokenName: " ",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			rooms:     []string{"room-001"},
			want:      ErrInvalidAccessTokenName,
		},
		{
			name:      "empty hash",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			rooms:     []string{"room-001"},
			want:      ErrInvalidAccessTokenHash,
		},
		{
			name:      "invalid prefix",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			rooms:     []string{"room-001"},
			want:      ErrInvalidAccessTokenPrefix,
		},
		{
			name:      "empty creator",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			created:   createdAt,
			rooms:     []string{"room-001"},
			want:      ErrInvalidUserID,
		},
		{
			name:      "zero creation time",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			rooms:     []string{"room-001"},
			want:      ErrInvalidTime,
		},
		{
			name:      "expiration before creation",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			expires:   &invalidExpiresAt,
			rooms:     []string{"room-001"},
			want:      ErrInvalidTime,
		},
		{
			name:      "no rooms",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			want:      ErrInvalidAccessTokenRooms,
		},
		{
			name:      "empty room ID",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			rooms:     []string{" "},
			want:      ErrInvalidAccessTokenRooms,
		},
		{
			name:      "duplicate room ID",
			id:        "token-001",
			userID:    "user-001",
			tokenName: "Terminal",
			tokenHash: hash,
			prefix:    "lptt_abcd1234",
			createdBy: "admin-001",
			created:   createdAt,
			rooms:     []string{"room-001", " room-001 "},
			want:      ErrInvalidAccessTokenRooms,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewAccessToken(
				tt.id,
				tt.userID,
				tt.tokenName,
				tt.tokenHash,
				tt.prefix,
				tt.createdBy,
				tt.created,
				tt.expires,
				tt.rooms,
			)

			if !errors.Is(err, tt.want) {
				t.Fatalf("error = %v, want %v", err, tt.want)
			}
		})
	}
}

func TestAccessTokenCanAccessAssignedRooms(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	tests := []struct {
		roomID string
		want   bool
	}{
		{"room-001", true},
		{"room-002", true},
		{"room-003", false},
		{"", false},
		{"  ", false},
	}

	for _, tt := range tests {
		if got := token.CanAccessRoom(tt.roomID, createdAt.Add(-time.Second)); got != tt.want {
			t.Errorf(
				"CanAccessRoom(%q) = %v, want %v",
				tt.roomID,
				got,
				tt.want,
			)
		}
	}
}

func TestAccessTokenExpiration(t *testing.T) {
	token, createdAt := newTestAccessToken(t)
	expiresAt := token.ExpiresAt()

	if expiresAt == nil {
		t.Fatal("expected expiration")
	}

	if !token.IsActive(createdAt.Add(23 * time.Hour)) {
		t.Fatal("token should be active before expiration")
	}

	if token.IsActive(*expiresAt) {
		t.Fatal("token must be inactive at expiration")
	}

	if token.CanAccessRoom("room-001", *expiresAt) {
		t.Fatal("expired token must not access rooms")
	}

	if err := token.MarkUsed(*expiresAt); !errors.Is(err, ErrAccessTokenExpired) {
		t.Fatalf("MarkUsed() error = %v, want ErrAccessTokenExpired", err)
	}
}

func TestAccessTokenWithoutExpiration(t *testing.T) {
	createdAt := time.Date(
		2026, time.December, 18,
		12, 0, 0, 0,
		time.UTC,
	)

	hash := AccessTokenHash(
		sha256.Sum256([]byte("permanent-device-secret")),
	)

	token, err := NewAccessToken(
		"token-permanent",
		"user-001",
		"Terminal permanente",
		hash,
		"lptt_permanent",
		"admin-001",
		createdAt,
		nil,
		[]string{"room-001"},
	)
	if err != nil {
		t.Fatal(err)
	}

	if token.ExpiresAt() != nil {
		t.Fatal("token should not have expiration")
	}

	if !token.IsActive(createdAt.Add(365 * 24 * time.Hour)) {
		t.Fatal("token without expiration should remain active")
	}
}

func TestAccessTokenRevokeIsIdempotent(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	firstRevocation := createdAt.Add(time.Hour)
	secondRevocation := createdAt.Add(2 * time.Hour)

	if err := token.Revoke(firstRevocation); err != nil {
		t.Fatal(err)
	}

	if err := token.Revoke(secondRevocation); err != nil {
		t.Fatal(err)
	}

	revokedAt := token.RevokedAt()

	if revokedAt == nil {
		t.Fatal("expected revoked_at")
	}

	if !revokedAt.Equal(firstRevocation) {
		t.Fatalf("revoked_at = %v, want %v", revokedAt, firstRevocation)
	}

	if token.IsActive(secondRevocation) {
		t.Fatal("revoked token must not be active")
	}

	if token.CanAccessRoom("room-001", secondRevocation) {
		t.Fatal("revoked token must not access rooms")
	}
}

func TestAccessTokenMarkUsed(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	firstUse := createdAt.Add(time.Minute)
	secondUse := createdAt.Add(2 * time.Minute)

	if err := token.MarkUsed(firstUse); err != nil {
		t.Fatal(err)
	}

	if err := token.MarkUsed(secondUse); err != nil {
		t.Fatal(err)
	}

	lastUsedAt := token.LastUsedAt()

	if lastUsedAt == nil {
		t.Fatal("expected last_used_at")
	}

	if !lastUsedAt.Equal(secondUse) {
		t.Fatalf("last_used_at = %v, want %v", lastUsedAt, secondUse)
	}

	// Um timestamp antigo não pode regredir o último uso.
	if err := token.MarkUsed(firstUse); err != nil {
		t.Fatal(err)
	}

	if !token.LastUsedAt().Equal(secondUse) {
		t.Fatal("last_used_at must not move backwards")
	}
}

func TestAccessTokenMarkUsedRejectsRevokedToken(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	revokedAt := createdAt.Add(time.Hour)
	if err := token.Revoke(revokedAt); err != nil {
		t.Fatal(err)
	}

	err := token.MarkUsed(revokedAt.Add(time.Minute))

	if !errors.Is(err, ErrAccessTokenRevoked) {
		t.Fatalf("error = %v, want ErrAccessTokenRevoked", err)
	}
}

func TestAccessTokenRejectsInvalidTimestamps(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	if err := token.MarkUsed(time.Time{}); !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("MarkUsed() error = %v, want ErrInvalidTime", err)
	}

	if err := token.Revoke(time.Time{}); !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("Revoke() error = %v, want ErrInvalidTime", err)
	}

	beforeCreation := createdAt.Add(-time.Second)

	if err := token.MarkUsed(beforeCreation); !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("MarkUsed() error = %v, want ErrInvalidTime", err)
	}

	if err := token.Revoke(beforeCreation); !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("Revoke() error = %v, want ErrInvalidTime", err)
	}
}

func TestRestoreAccessToken(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	revokedAt := createdAt.Add(2 * time.Hour)
	lastUsedAt := createdAt.Add(time.Hour)

	restored, err := RestoreAccessToken(
		token.ID(),
		token.UserID(),
		token.Name(),
		token.TokenHash(),
		token.TokenPrefix(),
		token.CreatedByUserID(),
		token.CreatedAt(),
		token.ExpiresAt(),
		&revokedAt,
		&lastUsedAt,
		token.RoomIDs(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if restored.IsActive(revokedAt.Add(time.Minute)) {
		t.Fatal("restored revoked token must not be active")
	}

	if !restored.RevokedAt().Equal(revokedAt) {
		t.Fatal("revocation timestamp was not restored")
	}

	if !restored.LastUsedAt().Equal(lastUsedAt) {
		t.Fatal("last usage timestamp was not restored")
	}

	if restored.RoomIDs()[0] != "room-001" {
		t.Fatal("room permissions were not restored")
	}
}

func TestRestoreAccessTokenRejectsLastUseAfterRevocation(t *testing.T) {
	token, createdAt := newTestAccessToken(t)

	revokedAt := createdAt.Add(time.Hour)
	lastUsedAt := createdAt.Add(2 * time.Hour)

	_, err := RestoreAccessToken(
		token.ID(),
		token.UserID(),
		token.Name(),
		token.TokenHash(),
		token.TokenPrefix(),
		token.CreatedByUserID(),
		token.CreatedAt(),
		token.ExpiresAt(),
		&revokedAt,
		&lastUsedAt,
		token.RoomIDs(),
	)

	if !errors.Is(err, ErrInvalidTime) {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}
}
