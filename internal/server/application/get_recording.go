package application

import (
	"context"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type GetRecordingCommand struct {
	RecordingID string
}

type GetRecordingResult struct {
	Recording *domain.TransmissionRecording
}

type GetRecording struct {
	recordings TransmissionRecordingReader
}

func NewGetRecording(
	recordings TransmissionRecordingReader,
) (*GetRecording, error) {
	if recordings == nil {
		return nil, ErrMissingDependency
	}

	return &GetRecording{
		recordings: recordings,
	}, nil
}

func (uc *GetRecording) Execute(
	ctx context.Context,
	command GetRecordingCommand,
) (GetRecordingResult, error) {
	if uc == nil {
		return GetRecordingResult{}, ErrMissingDependency
	}

	if ctx == nil {
		return GetRecordingResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return GetRecordingResult{}, err
	}

	recordingID := strings.TrimSpace(command.RecordingID)

	if recordingID == "" {
		return GetRecordingResult{}, ErrInvalidCommand
	}

	recording, err := uc.recordings.FindByID(
		ctx,
		recordingID,
	)
	if err != nil {
		return GetRecordingResult{}, err
	}

	if recording == nil {
		return GetRecordingResult{}, ErrTransmissionRecordingNotFound
	}

	return GetRecordingResult{
		Recording: recording,
	}, nil
}
