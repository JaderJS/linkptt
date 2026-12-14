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
	ErrInvalidTransmissionRecording = errors.New(
		"postgres: invalid transmission recording",
	)

	ErrTransmissionRecordingAlreadyExists = errors.New(
		"postgres: transmission recording already exists",
	)

	ErrTransmissionRecordingNotFound = errors.New(
		"postgres: transmission recording not found",
	)
	ErrInvalidTransmissionRecordingQuery = errors.New(
		"postgres: invalid transmission recording query",
	)
)

type TransmissionRecordingRepository struct {
	db DBTX
}

var _ application.TransmissionRecordingRepository = (*TransmissionRecordingRepository)(nil)
var _ application.TransmissionRecordingReader = (*TransmissionRecordingRepository)(nil)

func NewTransmissionRecordingRepository(
	db DBTX,
) (*TransmissionRecordingRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}

	return &TransmissionRecordingRepository{
		db: db,
	}, nil
}

func (r *TransmissionRecordingRepository) Create(
	ctx context.Context,
	recording *domain.TransmissionRecording,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	if err := validateNewTransmissionRecording(recording); err != nil {
		return err
	}

	_, err := r.db.Exec(
		ctx,
		`
		INSERT INTO transmission_recordings (
			id,
			room_id,
			participant_id,
			user_id,
			lease_id,
			started_at,
			status,
			audio_samples,
			file_size_bytes
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		`,
		recording.ID,
		recording.RoomID,
		recording.ParticipantID,
		recording.UserID,
		recording.LeaseID,
		recording.StartedAt,
		string(recording.Status),
		recording.AudioSamples,
		recording.FileSizeBytes,
	)
	if err != nil {
		var pgErr *pgconn.PgError

		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return fmt.Errorf(
				"%w: %s",
				ErrTransmissionRecordingAlreadyExists,
				recording.ID,
			)
		}

		return fmt.Errorf(
			"postgres: create transmission recording %q: %w",
			recording.ID,
			err,
		)
	}

	return nil
}

func (r *TransmissionRecordingRepository) Update(
	ctx context.Context,
	recording *domain.TransmissionRecording,
) error {
	if r == nil || r.db == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	if err := validateFinishedTransmissionRecording(recording); err != nil {
		return err
	}

	var storageKey any
	if key := strings.TrimSpace(recording.StorageKey); key != "" {
		storageKey = key
	}

	var failureCode any
	if code := strings.TrimSpace(recording.FailureCode); code != "" {
		failureCode = code
	}

	tag, err := r.db.Exec(
		ctx,
		`
		UPDATE transmission_recordings
		SET
			ended_at = $2,
			ptt_duration_ms = $3,
			audio_samples = $4,
			storage_key = $5,
			file_size_bytes = $6,
			status = $7,
			end_reason = $8,
			failure_code = $9
		WHERE id = $1
		  AND status = 'recording'
		`,
		recording.ID,
		recording.EndedAt,
		recording.PTTDuration.Milliseconds(),
		recording.AudioSamples,
		storageKey,
		recording.FileSizeBytes,
		string(recording.Status),
		string(recording.EndReason),
		failureCode,
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: update transmission recording %q: %w",
			recording.ID,
			err,
		)
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf(
			"%w: %s",
			ErrTransmissionRecordingNotFound,
			recording.ID,
		)
	}

	return nil
}

func validateNewTransmissionRecording(
	recording *domain.TransmissionRecording,
) error {
	if recording == nil {
		return ErrInvalidTransmissionRecording
	}

	if strings.TrimSpace(recording.ID) == "" ||
		strings.TrimSpace(recording.RoomID) == "" ||
		strings.TrimSpace(recording.ParticipantID) == "" ||
		strings.TrimSpace(recording.UserID) == "" ||
		strings.TrimSpace(recording.LeaseID) == "" ||
		recording.StartedAt.IsZero() ||
		recording.Status != domain.RecordingStatusRecording ||
		recording.EndedAt != nil ||
		recording.AudioSamples < 0 ||
		recording.FileSizeBytes < 0 {
		return ErrInvalidTransmissionRecording
	}

	return nil
}

func validateFinishedTransmissionRecording(
	recording *domain.TransmissionRecording,
) error {
	if recording == nil {
		return ErrInvalidTransmissionRecording
	}

	if strings.TrimSpace(recording.ID) == "" ||
		recording.StartedAt.IsZero() ||
		recording.EndedAt == nil ||
		recording.EndedAt.Before(recording.StartedAt) ||
		recording.PTTDuration < 0 ||
		recording.AudioSamples < 0 ||
		recording.FileSizeBytes < 0 ||
		recording.Status == domain.RecordingStatusRecording ||
		strings.TrimSpace(string(recording.EndReason)) == "" {
		return ErrInvalidTransmissionRecording
	}

	switch recording.Status {
	case domain.RecordingStatusCompleted:
		if strings.TrimSpace(recording.StorageKey) == "" ||
			recording.AudioSamples == 0 ||
			recording.FileSizeBytes == 0 ||
			recording.FailureCode != "" {
			return ErrInvalidTransmissionRecording
		}

	case domain.RecordingStatusNoAudio:
		if recording.StorageKey != "" ||
			recording.AudioSamples != 0 ||
			recording.FileSizeBytes != 0 ||
			recording.FailureCode != "" {
			return ErrInvalidTransmissionRecording
		}

	case domain.RecordingStatusIncomplete:
		if strings.TrimSpace(recording.FailureCode) == "" {
			return ErrInvalidTransmissionRecording
		}

	case domain.RecordingStatusFailed:
		if strings.TrimSpace(recording.FailureCode) == "" {
			return ErrInvalidTransmissionRecording
		}

	default:
		return ErrInvalidTransmissionRecording
	}

	return nil
}

