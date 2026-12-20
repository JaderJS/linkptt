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
	ErrRoomMembershipStateConflict = errors.New(
		"postgres: room membership state conflict",
	)

	ErrInvalidRoomMembershipRecord = errors.New(
		"postgres: invalid room membership record",
	)
)

type RoomMembershipRepository struct {
	db DBTX
}

var _ application.RoomMembershipRepository = (*RoomMembershipRepository)(nil)

func NewRoomMembershipRepository(
	db DBTX,
) (*RoomMembershipRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}

	return &RoomMembershipRepository{
		db: db,
	}, nil
}

func validateMembershipIdentity(
	roomID string,
	userID string,
	sessionID string,
) error {
	if strings.TrimSpace(roomID) == "" ||
		strings.TrimSpace(userID) == "" ||
		strings.TrimSpace(sessionID) == "" {
		return domain.ErrInvalidRoomMembership
	}

	return nil
}

func normalizeMembership(
	membership domain.RoomMembership,
	requireActive bool,
) (domain.RoomMembership, error) {
	restored, err := domain.RestoreRoomMembership(
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
		membership.JoinedAt,
		membership.KickedAt,
	)
	if err != nil {
		return domain.RoomMembership{}, err
	}

	if requireActive && !restored.IsActive() {
		return domain.RoomMembership{}, domain.ErrInvalidRoomMembership
	}

	return restored, nil
}

func roomMembershipWriteError(err error) error {
	var pgErr *pgconn.PgError

	if !errors.As(err, &pgErr) {
		return err
	}

	switch pgErr.Code {
	case "23505":
		return fmt.Errorf(
			"%w: %s",
			domain.ErrRoomMembershipAlreadyExists,
			pgErr.ConstraintName,
		)

	case "23503":
		return ErrRoomNotFound

	default:
		return err
	}
}

func (r *RoomMembershipRepository) Create(
	ctx context.Context,
	membership domain.RoomMembership,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	membership, err := normalizeMembership(membership, true)
	if err != nil {
		return err
	}

	// FOR SHARE impede que uma sala seja arquivada enquanto
	// sua associação estiver sendo criada.
	//
	// A chave primária impede uma segunda associação na mesma
	// combinação sala/usuário/sessão, inclusive após expulsão.
	tag, err := r.db.Exec(
		ctx,
		`
		WITH active_room AS (
			SELECT id
			FROM rooms
			WHERE id = $1
			  AND archived_at IS NULL
			FOR SHARE
		)
		INSERT INTO room_memberships (
			room_id,
			user_id,
			session_id,
			joined_at
		)
		SELECT
			id,
			$2,
			$3,
			$4
		FROM active_room
		`,
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
		membership.JoinedAt,
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: create room membership: %w",
			roomMembershipWriteError(err),
		)
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf(
			"%w: %s",
			ErrRoomNotFound,
			membership.RoomID,
		)
	}

	return nil
}

func scanRoomMembership(
	row pgx.Row,
) (domain.RoomMembership, bool, error) {
	var (
		roomID    string
		userID    string
		sessionID string
		joinedAt  time.Time
		kickedAt  sql.NullTime
	)

	err := row.Scan(
		&roomID,
		&userID,
		&sessionID,
		&joinedAt,
		&kickedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.RoomMembership{}, false, nil
	}

	if err != nil {
		return domain.RoomMembership{}, false, fmt.Errorf(
			"postgres: scan room membership: %w",
			err,
		)
	}

	var kickedAtValue *time.Time

	if kickedAt.Valid {
		value := kickedAt.Time.UTC()
		kickedAtValue = &value
	}

	membership, err := domain.RestoreRoomMembership(
		roomID,
		userID,
		sessionID,
		joinedAt,
		kickedAtValue,
	)
	if err != nil {
		return domain.RoomMembership{}, false, fmt.Errorf(
			"%w: %v",
			ErrInvalidRoomMembershipRecord,
			err,
		)
	}

	return membership, true, nil
}

