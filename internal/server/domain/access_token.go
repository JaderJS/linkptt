package domain

import (
	"sort"
	"strings"
	"sync"
	"time"
)

const accessTokenPrefix = "lptt_"

// AccessTokenHash guarda somente o digest SHA-256 do segredo.
// O segredo original nunca deve ser armazenado neste agregado.
type AccessTokenHash [32]byte

// AccessToken representa uma credencial opaca emitida para um dispositivo.
//
// O agregado controla o estado da credencial e as salas às quais
// ela tem acesso. Não armazena o segredo original.
type AccessToken struct {
	mu sync.RWMutex

	id              string
	userID          string
	name            string
	tokenHash       AccessTokenHash
	tokenPrefix     string
	createdByUserID string

	createdAt  time.Time
	expiresAt  *time.Time
	revokedAt  *time.Time
	lastUsedAt *time.Time

	roomIDs []string
}

// NewAccessToken cria um token ainda não utilizado e não revogado.
func NewAccessToken(
	id string,
	userID string,
	name string,
	tokenHash AccessTokenHash,
	tokenPrefix string,
	createdByUserID string,
	createdAt time.Time,
	expiresAt *time.Time,
	roomIDs []string,
) (*AccessToken, error) {
	id = strings.TrimSpace(id)
	userID = strings.TrimSpace(userID)
	name = strings.TrimSpace(name)
	tokenPrefix = strings.TrimSpace(tokenPrefix)
	createdByUserID = strings.TrimSpace(createdByUserID)

	if id == "" {
		return nil, ErrInvalidAccessTokenID
	}

	if userID == "" || createdByUserID == "" {
		return nil, ErrInvalidUserID
	}

	if name == "" {
		return nil, ErrInvalidAccessTokenName
	}

	if tokenHash == (AccessTokenHash{}) {
		return nil, ErrInvalidAccessTokenHash
	}

	if !strings.HasPrefix(tokenPrefix, accessTokenPrefix) ||
		len(tokenPrefix) <= len(accessTokenPrefix) {
		return nil, ErrInvalidAccessTokenPrefix
	}

	if createdAt.IsZero() {
		return nil, ErrInvalidTime
	}

	normalizedRooms, err := normalizeAccessTokenRoomIDs(roomIDs)
	if err != nil {
		return nil, err
	}

	var normalizedExpiration *time.Time

	if expiresAt != nil {
		if expiresAt.IsZero() || !expiresAt.After(createdAt) {
			return nil, ErrInvalidTime
		}

		expiration := expiresAt.UTC()
		normalizedExpiration = &expiration
	}

	return &AccessToken{
		id:              id,
		userID:          userID,
		name:            name,
		tokenHash:       tokenHash,
		tokenPrefix:     tokenPrefix,
		createdByUserID: createdByUserID,
		createdAt:       createdAt.UTC(),
		expiresAt:       normalizedExpiration,
		roomIDs:         normalizedRooms,
	}, nil
}

// RestoreAccessToken reconstrói um token a partir do estado persistido.
func RestoreAccessToken(
	id string,
	userID string,
	name string,
	tokenHash AccessTokenHash,
	tokenPrefix string,
	createdByUserID string,
	createdAt time.Time,
	expiresAt *time.Time,
	revokedAt *time.Time,
	lastUsedAt *time.Time,
	roomIDs []string,
) (*AccessToken, error) {
	token, err := NewAccessToken(
		id,
		userID,
		name,
		tokenHash,
		tokenPrefix,
		createdByUserID,
		createdAt,
		expiresAt,
		roomIDs,
	)
	if err != nil {
		return nil, err
	}

	if revokedAt != nil {
		if revokedAt.IsZero() || revokedAt.Before(token.createdAt) {
			return nil, ErrInvalidTime
		}

		value := revokedAt.UTC()
		token.revokedAt = &value
	}

	if lastUsedAt != nil {
		if lastUsedAt.IsZero() || lastUsedAt.Before(token.createdAt) {
			return nil, ErrInvalidTime
		}

		if token.expiresAt != nil &&
			!lastUsedAt.Before(*token.expiresAt) {
			return nil, ErrInvalidTime
		}

		if token.revokedAt != nil &&
			lastUsedAt.After(*token.revokedAt) {
			return nil, ErrInvalidTime
		}

		value := lastUsedAt.UTC()
		token.lastUsedAt = &value
	}

	return token, nil
}

