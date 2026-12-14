package domain

import (
	"errors"
	"strings"
	"time"
)

var (
	ErrInvalidTransmissionRecording = errors.New(
		"invalid transmission recording",
	)

	ErrTransmissionRecordingNotActive = errors.New(
		"transmission recording is not active",
	)
)

type RecordingStatus string

const (
	RecordingStatusRecording  RecordingStatus = "recording"
	RecordingStatusCompleted  RecordingStatus = "completed"
	RecordingStatusNoAudio    RecordingStatus = "no_audio"
	RecordingStatusIncomplete RecordingStatus = "incomplete"
	RecordingStatusFailed     RecordingStatus = "failed"
)

type RecordingEndReason string

const (
	RecordingEndReleased        RecordingEndReason = "released"
	RecordingEndExpired         RecordingEndReason = "expired"
	RecordingEndParticipantLeft RecordingEndReason = "participant_left"
	RecordingEndDisconnected    RecordingEndReason = "disconnected"
	RecordingEndAudioError      RecordingEndReason = "audio_error"
	RecordingEndServerShutdown  RecordingEndReason = "server_shutdown"
	RecordingEndStartupRecovery RecordingEndReason = "startup_recovery"
)

type TransmissionRecording struct {
	ID            string
	RoomID        string
	ParticipantID string
	UserID        string
	LeaseID       string

	StartedAt time.Time
	EndedAt   *time.Time

	PTTDuration  time.Duration
	AudioSamples int64

	StorageKey    string
	FileSizeBytes int64

	Status      RecordingStatus
	EndReason   RecordingEndReason
	FailureCode string
}

func NewTransmissionRecording(
	id string,
	roomID string,
	participantID string,
	userID string,
	leaseID string,
	startedAt time.Time,
) (*TransmissionRecording, error) {
	id = strings.TrimSpace(id)
	roomID = strings.TrimSpace(roomID)
	participantID = strings.TrimSpace(participantID)
	userID = strings.TrimSpace(userID)
	leaseID = strings.TrimSpace(leaseID)

	if id == "" ||
		roomID == "" ||
		participantID == "" ||
		userID == "" ||
		leaseID == "" ||
		startedAt.IsZero() {
		return nil, ErrInvalidTransmissionRecording
	}

	return &TransmissionRecording{
		ID:            id,
		RoomID:        roomID,
		ParticipantID: participantID,
		UserID:        userID,
		LeaseID:       leaseID,
		StartedAt:     startedAt.UTC(),
		Status:        RecordingStatusRecording,
	}, nil
}

func (r *TransmissionRecording) Complete(
	endedAt time.Time,
	audioSamples int64,
	storageKey string,
	fileSizeBytes int64,
	reason RecordingEndReason,
) error {
	if err := r.validateFinish(endedAt, reason); err != nil {
		return err
	}

	storageKey = strings.TrimSpace(storageKey)

	if audioSamples <= 0 ||
		storageKey == "" ||
		fileSizeBytes <= 0 {
		return ErrInvalidTransmissionRecording
	}

	r.finish(endedAt, reason)

	r.AudioSamples = audioSamples
	r.StorageKey = storageKey
	r.FileSizeBytes = fileSizeBytes
	r.Status = RecordingStatusCompleted

	return nil
}

func (r *TransmissionRecording) FinishWithoutAudio(
	endedAt time.Time,
	reason RecordingEndReason,
) error {
	if err := r.validateFinish(endedAt, reason); err != nil {
		return err
	}

	r.finish(endedAt, reason)
	r.Status = RecordingStatusNoAudio

	return nil
}

func (r *TransmissionRecording) MarkIncomplete(
	endedAt time.Time,
	reason RecordingEndReason,
	failureCode string,
	audioSamples int64,
	storageKey string,
	fileSizeBytes int64,
) error {
	if err := r.validateFinish(endedAt, reason); err != nil {
		return err
	}

	failureCode = strings.TrimSpace(failureCode)
	storageKey = strings.TrimSpace(storageKey)

	if failureCode == "" ||
		audioSamples < 0 ||
		fileSizeBytes < 0 {
		return ErrInvalidTransmissionRecording
	}

	r.finish(endedAt, reason)

	r.AudioSamples = audioSamples
	r.StorageKey = storageKey
	r.FileSizeBytes = fileSizeBytes
	r.FailureCode = failureCode
	r.Status = RecordingStatusIncomplete

	return nil
}

func (r *TransmissionRecording) MarkFailed(
	endedAt time.Time,
	reason RecordingEndReason,
	failureCode string,
) error {
	if err := r.validateFinish(endedAt, reason); err != nil {
		return err
	}

	failureCode = strings.TrimSpace(failureCode)

	if failureCode == "" {
		return ErrInvalidTransmissionRecording
	}

	r.finish(endedAt, reason)
	r.FailureCode = failureCode
	r.Status = RecordingStatusFailed

	return nil
}

func (r *TransmissionRecording) validateFinish(
	endedAt time.Time,
	reason RecordingEndReason,
) error {
	if r == nil || r.Status != RecordingStatusRecording {
		return ErrTransmissionRecordingNotActive
	}

	if endedAt.IsZero() ||
		endedAt.Before(r.StartedAt) ||
		!validRecordingEndReason(reason) {
		return ErrInvalidTransmissionRecording
	}

	return nil
}

func (r *TransmissionRecording) finish(
	endedAt time.Time,
	reason RecordingEndReason,
) {
	endedAt = endedAt.UTC()

	r.EndedAt = &endedAt
	r.PTTDuration = endedAt.Sub(r.StartedAt)
	r.EndReason = reason
}

func validRecordingEndReason(reason RecordingEndReason) bool {
	switch reason {
	case RecordingEndReleased,
		RecordingEndExpired,
		RecordingEndParticipantLeft,
		RecordingEndDisconnected,
		RecordingEndAudioError,
		RecordingEndServerShutdown,
		RecordingEndStartupRecovery:
		return true
	default:
		return false
	}
}
