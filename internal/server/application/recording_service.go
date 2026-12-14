package application

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

var (
	ErrRecordingAlreadyActive = errors.New("recording: lease already active")
	ErrRecordingNotActive     = errors.New("recording: lease is not active")
	ErrRecordingIdentity      = errors.New("recording: session identity mismatch")
	ErrRecordingFailed        = errors.New("recording: audio recording failed")
	ErrRecordingUnavailable   = errors.New("recording: audio stream unavailable")
)

const (
	recordingFailureStorageCreate = "storage_create_failed"
	recordingFailureStreamCreate  = "stream_create_failed"
	recordingFailureAudioWrite    = "audio_write_failed"
	recordingFailureStreamClose   = "stream_finalize_failed"
	recordingFailureFileCommit    = "storage_commit_failed"
	recordingFailureCompletion    = "recording_completion_failed"
)

type StartRecordingCommand struct {
	RoomID        string
	ParticipantID string
	UserID        string
	LeaseID       string
	StartedAt     time.Time
}

type recordingSession struct {
	mu sync.Mutex

	record *domain.TransmissionRecording
	file   RecordingFile
	stream RecordingAudioStream

	failure     error
	failureCode string

	finished  bool
	finishErr error
}

type RecordingService struct {
	mu       sync.RWMutex
	sessions map[string]*recordingSession

	repository    TransmissionRecordingRepository
	storage       RecordingStorage
	clock         Clock
	ids           IDGenerator
	streamFactory RecordingAudioStreamFactory
}

func NewRecordingService(
	repository TransmissionRecordingRepository,
	storage RecordingStorage,
	clock Clock,
	ids IDGenerator,
	streamFactory RecordingAudioStreamFactory,
) (*RecordingService, error) {
	if repository == nil ||
		storage == nil ||
		clock == nil ||
		ids == nil ||
		streamFactory == nil {
		return nil, ErrMissingDependency
	}

	return &RecordingService{
		sessions:      make(map[string]*recordingSession),
		repository:    repository,
		storage:       storage,
		clock:         clock,
		ids:           ids,
		streamFactory: streamFactory,
	}, nil
}