func normalizeAccessTokenRoomIDs(roomIDs []string) ([]string, error) {
	if len(roomIDs) == 0 {
		return nil, ErrInvalidAccessTokenRooms
	}

	result := make([]string, 0, len(roomIDs))
	seen := make(map[string]struct{}, len(roomIDs))

	for _, roomID := range roomIDs {
		roomID = strings.TrimSpace(roomID)

		if roomID == "" {
			return nil, ErrInvalidAccessTokenRooms
		}

		if _, exists := seen[roomID]; exists {
			return nil, ErrInvalidAccessTokenRooms
		}

		seen[roomID] = struct{}{}
		result = append(result, roomID)
	}

	sort.Strings(result)

	return result, nil
}

func (t *AccessToken) ID() string {
	if t == nil {
		return ""
	}
	return t.id
}

func (t *AccessToken) UserID() string {
	if t == nil {
		return ""
	}
	return t.userID
}

func (t *AccessToken) Name() string {
	if t == nil {
		return ""
	}
	return t.name
}

func (t *AccessToken) TokenHash() AccessTokenHash {
	if t == nil {
		return AccessTokenHash{}
	}
	return t.tokenHash
}

func (t *AccessToken) TokenPrefix() string {
	if t == nil {
		return ""
	}
	return t.tokenPrefix
}

func (t *AccessToken) CreatedByUserID() string {
	if t == nil {
		return ""
	}
	return t.createdByUserID
}

func (t *AccessToken) CreatedAt() time.Time {
	if t == nil {
		return time.Time{}
	}
	return t.createdAt
}

func (t *AccessToken) ExpiresAt() *time.Time {
	if t == nil {
		return nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	return copyAccessTokenTime(t.expiresAt)
}

func (t *AccessToken) RevokedAt() *time.Time {
	if t == nil {
		return nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	return copyAccessTokenTime(t.revokedAt)
}

func (t *AccessToken) LastUsedAt() *time.Time {
	if t == nil {
		return nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	return copyAccessTokenTime(t.lastUsedAt)
}

// RoomIDs retorna uma cópia ordenada das salas autorizadas.
func (t *AccessToken) RoomIDs() []string {
	if t == nil {
		return nil
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	return append([]string(nil), t.roomIDs...)
}

// IsActive informa se o token está válido no instante informado.
func (t *AccessToken) IsActive(now time.Time) bool {
	if t == nil || now.IsZero() {
		return false
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	if t.revokedAt != nil || now.Before(t.createdAt) {
		return false
	}

	return t.expiresAt == nil || now.Before(*t.expiresAt)
}

// CanAccessRoom verifica a validade do token e sua autorização para a sala.

func (t *AccessToken) CanAccessRoom(
	roomID string,
	now time.Time,
) bool {
	if t == nil || now.IsZero() {
		return false
	}

	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return false
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	if t.revokedAt != nil || now.Before(t.createdAt) {
		return false
	}

	if t.expiresAt != nil && !now.Before(*t.expiresAt) {
		return false
	}

	index := sort.SearchStrings(t.roomIDs, roomID)

	return index < len(t.roomIDs) &&
		t.roomIDs[index] == roomID
}

// MarkUsed registra a utilização de uma credencial ativa.
//
// Uma atualização com horário anterior ao último uso não faz o
// timestamp regredir, evitando problemas com pequenas diferenças de relógio.
func (t *AccessToken) MarkUsed(now time.Time) error {
	if t == nil {
		return ErrInvalidAccessTokenID
	}

	if now.IsZero() {
		return ErrInvalidTime
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if now.Before(t.createdAt) {
		return ErrInvalidTime
	}

	if t.revokedAt != nil {
		return ErrAccessTokenRevoked
	}

	if t.expiresAt != nil && !now.Before(*t.expiresAt) {
		return ErrAccessTokenExpired
	}

	if t.lastUsedAt == nil || now.After(*t.lastUsedAt) {
		lastUsed := now.UTC()
		t.lastUsedAt = &lastUsed
	}

	return nil
}

// Revoke revoga o token.
//
// A operação é idempotente: uma revogação posterior não altera
// o timestamp da primeira revogação.
func (t *AccessToken) Revoke(now time.Time) error {
	if t == nil {
		return ErrInvalidAccessTokenID
	}

	if now.IsZero() {
		return ErrInvalidTime
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	if now.Before(t.createdAt) {
		return ErrInvalidTime
	}

	if t.revokedAt != nil {
		return nil
	}

	revokedAt := now.UTC()
	t.revokedAt = &revokedAt

	return nil
}

func copyAccessTokenTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}

	copy := *value
	return &copy
}
