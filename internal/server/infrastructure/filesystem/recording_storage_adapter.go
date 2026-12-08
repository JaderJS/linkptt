package filesystem

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
)

type ApplicationRecordingStorage struct {
	storage *RecordingStorage
}

func NewApplicationRecordingStorage(
	rootDir string,
) (*ApplicationRecordingStorage, error) {
	storage, err := NewRecordingStorage(rootDir)
	if err != nil {
		return nil, err
	}

	return &ApplicationRecordingStorage{
		storage: storage,
	}, nil
}

func (s *ApplicationRecordingStorage) Create(
	ctx context.Context,
	recordingID string,
	startedAt time.Time,
) (application.RecordingFile, error) {
	if s == nil || s.storage == nil {
		return nil, ErrInvalidStorageConfig
	}

	file, err := s.storage.Create(ctx, recordingID, startedAt)
	if err != nil {
		return nil, err
	}

	return &applicationRecordingFile{
		file: file,
	}, nil
}

type applicationRecordingFile struct {
	file *RecordingFile
}

func (f *applicationRecordingFile) Write(
	data []byte,
) (int, error) {
	if f == nil || f.file == nil {
		return 0, ErrRecordingFileClosed
	}

	return f.file.Write(data)
}

func (f *applicationRecordingFile) Commit() (
	application.RecordingArtifact,
	error,
) {
	if f == nil || f.file == nil {
		return application.RecordingArtifact{}, ErrRecordingFileClosed
	}

	artifact, err := f.file.Commit()
	if err != nil {
		return application.RecordingArtifact{}, err
	}

	return application.RecordingArtifact{
		StorageKey:    artifact.StorageKey,
		FileSizeBytes: artifact.FileSizeBytes,
	}, nil
}

func (f *applicationRecordingFile) Abort() error {
	if f == nil || f.file == nil {
		return nil
	}

	return f.file.Abort()
}

func (s *ApplicationRecordingStorage) Open(
	ctx context.Context,
	storageKey string,
) (io.ReadSeekCloser, error) {
	if s == nil || s.storage == nil {
		return nil, ErrInvalidStorageConfig
	}

	file, err := s.storage.Open(ctx, storageKey)
	if err != nil {
		if errors.Is(err, ErrRecordingFileNotFound) {
			return nil, application.ErrRecordingAudioNotFound
		}

		return nil, fmt.Errorf(
			"%w: %w",
			application.ErrRecordingStorageFailure,
			err,
		)
	}

	return file, nil
}

var _ application.RecordingStorage = (*ApplicationRecordingStorage)(nil)
var _ application.RecordingFile = (*applicationRecordingFile)(nil)
var _ application.RecordingAudioReader = (*ApplicationRecordingStorage)(nil)