func (s *RecordingService) Start(
	ctx context.Context,
	command StartRecordingCommand,
) error {
	if s == nil {
		return ErrMissingDependency
	}
	if ctx == nil {
		return ErrInvalidContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	command.RoomID = strings.TrimSpace(command.RoomID)
	command.ParticipantID = strings.TrimSpace(command.ParticipantID)
	command.UserID = strings.TrimSpace(command.UserID)
	command.LeaseID = strings.TrimSpace(command.LeaseID)

	if command.RoomID == "" ||
		command.ParticipantID == "" ||
		command.UserID == "" ||
		command.LeaseID == "" ||
		command.StartedAt.IsZero() {
		return ErrInvalidCommand
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.sessions[command.LeaseID]; exists {
		return ErrRecordingAlreadyActive
	}

	recordingID, err := s.ids.NewID()
	if err != nil {
		return fmt.Errorf("recording: generate ID: %w", err)
	}

	record, err := domain.NewTransmissionRecording(
		recordingID,
		command.RoomID,
		command.ParticipantID,
		command.UserID,
		command.LeaseID,
		command.StartedAt,
	)
	if err != nil {
		return err
	}

	if err := s.repository.Create(ctx, record); err != nil {
		return fmt.Errorf("recording: create metadata: %w", err)
	}

	s.sessions[command.LeaseID] = &recordingSession{
		record: record,
	}

	return nil
}

func (s *RecordingService) WriteFrame(
	ctx context.Context,
	roomID string,
	participantID string,
	leaseID string,
	frame protocol.AudioFrame,
) error {
	if s == nil {
		return ErrMissingDependency
	}
	if ctx == nil {
		return ErrInvalidContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	roomID = strings.TrimSpace(roomID)
	participantID = strings.TrimSpace(participantID)
	leaseID = strings.TrimSpace(leaseID)

	s.mu.RLock()
	session := s.sessions[leaseID]
	s.mu.RUnlock()

	if session == nil {
		return ErrRecordingNotActive
	}

	session.mu.Lock()
	defer session.mu.Unlock()

	if session.finished {
		return ErrRecordingNotActive
	}

	record := session.record

	if record.RoomID != roomID ||
		record.ParticipantID != participantID ||
		record.LeaseID != leaseID {
		return ErrRecordingIdentity
	}

	if frame.RoomID != "" && frame.RoomID != roomID {
		return ErrRecordingIdentity
	}

	if session.failure != nil {
		return fmt.Errorf(
			"%w: %w",
			ErrRecordingFailed,
			session.failure,
		)
	}

	// O arquivo e o encoder só são inicializados
	// quando chega o primeiro pacote de áudio.
	if session.stream == nil {
		file, err := s.storage.Create(
			ctx,
			record.ID,
			record.StartedAt,
		)
		if err != nil {
			session.failure = err
			session.failureCode = recordingFailureStorageCreate
			return fmt.Errorf("recording: create audio file: %w", err)
		}
		if file == nil {
			session.failure = ErrRecordingUnavailable
			session.failureCode = recordingFailureStorageCreate
			return session.failure
		}

		session.file = file

		stream, err := s.streamFactory(file)
		if err != nil {
			session.failure = err
			session.failureCode = recordingFailureStreamCreate
			return fmt.Errorf("recording: create audio stream: %w", err)
		}
		if stream == nil {
			session.failure = ErrRecordingUnavailable
			session.failureCode = recordingFailureStreamCreate
			return session.failure
		}

		session.stream = stream
	}

	if err := session.stream.WriteFrame(frame); err != nil {
		session.failure = err
		session.failureCode = recordingFailureAudioWrite

		return fmt.Errorf("recording: write audio frame: %w", err)
	}

	return nil
}

func (s *RecordingService) Finish(
	ctx context.Context,
	roomID string,
	participantID string,
	leaseID string,
	reason domain.RecordingEndReason,
) error {
	if s == nil {
		return ErrMissingDependency
	}
	if ctx == nil {
		return ErrInvalidContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	leaseID = strings.TrimSpace(leaseID)

	s.mu.RLock()
	session := s.sessions[leaseID]
	s.mu.RUnlock()

	// Finish é idempotente: eventos repetidos de encerramento
	// não devem finalizar uma gravação duas vezes.
	if session == nil {
		return nil
	}

	session.mu.Lock()

	if session.finished {
		err := session.finishErr
		session.mu.Unlock()
		return err
	}

	if session.record.RoomID != strings.TrimSpace(roomID) ||
		session.record.ParticipantID != strings.TrimSpace(participantID) ||
		session.record.LeaseID != leaseID {
		session.mu.Unlock()
		return ErrRecordingIdentity
	}

	endedAt := s.clock.Now()
	if endedAt.IsZero() {
		session.mu.Unlock()
		return domain.ErrInvalidTime
	}

	err := s.finishSession(ctx, session, endedAt, reason)

	session.finished = true
	session.finishErr = err

	session.mu.Unlock()

	s.mu.Lock()
	if s.sessions[leaseID] == session {
		delete(s.sessions, leaseID)
	}
	s.mu.Unlock()

	return err
}

func (s *RecordingService) finishSession(
	ctx context.Context,
	session *recordingSession,
	endedAt time.Time,
	reason domain.RecordingEndReason,
) error {
	record := session.record

	// Nenhum pacote chegou: apenas finaliza os metadados.
	if session.file == nil &&
		session.stream == nil &&
		session.failure == nil {
		if err := record.FinishWithoutAudio(endedAt, reason); err != nil {
			return err
		}

		return s.repository.Update(ctx, record)
	}

	// Qualquer falha durante a gravação preserva o .partial.
	if session.failure != nil ||
		session.file == nil ||
		session.stream == nil {
		return s.finishWithFailure(
			ctx,
			session,
			endedAt,
			reason,
			session.failure,
			session.failureCode,
		)
	}

	// Fecha o container Ogg e finaliza o encoder Opus.
	if err := session.stream.Close(); err != nil {
		return s.finishWithFailure(
			ctx,
			session,
			endedAt,
			reason,
			err,
			recordingFailureStreamClose,
		)
	}

	// Publica o arquivo somente após a finalização do Ogg.
	artifact, err := session.file.Commit()
	if err != nil {
		return s.finishWithFailure(
			ctx,
			session,
			endedAt,
			reason,
			err,
			recordingFailureFileCommit,
		)
	}

	audioSamples := int64(session.stream.AudioSamples())

	if err := record.Complete(
		endedAt,
		audioSamples,
		artifact.StorageKey,
		artifact.FileSizeBytes,
		reason,
	); err != nil {
		markErr := record.MarkIncomplete(
			endedAt,
			reason,
			recordingFailureCompletion,
			audioSamples,
			artifact.StorageKey,
			artifact.FileSizeBytes,
		)
		if markErr != nil {
			return errors.Join(err, markErr)
		}

		return errors.Join(err, s.repository.Update(ctx, record))
	}

	return s.repository.Update(ctx, record)
}

func (s *RecordingService) finishWithFailure(
	ctx context.Context,
	session *recordingSession,
	endedAt time.Time,
	reason domain.RecordingEndReason,
	cause error,
	failureCode string,
) error {
	if cause == nil {
		cause = ErrRecordingFailed
	}
	if failureCode == "" {
		failureCode = recordingFailureAudioWrite
	}

	var audioSamples int64
	if session.stream != nil {
		audioSamples = int64(session.stream.AudioSamples())
		session.stream.Abort()
	}

	var abortErr error
	if session.file != nil {
		abortErr = session.file.Abort()
	}

	var stateErr error

	if session.file == nil {
		stateErr = session.record.MarkFailed(
			endedAt,
			reason,
			failureCode,
		)
	} else {
		stateErr = session.record.MarkIncomplete(
			endedAt,
			reason,
			failureCode,
			audioSamples,
			"",
			0,
		)
	}

	if stateErr != nil {
		return errors.Join(cause, abortErr, stateErr)
	}

	updateErr := s.repository.Update(ctx, session.record)

	return errors.Join(
		cause,
		abortErr,
		updateErr,
	)
}

func (s *RecordingService) FinishAll(
	ctx context.Context,
	reason domain.RecordingEndReason,
) error {
	if s == nil {
		return ErrMissingDependency
	}
	if ctx == nil {
		return ErrInvalidContext
	}

	s.mu.RLock()
	sessions := make([]*recordingSession, 0, len(s.sessions))
	for _, session := range s.sessions {
		sessions = append(sessions, session)
	}
	s.mu.RUnlock()

	var failures []error

	for _, session := range sessions {
		session.mu.Lock()
		record := session.record
		roomID := record.RoomID
		participantID := record.ParticipantID
		leaseID := record.LeaseID
		session.mu.Unlock()

		if err := s.Finish(
			ctx,
			roomID,
			participantID,
			leaseID,
			reason,
		); err != nil {
			failures = append(failures, err)
		}
	}

	return errors.Join(failures...)
}