func (r *TransmissionRecordingRepository) FindByID(
	ctx context.Context,
	recordingID string,
) (*domain.TransmissionRecording, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	recordingID = strings.TrimSpace(recordingID)

	if recordingID == "" {
		return nil, ErrInvalidTransmissionRecordingQuery
	}

	row := r.db.QueryRow(
		ctx,
		`
		SELECT
			id,
			room_id,
			participant_id,
			user_id,
			lease_id,
			started_at,
			ended_at,
			ptt_duration_ms,
			audio_samples,
			storage_key,
			file_size_bytes,
			status,
			end_reason,
			failure_code
		FROM transmission_recordings
		WHERE id = $1
		`,
		recordingID,
	)

	recording, err := scanTransmissionRecording(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}

	if err != nil {
		return nil, fmt.Errorf(
			"postgres: find transmission recording %q: %w",
			recordingID,
			err,
		)
	}

	return recording, nil
}

func (r *TransmissionRecordingRepository) ListByRoom(
	ctx context.Context,
	roomID string,
	limit int,
	offset int,
) ([]*domain.TransmissionRecording, int64, error) {
	if r == nil || r.db == nil {
		return nil, 0, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, 0, err
	}

	roomID = strings.TrimSpace(roomID)

	if roomID == "" || limit <= 0 || offset < 0 {
		return nil, 0, ErrInvalidTransmissionRecordingQuery
	}

	var total int64

	err := r.db.QueryRow(
		ctx,
		`
		SELECT COUNT(*)
		FROM transmission_recordings
		WHERE room_id = $1
		`,
		roomID,
	).Scan(&total)

	if err != nil {
		return nil, 0, fmt.Errorf(
			"postgres: count transmission recordings for room %q: %w",
			roomID,
			err,
		)
	}

	rows, err := r.db.Query(
		ctx,
		`
		SELECT
			id,
			room_id,
			participant_id,
			user_id,
			lease_id,
			started_at,
			ended_at,
			ptt_duration_ms,
			audio_samples,
			storage_key,
			file_size_bytes,
			status,
			end_reason,
			failure_code
		FROM transmission_recordings
		WHERE room_id = $1
		ORDER BY started_at DESC, id DESC
		LIMIT $2 OFFSET $3
		`,
		roomID,
		limit,
		offset,
	)
	if err != nil {
		return nil, 0, fmt.Errorf(
			"postgres: list transmission recordings for room %q: %w",
			roomID,
			err,
		)
	}
	defer rows.Close()

	recordings := make(
		[]*domain.TransmissionRecording,
		0,
		limit,
	)

	for rows.Next() {
		recording, err := scanTransmissionRecording(rows)
		if err != nil {
			return nil, 0, fmt.Errorf(
				"postgres: scan transmission recording: %w",
				err,
			)
		}

		recordings = append(recordings, recording)
	}

	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf(
			"postgres: iterate transmission recordings: %w",
			err,
		)
	}

	return recordings, total, nil
}

type transmissionRecordingScanner interface {
	Scan(dest ...any) error
}

func scanTransmissionRecording(
	scanner transmissionRecordingScanner,
) (*domain.TransmissionRecording, error) {
	var (
		recording domain.TransmissionRecording

		userID      sql.NullString
		status      string
		endedAt     sql.NullTime
		durationMS  sql.NullInt64
		storageKey  sql.NullString
		endReason   sql.NullString
		failureCode sql.NullString
	)

	err := scanner.Scan(
		&recording.ID,
		&recording.RoomID,
		&recording.ParticipantID,
		&userID,
		&recording.LeaseID,
		&recording.StartedAt,
		&endedAt,
		&durationMS,
		&recording.AudioSamples,
		&storageKey,
		&recording.FileSizeBytes,
		&status,
		&endReason,
		&failureCode,
	)
	if err != nil {
		return nil, err
	}

	if userID.Valid {
		recording.UserID = userID.String
	}

	recording.StartedAt = recording.StartedAt.UTC()
	recording.Status = domain.RecordingStatus(status)

	if endedAt.Valid {
		value := endedAt.Time.UTC()
		recording.EndedAt = &value
	}

	if durationMS.Valid {
		recording.PTTDuration = time.Duration(
			durationMS.Int64,
		) * time.Millisecond
	}

	if storageKey.Valid {
		recording.StorageKey = storageKey.String
	}

	if endReason.Valid {
		recording.EndReason = domain.RecordingEndReason(
			endReason.String,
		)
	}

	if failureCode.Valid {
		recording.FailureCode = failureCode.String
	}

	return &recording, nil
}
