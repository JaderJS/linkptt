package filesystem

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

var (
	ErrInvalidStorageConfig = errors.New(
		"filesystem: invalid storage configuration",
	)

	ErrInvalidRecordingID = errors.New(
		"filesystem: invalid recording identifier",
	)

	ErrInvalidContext = errors.New(
		"filesystem: invalid context",
	)

	ErrRecordingFileExists = errors.New(
		"filesystem: recording file already exists",
	)

	ErrRecordingFileClosed = errors.New(
		"filesystem: recording file is closed",
	)

	ErrEmptyRecordingFile = errors.New(
		"filesystem: cannot commit an empty recording",
	)
)

type RecordingArtifact struct {
	StorageKey    string
	FileSizeBytes int64
}

type RecordingStorage struct {
	rootDir string
}

type RecordingFile struct {
	mu sync.Mutex

	file        *os.File
	partialPath string
	finalPath   string
	storageKey  string

	closed bool
}

func NewRecordingStorage(
	rootDir string,
) (*RecordingStorage, error) {
	rootDir = strings.TrimSpace(rootDir)

	if rootDir == "" {
		return nil, ErrInvalidStorageConfig
	}

	absolutePath, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf(
			"filesystem: resolve storage directory: %w",
			err,
		)
	}

	if err := os.MkdirAll(absolutePath, 0700); err != nil {
		return nil, fmt.Errorf(
			"filesystem: create storage directory: %w",
			err,
		)
	}

	return &RecordingStorage{
		rootDir: absolutePath,
	}, nil
}

func (s *RecordingStorage) Create(
	ctx context.Context,
	recordingID string,
	startedAt time.Time,
) (*RecordingFile, error) {
	if s == nil || s.rootDir == "" {
		return nil, ErrInvalidStorageConfig
	}

	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	recordingID = strings.TrimSpace(recordingID)

	if !validRecordingID(recordingID) || startedAt.IsZero() {
		return nil, ErrInvalidRecordingID
	}

	startedAt = startedAt.UTC()

	relativeDir := filepath.Join(
		startedAt.Format("2006"),
		startedAt.Format("01"),
		startedAt.Format("02"),
	)

	directory := filepath.Join(s.rootDir, relativeDir)

	if err := os.MkdirAll(directory, 0700); err != nil {
		return nil, fmt.Errorf(
			"filesystem: create recording directory: %w",
			err,
		)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	storageKey := filepath.Join(
		relativeDir,
		recordingID+".ogg",
	)

	finalPath := filepath.Join(s.rootDir, storageKey)
	partialPath := finalPath + ".partial"

	if _, err := os.Lstat(finalPath); err == nil {
		return nil, ErrRecordingFileExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf(
			"filesystem: inspect final recording path: %w",
			err,
		)
	}

	file, err := os.OpenFile(
		partialPath,
		os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		0600,
	)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrRecordingFileExists
		}

		return nil, fmt.Errorf(
			"filesystem: create partial recording: %w",
			err,
		)
	}

	return &RecordingFile{
		file:        file,
		partialPath: partialPath,
		finalPath:   finalPath,
		storageKey:  filepath.ToSlash(storageKey),
	}, nil
}

func (f *RecordingFile) Write(
	data []byte,
) (int, error) {
	if f == nil {
		return 0, ErrRecordingFileClosed
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed || f.file == nil {
		return 0, ErrRecordingFileClosed
	}

	n, err := f.file.Write(data)
	if err != nil {
		return n, fmt.Errorf(
			"filesystem: write recording: %w",
			err,
		)
	}

	if n != len(data) {
		return n, io.ErrShortWrite
	}

	return n, nil
}

func (f *RecordingFile) Commit() (
	RecordingArtifact,
	error,
) {
	if f == nil {
		return RecordingArtifact{}, ErrRecordingFileClosed
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed || f.file == nil {
		return RecordingArtifact{}, ErrRecordingFileClosed
	}

	if err := f.file.Sync(); err != nil {
		f.closePreservingPartial()

		return RecordingArtifact{}, fmt.Errorf(
			"filesystem: sync recording: %w",
			err,
		)
	}

	info, err := f.file.Stat()
	if err != nil {
		f.closePreservingPartial()

		return RecordingArtifact{}, fmt.Errorf(
			"filesystem: inspect recording: %w",
			err,
		)
	}

	if info.Size() == 0 {
		f.closePreservingPartial()
		return RecordingArtifact{}, ErrEmptyRecordingFile
	}

	fileSize := info.Size()

	if err := f.file.Close(); err != nil {
		f.closed = true
		f.file = nil

		return RecordingArtifact{}, fmt.Errorf(
			"filesystem: close recording: %w",
			err,
		)
	}

	f.closed = true
	f.file = nil

	// os.Link creates the final name atomically without
	// replacing an existing recording.
	if err := os.Link(f.partialPath, f.finalPath); err != nil {
		return RecordingArtifact{}, fmt.Errorf(
			"filesystem: publish recording: %w",
			err,
		)
	}

	if err := os.Remove(f.partialPath); err != nil {
		return RecordingArtifact{}, fmt.Errorf(
			"filesystem: remove partial recording: %w",
			err,
		)
	}

	if err := syncDirectory(filepath.Dir(f.finalPath)); err != nil {
		return RecordingArtifact{}, fmt.Errorf(
			"filesystem: sync recording directory: %w",
			err,
		)
	}

	return RecordingArtifact{
		StorageKey:    f.storageKey,
		FileSizeBytes: fileSize,
	}, nil
}

func (f *RecordingFile) Abort() error {
	if f == nil {
		return nil
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return nil
	}

	f.closed = true

	if f.file == nil {
		return nil
	}

	syncErr := f.file.Sync()
	closeErr := f.file.Close()
	f.file = nil

	if syncErr != nil {
		return fmt.Errorf(
			"filesystem: sync partial recording: %w",
			syncErr,
		)
	}

	if closeErr != nil {
		return fmt.Errorf(
			"filesystem: close partial recording: %w",
			closeErr,
		)
	}

	// Keep the .partial file for possible recovery.
	return nil
}

func (f *RecordingFile) closePreservingPartial() {
	f.closed = true

	if f.file != nil {
		_ = f.file.Close()
		f.file = nil
	}
}

func validRecordingID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}

	for _, char := range id {
		valid := (char >= 'a' && char <= 'z') ||
			(char >= 'A' && char <= 'Z') ||
			(char >= '0' && char <= '9') ||
			char == '-' ||
			char == '_'

		if !valid {
			return false
		}
	}

	return true
}

func syncDirectory(path string) error {
	directory, err := os.Open(path)
	if err != nil {
		return err
	}

	defer directory.Close()

	return directory.Sync()
}
