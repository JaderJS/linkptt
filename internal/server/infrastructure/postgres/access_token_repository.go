package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrInvalidAccessToken = errors.New(
		"postgres: invalid access token",
	)

	ErrAccessTokenAlreadyExists = errors.New(
		"postgres: access token already exists",
	)

	ErrAccessTokenNotFound = errors.New(
		"postgres: access token not found",
	)

	ErrAccessTokenRoomsUnavailable = errors.New(
		"postgres: one or more rooms are unavailable",
	)

	ErrAccessTokenTransactionsUnsupported = errors.New(
		"postgres: database does not support transactions",
	)

	ErrAccessTokenStateConflict = errors.New(
		"postgres: access token state conflict",
	)
)

type accessTokenTransaction interface {
	Exec(
		ctx context.Context,
		sql string,
		arguments ...any,
	) (pgconn.CommandTag, error)

	Query(
		ctx context.Context,
		sql string,
		args ...any,
	) (pgx.Rows, error)

	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

type accessTokenTransactionBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

type AccessTokenRepository struct {
	db      DBTX
	beginTx func(context.Context) (accessTokenTransaction, error)
}

var _ application.AccessTokenRepository = (*AccessTokenRepository)(nil)

func NewAccessTokenRepository(
	db DBTX,
) (*AccessTokenRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}

	beginner, ok := db.(accessTokenTransactionBeginner)
	if !ok {
		return nil, ErrAccessTokenTransactionsUnsupported
	}

	return &AccessTokenRepository{
		db: db,
		beginTx: func(
			ctx context.Context,
		) (accessTokenTransaction, error) {
			return beginner.Begin(ctx)
		},
	}, nil
}

func validateAccessTokenForCreate(
	token *domain.AccessToken,
) error {
	if token == nil {
		return ErrInvalidAccessToken
	}

	if strings.TrimSpace(token.ID()) == "" ||
		strings.TrimSpace(token.UserID()) == "" ||
		strings.TrimSpace(token.Name()) == "" ||
		strings.TrimSpace(token.CreatedByUserID()) == "" ||
		!strings.HasPrefix(token.TokenPrefix(), "lptt_") ||
		token.CreatedAt().IsZero() ||
		token.TokenHash() == (domain.AccessTokenHash{}) ||
		len(token.RoomIDs()) == 0 ||
		token.RevokedAt() != nil ||
		token.LastUsedAt() != nil {
		return ErrInvalidAccessToken
	}

	if expiresAt := token.ExpiresAt(); expiresAt != nil {
		if !expiresAt.After(token.CreatedAt()) {
			return ErrInvalidAccessToken
		}
	}

	return nil
}

func accessTokenWriteError(err error) error {
	var pgErr *pgconn.PgError

	if !errors.As(err, &pgErr) {
		return err
	}

	switch pgErr.Code {
	case "23505":
		return fmt.Errorf(
			"%w: %s",
			ErrAccessTokenAlreadyExists,
			pgErr.ConstraintName,
		)

	case "23503":
		return fmt.Errorf(
			"%w: %s",
			ErrAccessTokenRoomsUnavailable,
			pgErr.ConstraintName,
		)

	default:
		return err
	}
}

func rollbackAccessTokenTransaction(
	tx accessTokenTransaction,
) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	_ = tx.Rollback(ctx)
}

