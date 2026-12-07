package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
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
)

type TransmissionRecordingRepository struct {
	db DBTX
}

var _ application.TransmissionRecordingRepository = (*TransmissionRecordingRepository)(nil)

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
			lease_id,
			started_at,
			status,
			audio_samples,
			file_size_bytes
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		`,
		recording.ID,
		recording.RoomID,
		recording.ParticipantID,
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
