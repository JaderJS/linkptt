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

	return &RoomMembershipRepository{db: db}, nil
}

func validateMembershipIdentity(
	roomID string,
	userID string,
) error {
	if strings.TrimSpace(roomID) == "" ||
		strings.TrimSpace(userID) == "" {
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

	// A chave primária garante uma única associação por sala e conta.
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
			joined_at
		)
		SELECT
			id,
			$2,
			$3
		FROM active_room
		`,
		membership.RoomID,
		membership.UserID,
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
		roomID   string
		userID   string
		joinedAt time.Time
		kickedAt sql.NullTime
	)

	err := row.Scan(
		&roomID,
		&userID,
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

func (r *RoomMembershipRepository) FindByRoomUser(
	ctx context.Context,
	roomID string,
	userID string,
) (domain.RoomMembership, bool, error) {
	if r == nil || r.db == nil {
		return domain.RoomMembership{}, false, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return domain.RoomMembership{}, false, err
	}

	if err := validateMembershipIdentity(roomID, userID); err != nil {
		return domain.RoomMembership{}, false, err
	}

	return scanRoomMembership(
		r.db.QueryRow(
			ctx,
			`
			SELECT
				room_id,
				user_id,
				joined_at,
				kicked_at
			FROM room_memberships
			WHERE room_id = $1
			  AND user_id = $2
			`,
			strings.TrimSpace(roomID),
			strings.TrimSpace(userID),
		),
	)
}

func (r *RoomMembershipRepository) ListActiveByUser(
	ctx context.Context,
	userID string,
) ([]domain.RoomMembership, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, domain.ErrInvalidRoomMembership
	}

	rows, err := r.db.Query(
		ctx,
		`
		SELECT
			m.room_id,
			m.user_id,
			m.joined_at,
			m.kicked_at
		FROM room_memberships m
		INNER JOIN rooms r
			ON r.id = m.room_id
		WHERE m.user_id = $1
		  AND m.kicked_at IS NULL
		  AND r.archived_at IS NULL
		ORDER BY m.joined_at, m.room_id
		`,
		userID,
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
	at time.Time,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	if err := validateMembershipIdentity(roomID, userID); err != nil {
		return err
	}

	if at.IsZero() {
		return domain.ErrInvalidTime
	}

	roomID = strings.TrimSpace(roomID)
	userID = strings.TrimSpace(userID)
	at = at.UTC()

	// Expulsão idempotente da conta inteira naquela sala.
	tag, err := r.db.Exec(
		ctx,
		`
		UPDATE room_memberships
		SET kicked_at = COALESCE(kicked_at, $3)
		WHERE room_id = $1
		  AND user_id = $2
		  AND joined_at <= $3
		`,
		roomID,
		userID,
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

	var joinedAt time.Time

	err = r.db.QueryRow(
		ctx,
		`
		SELECT joined_at
		FROM room_memberships
		WHERE room_id = $1
		  AND user_id = $2
		`,
		roomID,
		userID,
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
