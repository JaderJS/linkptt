package application

import (
	"context"
	"io"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

type TransmissionRecordingRepository interface {
	Create(
		ctx context.Context,
		recording *domain.TransmissionRecording,
	) error

	Update(
		ctx context.Context,
		recording *domain.TransmissionRecording,
	) error
}

type RecordingArtifact struct {
	StorageKey    string
	FileSizeBytes int64
}

type RecordingFile interface {
	io.Writer

	Commit() (RecordingArtifact, error)
	Abort() error
}

type RecordingStorage interface {
	Create(
		ctx context.Context,
		recordingID string,
		startedAt time.Time,
	) (RecordingFile, error)
}

type RecordingAudioStream interface {
	WriteFrame(frame protocol.AudioFrame) error
	AudioSamples() uint64
	Close() error
	Abort()
}

type RecordingAudioStreamFactory func(
	destination io.Writer,
) (RecordingAudioStream, error)