// ensureAccessTokenRoomsActive locks all authorized rooms and verifies
// that every requested room exists and has not been archived.
//
// FOR SHARE prevents a concurrent archive update from passing this
// check before the token-room associations are committed.
func ensureAccessTokenRoomsActive(
	ctx context.Context,
	tx accessTokenTransaction,
	roomIDs []string,
) error {
	rows, err := tx.Query(
		ctx,
		`
		SELECT id
		FROM rooms
		WHERE id = ANY($1::text[])
		  AND archived_at IS NULL
		ORDER BY id
		FOR SHARE
		`,
		roomIDs,
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: query active access token rooms: %w",
			err,
		)
	}
	defer rows.Close()

	found := make(map[string]struct{}, len(roomIDs))

	for rows.Next() {
		var roomID string

		if err := rows.Scan(&roomID); err != nil {
			return fmt.Errorf(
				"postgres: scan access token room: %w",
				err,
			)
		}

		found[roomID] = struct{}{}
	}

	if err := rows.Err(); err != nil {
		return fmt.Errorf(
			"postgres: iterate access token rooms: %w",
			err,
		)
	}

	if len(found) != len(roomIDs) {
		return ErrAccessTokenRoomsUnavailable
	}

	return nil
}

func (r *AccessTokenRepository) Create(
	ctx context.Context,
	token *domain.AccessToken,
) error {
	if r == nil || r.db == nil || r.beginTx == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	if err := validateAccessTokenForCreate(token); err != nil {
		return err
	}

	roomIDs := token.RoomIDs()

	tx, err := r.beginTx(ctx)
	if err != nil {
		return fmt.Errorf(
			"postgres: begin access token creation: %w",
			err,
		)
	}

	if tx == nil {
		return ErrAccessTokenTransactionsUnsupported
	}

	committed := false
	defer func() {
		if !committed {
			rollbackAccessTokenTransaction(tx)
		}
	}()

	if err := ensureAccessTokenRoomsActive(
		ctx,
		tx,
		roomIDs,
	); err != nil {
		return err
	}

	hash := token.TokenHash()

	_, err = tx.Exec(
		ctx,
		`
		INSERT INTO access_tokens (
			id,
			user_id,
			name,
			token_hash,
			token_prefix,
			created_by_user_id,
			created_at,
			expires_at
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`,
		token.ID(),
		token.UserID(),
		token.Name(),
		hash[:],
		token.TokenPrefix(),
		token.CreatedByUserID(),
		token.CreatedAt(),
		token.ExpiresAt(),
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: create access token %q: %w",
			token.ID(),
			accessTokenWriteError(err),
		)
	}

	for _, roomID := range roomIDs {
		_, err := tx.Exec(
			ctx,
			`
			INSERT INTO access_token_rooms (
				token_id,
				room_id
			)
			VALUES ($1, $2)
			`,
			token.ID(),
			roomID,
		)
		if err != nil {
			return fmt.Errorf(
				"postgres: associate access token %q with room %q: %w",
				token.ID(),
				roomID,
				accessTokenWriteError(err),
			)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf(
			"postgres: commit access token creation: %w",
			err,
		)
	}

	committed = true

	return nil
}

const accessTokenSelect = `
	SELECT
		t.id,
		t.user_id,
		t.name,
		t.token_hash,
		t.token_prefix,
		t.created_by_user_id,
		t.created_at,
		t.expires_at,
		t.revoked_at,
		t.last_used_at,
		r.room_id
	FROM access_tokens t
	LEFT JOIN access_token_rooms r
		ON r.token_id = t.id
`

type persistedAccessToken struct {
	id              string
	userID          string
	name            string
	tokenHash       []byte
	tokenPrefix     string
	createdByUserID string

	createdAt  time.Time
	expiresAt  sql.NullTime
	revokedAt  sql.NullTime
	lastUsedAt sql.NullTime

	roomIDs []string
}

