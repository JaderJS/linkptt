package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrInvalidRoomCredential = errors.New(
	"postgres: invalid room credential",
)

type RoomCredentialRepository struct {
	db DBTX
}

var _ application.RoomCredentialRepository = (*RoomCredentialRepository)(nil)

func NewRoomCredentialRepository(
	db DBTX,
) (*RoomCredentialRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}

	return &RoomCredentialRepository{
		db: db,
	}, nil
}

func validateRoomCredential(
	roomID string,
	passwordHash string,
	updatedAt time.Time,
) error {
	if roomID == "" ||
		len(passwordHash) > 512 ||
		passwordHash == "" ||
		strings.TrimSpace(passwordHash) != passwordHash ||
		!strings.HasPrefix(passwordHash, "$argon2id$v=19$") ||
		updatedAt.IsZero() {
		return ErrInvalidRoomCredential
	}

	return nil
}

// StorePasswordHash cria ou atualiza a credencial de uma sala.
// Salva exclusivamente o hash Argon2id.
func (r *RoomCredentialRepository) StorePasswordHash(
	ctx context.Context,
	roomID string,
	passwordHash string,
	updatedAt time.Time,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	roomID = strings.TrimSpace(roomID)

	if err := validateRoomCredential(
		roomID,
		passwordHash,
		updatedAt,
	); err != nil {
		return err
	}

	tag, err := r.db.Exec(
		ctx,
		`
		INSERT INTO room_credentials (
			room_id,
			password_hash,
			updated_at
		)
		SELECT id, $2, $3
		FROM rooms
		WHERE id = $1
		  AND archived_at IS NULL
		ON CONFLICT (room_id)
		DO UPDATE SET
			password_hash = EXCLUDED.password_hash,
			updated_at = EXCLUDED.updated_at
		`,
		roomID,
		passwordHash,
		updatedAt.UTC(),
	)
	if err != nil {
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) && pgErr.Code == "23503" {
			return fmt.Errorf(
				"%w: %s",
				ErrRoomNotFound,
				roomID,
			)
		}

		return fmt.Errorf(
			"postgres: store room password hash %q: %w",
			roomID,
			err,
		)
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf(
			"%w: %s",
			ErrRoomNotFound,
			roomID,
		)
	}

	return nil
}

// FindPasswordHash recupera o hash da senha de uma sala.
// O valor retornado nunca deve ser exposto pela API HTTP.
func (r *RoomCredentialRepository) FindPasswordHash(
	ctx context.Context,
	roomID string,
) (string, error) {
	if r == nil || r.db == nil {
		return "", ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return "", err
	}

	roomID = strings.TrimSpace(roomID)

	if roomID == "" {
		return "", ErrInvalidRoomCredential
	}

	var passwordHash string

	err := r.db.QueryRow(
		ctx,
		`
		SELECT password_hash
		FROM room_credentials
		WHERE room_id = $1
		`,
		roomID,
	).Scan(&passwordHash)

	if errors.Is(err, pgx.ErrNoRows) {
		return "", domain.ErrRoomCredentialNotFound
	}

	if err != nil {
		return "", fmt.Errorf(
			"postgres: find room password hash %q: %w",
			roomID,
			err,
		)
	}

	if !strings.HasPrefix(passwordHash, "$argon2id$v=19$") {
		return "", ErrInvalidRoomCredential
	}

	return passwordHash, nil
}
