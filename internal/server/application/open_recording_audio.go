package application

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type OpenRecordingAudioCommand struct {
	RecordingID string
}

type OpenRecordingAudioResult struct {
	Recording *domain.TransmissionRecording
	Audio     io.ReadSeekCloser
}

type OpenRecordingAudio struct {
	recordings  TransmissionRecordingReader
	audioReader RecordingAudioReader
}

func NewOpenRecordingAudio(
	recordings TransmissionRecordingReader,
	audioReader RecordingAudioReader,
) *OpenRecordingAudio {
	return &OpenRecordingAudio{
		recordings:  recordings,
		audioReader: audioReader,
	}
}

func (uc *OpenRecordingAudio) Execute(
	ctx context.Context,
	command OpenRecordingAudioCommand,
) (*OpenRecordingAudioResult, error) {
	if uc == nil || uc.recordings == nil || uc.audioReader == nil {
		return nil, ErrMissingDependency
	}

	if ctx == nil {
		return nil, ErrInvalidCommand
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	recordingID := strings.TrimSpace(command.RecordingID)
	if recordingID == "" {
		return nil, ErrInvalidCommand
	}

	recording, err := uc.recordings.FindByID(ctx, recordingID)
	if err != nil {
		return nil, fmt.Errorf("find transmission recording: %w", err)
	}

	if recording == nil {
		return nil, ErrTransmissionRecordingNotFound
	}

	// Somente gravações finalizadas podem ser reproduzidas.
	if string(recording.Status) != "completed" {
		return nil, ErrRecordingAudioUnavailable
	}

	if strings.TrimSpace(recording.StorageKey) == "" {
		return nil, ErrRecordingAudioUnavailable
	}

	audio, err := uc.audioReader.Open(ctx, recording.StorageKey)
	if err != nil {
		return nil, fmt.Errorf("open transmission recording audio: %w", err)
	}

	if audio == nil {
		return nil, fmt.Errorf(
			"%w: audio reader returned nil",
			ErrRecordingStorageFailure,
		)
	}

	// Evita devolver um arquivo aberto quando o contexto é
	// cancelado durante a operação de abertura.
	if err := ctx.Err(); err != nil {
		_ = audio.Close()
		return nil, err
	}

	return &OpenRecordingAudioResult{
		Recording: recording,
		Audio:     audio,
	}, nil
}