func (r *AccessTokenRepository) queryAccessTokens(
	ctx context.Context,
	query string,
	args ...any,
) ([]*domain.AccessToken, error) {
	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf(
			"postgres: query access tokens: %w",
			err,
		)
	}
	defer rows.Close()

	records := make(map[string]*persistedAccessToken)
	order := make([]string, 0)

	for rows.Next() {
		var (
			id              string
			userID          string
			name            string
			tokenHash       []byte
			tokenPrefix     string
			createdByUserID string

			createdAt  time.Time
			expiresAt  sql.NullTime
			revokedAt  sql.NullTime
			lastUsedAt sql.NullTime

			roomID sql.NullString
		)

		if err := rows.Scan(
			&id,
			&userID,
			&name,
			&tokenHash,
			&tokenPrefix,
			&createdByUserID,
			&createdAt,
			&expiresAt,
			&revokedAt,
			&lastUsedAt,
			&roomID,
		); err != nil {
			return nil, fmt.Errorf(
				"postgres: scan access token: %w",
				err,
			)
		}

		record, exists := records[id]

		if !exists {
			record = &persistedAccessToken{
				id:              id,
				userID:          userID,
				name:            name,
				tokenHash:       append([]byte(nil), tokenHash...),
				tokenPrefix:     tokenPrefix,
				createdByUserID: createdByUserID,
				createdAt:       createdAt,
				expiresAt:       expiresAt,
				revokedAt:       revokedAt,
				lastUsedAt:      lastUsedAt,
			}

			records[id] = record
			order = append(order, id)
		}

		if roomID.Valid {
			record.roomIDs = append(
				record.roomIDs,
				roomID.String,
			)
		}
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(
			"postgres: iterate access tokens: %w",
			err,
		)
	}

	result := make([]*domain.AccessToken, 0, len(order))

	for _, id := range order {
		record := records[id]

		var hash domain.AccessTokenHash

		if len(record.tokenHash) != len(hash) {
			return nil, fmt.Errorf(
				"%w: invalid hash length for token %q",
				ErrInvalidAccessToken,
				id,
			)
		}

		copy(hash[:], record.tokenHash)

		token, err := domain.RestoreAccessToken(
			record.id,
			record.userID,
			record.name,
			hash,
			record.tokenPrefix,
			record.createdByUserID,
			record.createdAt,
			nullableAccessTokenTime(record.expiresAt),
			nullableAccessTokenTime(record.revokedAt),
			nullableAccessTokenTime(record.lastUsedAt),
			record.roomIDs,
		)
		if err != nil {
			return nil, fmt.Errorf(
				"postgres: restore access token %q: %w",
				id,
				err,
			)
		}

		result = append(result, token)
	}

	return result, nil
}

func nullableAccessTokenTime(
	value sql.NullTime,
) *time.Time {
	if !value.Valid {
		return nil
	}

	result := value.Time
	return &result
}

func (r *AccessTokenRepository) FindByID(
	ctx context.Context,
	tokenID string,
) (*domain.AccessToken, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	tokenID = strings.TrimSpace(tokenID)
	if tokenID == "" {
		return nil, ErrInvalidAccessToken
	}

	tokens, err := r.queryAccessTokens(
		ctx,
		accessTokenSelect+`
		WHERE t.id = $1
		ORDER BY r.room_id
		`,
		tokenID,
	)
	if err != nil {
		return nil, err
	}

	if len(tokens) == 0 {
		return nil, nil
	}

	if len(tokens) != 1 {
		return nil, ErrInvalidAccessToken
	}

	return tokens[0], nil
}

func (r *AccessTokenRepository) FindByHash(
	ctx context.Context,
	tokenHash domain.AccessTokenHash,
) (*domain.AccessToken, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	if tokenHash == (domain.AccessTokenHash{}) {
		return nil, ErrInvalidAccessToken
	}

	tokens, err := r.queryAccessTokens(
		ctx,
		accessTokenSelect+`
		WHERE t.token_hash = $1
		ORDER BY r.room_id
		`,
		tokenHash[:],
	)
	if err != nil {
		return nil, err
	}

	if len(tokens) == 0 {
		return nil, nil
	}

	if len(tokens) != 1 {
		return nil, ErrInvalidAccessToken
	}

	return tokens[0], nil
}