func (r *RoomMembershipRepository) FindByRoomUserSession(
	ctx context.Context,
	roomID string,
	userID string,
	sessionID string,
) (domain.RoomMembership, bool, error) {
	if r == nil || r.db == nil {
		return domain.RoomMembership{}, false, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return domain.RoomMembership{}, false, err
	}

	if err := validateMembershipIdentity(roomID, userID, sessionID); err != nil {
		return domain.RoomMembership{}, false, err
	}

	return scanRoomMembership(
		r.db.QueryRow(
			ctx,
			`
			SELECT
				room_id,
				user_id,
				session_id,
				joined_at,
				kicked_at
			FROM room_memberships
			WHERE room_id = $1
			  AND user_id = $2
			  AND session_id = $3
			`,
			strings.TrimSpace(roomID),
			strings.TrimSpace(userID),
			strings.TrimSpace(sessionID),
		),
	)
}

func (r *RoomMembershipRepository) ListActiveByUserSession(
	ctx context.Context,
	userID string,
	sessionID string,
) ([]domain.RoomMembership, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	if strings.TrimSpace(userID) == "" ||
		strings.TrimSpace(sessionID) == "" {
		return nil, domain.ErrInvalidRoomMembership
	}

	rows, err := r.db.Query(
		ctx,
		`
		SELECT
			m.room_id,
			m.user_id,
			m.session_id,
			m.joined_at,
			m.kicked_at
		FROM room_memberships m
		INNER JOIN rooms r
			ON r.id = m.room_id
		WHERE m.user_id = $1
		  AND m.session_id = $2
		  AND m.kicked_at IS NULL
		  AND r.archived_at IS NULL
		ORDER BY m.joined_at, m.room_id
		`,
		strings.TrimSpace(userID),
		strings.TrimSpace(sessionID),
	)
	if err != nil {
		return nil, fmt.Errorf(
			"postgres: list active room memberships: %w",
			err,
		)
	}
	defer rows.Close()

	memberships := make([]domain.RoomMembership, 0)

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		membership, _, err := scanRoomMembership(rows)
		if err != nil {
			return nil, err
		}

		if !membership.IsActive() {
			return nil, ErrInvalidRoomMembershipRecord
		}

		memberships = append(memberships, membership)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(
			"postgres: iterate room memberships: %w",
			err,
		)
	}

	return memberships, nil
}

func (r *RoomMembershipRepository) Kick(
	ctx context.Context,
	roomID string,
	userID string,
	sessionID string,
	at time.Time,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	if err := validateMembershipIdentity(roomID, userID, sessionID); err != nil {
		return err
	}

	if at.IsZero() {
		return domain.ErrInvalidTime
	}

	roomID = strings.TrimSpace(roomID)
	userID = strings.TrimSpace(userID)
	sessionID = strings.TrimSpace(sessionID)
	at = at.UTC()

	// COALESCE preserva o primeiro registro de expulsão.
	// A operação é idempotente.
	tag, err := r.db.Exec(
		ctx,
		`
		UPDATE room_memberships
		SET kicked_at = COALESCE(kicked_at, $4)
		WHERE room_id = $1
		  AND user_id = $2
		  AND session_id = $3
		  AND joined_at <= $4
		`,
		roomID,
		userID,
		sessionID,
		at,
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: kick room membership: %w",
			err,
		)
	}

	if tag.RowsAffected() > 0 {
		return nil
	}

	// Diferencia associação inexistente de horário anterior
	// à entrada na sala.
	var joinedAt time.Time

	err = r.db.QueryRow(
		ctx,
		`
		SELECT joined_at
		FROM room_memberships
		WHERE room_id = $1
		  AND user_id = $2
		  AND session_id = $3
		`,
		roomID,
		userID,
		sessionID,
	).Scan(&joinedAt)

	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrRoomMembershipNotFound
	}

	if err != nil {
		return fmt.Errorf(
			"postgres: check room membership before kick: %w",
			err,
		)
	}

	if at.Before(joinedAt) {
		return domain.ErrInvalidTime
	}

	return ErrRoomMembershipStateConflict
}

func (r *RoomMembershipRepository) DeleteByUserSession(
	ctx context.Context,
	userID string,
	sessionID string,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	userID = strings.TrimSpace(userID)
	sessionID = strings.TrimSpace(sessionID)

	if userID == "" || sessionID == "" {
		return domain.ErrInvalidRoomMembership
	}

	// Remove registros ativos e expulsos daquela sessão.
	// A operação é idempotente.
	_, err := r.db.Exec(
		ctx,
		`
		DELETE FROM room_memberships
		WHERE user_id = $1
		  AND session_id = $2
		`,
		userID,
		sessionID,
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: delete room memberships for session: %w",
			err,
		)
	}

	return nil
}
