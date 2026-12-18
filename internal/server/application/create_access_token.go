package application

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

const (
	accessTokenSecretPrefix       = "lptt_"
	accessTokenSecretBytes        = 32
	accessTokenSecretEncodedSize  = 43
	accessTokenLookupPrefixLength = len(accessTokenSecretPrefix) + 8
)

type CreateAccessTokenCommand struct {
	UserID          string
	Name            string
	CreatedByUserID string
	RoomIDs         []string
	ExpiresAt       *time.Time
}

type CreateAccessTokenResult struct {
	ID              string
	UserID          string
	Name            string
	Token           string
	TokenPrefix     string
	CreatedByUserID string
	CreatedAt       time.Time
	ExpiresAt       *time.Time
	RoomIDs         []string
}

type CreateAccessToken struct {
	tokens  AccessTokenCreator
	ids     IDGenerator
	secrets AccessTokenSecretGenerator
	clock   Clock
}

func NewCreateAccessToken(
	tokens AccessTokenCreator,
	ids IDGenerator,
	secrets AccessTokenSecretGenerator,
	clock Clock,
) (*CreateAccessToken, error) {
	if tokens == nil ||
		ids == nil ||
		secrets == nil ||
		clock == nil {
		return nil, ErrMissingDependency
	}

	return &CreateAccessToken{
		tokens:  tokens,
		ids:     ids,
		secrets: secrets,
		clock:   clock,
	}, nil
}

func (uc *CreateAccessToken) Execute(
	ctx context.Context,
	command CreateAccessTokenCommand,
) (CreateAccessTokenResult, error) {
	if uc == nil {
		return CreateAccessTokenResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return CreateAccessTokenResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return CreateAccessTokenResult{}, err
	}

	userID := strings.TrimSpace(command.UserID)
	name := strings.TrimSpace(command.Name)
	createdByUserID := strings.TrimSpace(command.CreatedByUserID)

	if userID == "" || createdByUserID == "" {
		return CreateAccessTokenResult{}, domain.ErrInvalidUserID
	}

	if name == "" {
		return CreateAccessTokenResult{}, domain.ErrInvalidAccessTokenName
	}

	roomIDs, err := normalizeCreateAccessTokenRoomIDs(command.RoomIDs)
	if err != nil {
		return CreateAccessTokenResult{}, err
	}

	now := uc.clock.Now()
	if now.IsZero() {
		return CreateAccessTokenResult{}, domain.ErrInvalidTime
	}
	now = now.UTC()

	var expiresAt *time.Time

	if command.ExpiresAt != nil {
		expiration := command.ExpiresAt.UTC()

		if expiration.IsZero() || !expiration.After(now) {
			return CreateAccessTokenResult{}, domain.ErrInvalidTime
		}

		expiresAt = &expiration
	}

	tokenID, err := uc.ids.NewID()
	if err != nil {
		return CreateAccessTokenResult{}, fmt.Errorf(
			"%w: %w",
			ErrIDGeneration,
			err,
		)
	}

	secret, err := uc.secrets.NewSecret()
	if err != nil {
		return CreateAccessTokenResult{}, fmt.Errorf(
			"%w: %w",
			ErrAccessTokenSecretGeneration,
			err,
		)
	}

	tokenHash, tokenPrefix, err := accessTokenSecretMetadata(secret)
	if err != nil {
		return CreateAccessTokenResult{}, err
	}

	token, err := domain.NewAccessToken(
		tokenID,
		userID,
		name,
		tokenHash,
		tokenPrefix,
		createdByUserID,
		now,
		expiresAt,
		roomIDs,
	)
	if err != nil {
		return CreateAccessTokenResult{}, err
	}

	if err := uc.tokens.Create(ctx, token); err != nil {
		return CreateAccessTokenResult{}, err
	}

	return CreateAccessTokenResult{
		ID:              token.ID(),
		UserID:          token.UserID(),
		Name:            token.Name(),
		Token:           secret,
		TokenPrefix:     token.TokenPrefix(),
		CreatedByUserID: token.CreatedByUserID(),
		CreatedAt:       token.CreatedAt(),
		ExpiresAt:       token.ExpiresAt(),
		RoomIDs:         token.RoomIDs(),
	}, nil
}

func normalizeCreateAccessTokenRoomIDs(
	roomIDs []string,
) ([]string, error) {
	if len(roomIDs) == 0 {
		return nil, domain.ErrInvalidAccessTokenRooms
	}

	normalized := make([]string, 0, len(roomIDs))
	seen := make(map[string]struct{}, len(roomIDs))

	for _, roomID := range roomIDs {
		roomID = strings.TrimSpace(roomID)

		if roomID == "" {
			return nil, domain.ErrInvalidAccessTokenRooms
		}

		if _, exists := seen[roomID]; exists {
			return nil, domain.ErrInvalidAccessTokenRooms
		}

		seen[roomID] = struct{}{}
		normalized = append(normalized, roomID)
	}

	return normalized, nil
}

func accessTokenSecretMetadata(
	secret string,
) (domain.AccessTokenHash, string, error) {
	if !strings.HasPrefix(secret, accessTokenSecretPrefix) {
		return domain.AccessTokenHash{}, "", ErrInvalidAccessTokenSecret
	}

	encoded := strings.TrimPrefix(secret, accessTokenSecretPrefix)

	if len(encoded) != accessTokenSecretEncodedSize {
		return domain.AccessTokenHash{}, "", ErrInvalidAccessTokenSecret
	}

	decoded, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(decoded) != accessTokenSecretBytes {
		return domain.AccessTokenHash{}, "", ErrInvalidAccessTokenSecret
	}

	hash := sha256.Sum256([]byte(secret))

	return domain.AccessTokenHash(hash),
		secret[:accessTokenLookupPrefixLength],
		nil
}