func (r *AccessTokenRepository) FindByUserID(
	ctx context.Context,
	userID string,
) ([]*domain.AccessToken, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidAccessToken
	}

	return r.queryAccessTokens(
		ctx,
		accessTokenSelect+`
		WHERE t.user_id = $1
		ORDER BY t.created_at DESC, t.id, r.room_id
		`,
		userID,
	)
}

type persistedAccessTokenState struct {
	createdAt time.Time
	expiresAt sql.NullTime
	revokedAt sql.NullTime
}

func (r *AccessTokenRepository) loadAccessTokenState(
	ctx context.Context,
	tokenID string,
) (persistedAccessTokenState, error) {
	var state persistedAccessTokenState

	err := r.db.QueryRow(
		ctx,
		`
		SELECT created_at, expires_at, revoked_at
		FROM access_tokens
		WHERE id = $1
		`,
		tokenID,
	).Scan(
		&state.createdAt,
		&state.expiresAt,
		&state.revokedAt,
	)

	var ErrAccessTokenNotFound = application.ErrAccessTokenNotFound

	if errors.Is(err, pgx.ErrNoRows) {
		return persistedAccessTokenState{}, ErrAccessTokenNotFound
	}
	if err != nil {
		return persistedAccessTokenState{}, fmt.Errorf(
			"postgres: load access token state %q: %w",
			tokenID,
			err,
		)
	}

	return state, nil
}

func accessTokenUsageError(
	state persistedAccessTokenState,
	now time.Time,
) error {
	if now.Before(state.createdAt) {
		return domain.ErrInvalidTime
	}

	if state.revokedAt.Valid {
		return domain.ErrAccessTokenRevoked
	}

	if state.expiresAt.Valid && !now.Before(state.expiresAt.Time) {
		return domain.ErrAccessTokenExpired
	}

	return ErrAccessTokenStateConflict
}

func (r *AccessTokenRepository) MarkUsed(
	ctx context.Context,
	tokenID string,
	now time.Time,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	tokenID = strings.TrimSpace(tokenID)
	if tokenID == "" {
		return ErrInvalidAccessToken
	}

	if now.IsZero() {
		return domain.ErrInvalidTime
	}

	tag, err := r.db.Exec(
		ctx,
		`
		UPDATE access_tokens
		SET last_used_at = CASE
			WHEN last_used_at IS NULL OR last_used_at < $2
				THEN $2
			ELSE last_used_at
		END
		WHERE id = $1
		  AND created_at <= $2
		  AND revoked_at IS NULL
		  AND (expires_at IS NULL OR expires_at > $2)
		`,
		tokenID,
		now.UTC(),
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: mark access token %q as used: %w",
			tokenID,
			err,
		)
	}

	if tag.RowsAffected() > 0 {
		return nil
	}

	state, err := r.loadAccessTokenState(ctx, tokenID)
	if err != nil {
		return err
	}

	return accessTokenUsageError(state, now)
}

func (r *AccessTokenRepository) Revoke(
	ctx context.Context,
	tokenID string,
	now time.Time,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	tokenID = strings.TrimSpace(tokenID)
	if tokenID == "" {
		return ErrInvalidAccessToken
	}

	if now.IsZero() {
		return domain.ErrInvalidTime
	}

	tag, err := r.db.Exec(
		ctx,
		`
		UPDATE access_tokens
		SET revoked_at = COALESCE(revoked_at, $2)
		WHERE id = $1
		  AND created_at <= $2
		`,
		tokenID,
		now.UTC(),
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: revoke access token %q: %w",
			tokenID,
			err,
		)
	}

	if tag.RowsAffected() > 0 {
		return nil
	}

	state, err := r.loadAccessTokenState(ctx, tokenID)
	if err != nil {
		return err
	}

	if now.Before(state.createdAt) {
		return domain.ErrInvalidTime
	}

	// Revocation is idempotent.
	if state.revokedAt.Valid {
		return nil
	}

	return ErrAccessTokenStateConflict
}
