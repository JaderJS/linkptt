package filesystem

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func newTestStorage(t *testing.T) (*RecordingStorage, string) {
	t.Helper()

	root := filepath.Join(t.TempDir(), "recordings")

	storage, err := NewRecordingStorage(root)
	if err != nil {
		t.Fatalf("NewRecordingStorage() error = %v", err)
	}

	return storage, root
}

func testRecordingTime() time.Time {
	return time.Date(
		2026, 12, 7,
		12, 30, 0, 0,
		time.UTC,
	)
}

func TestRecordingStorageCreate(t *testing.T) {
	storage, root := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-001",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	defer recording.Abort()

	expectedKey := "2026/12/07/recording-001.ogg"

	if recording.storageKey != expectedKey {
		t.Fatalf(
			"storage key = %q, want %q",
			recording.storageKey,
			expectedKey,
		)
	}

	partialPath := filepath.Join(
		root,
		filepath.FromSlash(expectedKey)+".partial",
	)

	info, err := os.Stat(partialPath)
	if err != nil {
		t.Fatalf("partial file was not created: %v", err)
	}

	if info.IsDir() {
		t.Fatal("partial path is a directory")
	}

	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf(
			"partial file permissions = %o, want no group/other permissions",
			info.Mode().Perm(),
		)
	}

	if info.Size() != 0 {
		t.Fatalf("initial file size = %d, want 0", info.Size())
	}
}

func TestRecordingStorageCommit(t *testing.T) {
	storage, root := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-002",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte("test audio data")

	n, err := recording.Write(payload)
	if err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	if n != len(payload) {
		t.Fatalf("Write() = %d, want %d", n, len(payload))
	}

	artifact, err := recording.Commit()
	if err != nil {
		t.Fatalf("Commit() error = %v", err)
	}

	if artifact.StorageKey != "2026/12/07/recording-002.ogg" {
		t.Fatalf("unexpected storage key: %s", artifact.StorageKey)
	}

	if artifact.FileSizeBytes != int64(len(payload)) {
		t.Fatalf(
			"file size = %d, want %d",
			artifact.FileSizeBytes,
			len(payload),
		)
	}

	finalPath := filepath.Join(
		root,
		filepath.FromSlash(artifact.StorageKey),
	)

	got, err := os.ReadFile(finalPath)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}

	if !bytes.Equal(got, payload) {
		t.Fatalf("file content = %q, want %q", got, payload)
	}

	partialPath := finalPath + ".partial"

	if _, err := os.Stat(partialPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partial file should not exist after commit: %v", err)
	}

	info, err := os.Stat(finalPath)
	if err != nil {
		t.Fatal(err)
	}

	if info.Mode().Perm()&0077 != 0 {
		t.Fatalf("final file permissions are too permissive: %o", info.Mode().Perm())
	}
}

func TestRecordingStorageRejectsDuplicate(t *testing.T) {
	storage, _ := newTestStorage(t)

	first, err := storage.Create(
		context.Background(),
		"recording-003",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Abort()

	_, err = storage.Create(
		context.Background(),
		"recording-003",
		testRecordingTime(),
	)

	if !errors.Is(err, ErrRecordingFileExists) {
		t.Fatalf("error = %v, want ErrRecordingFileExists", err)
	}
}

func TestRecordingStorageRejectsUnsafeIDs(t *testing.T) {
	storage, _ := newTestStorage(t)

	invalidIDs := []string{
		"",
		" ",
		"../outside",
		"recording/001",
		"recording\\001",
		"..",
		".",
		strings.Repeat("a", 129),
	}

	for _, id := range invalidIDs {
		t.Run(id, func(t *testing.T) {
			_, err := storage.Create(
				context.Background(),
				id,
				testRecordingTime(),
			)

			if !errors.Is(err, ErrInvalidRecordingID) {
				t.Fatalf(
					"error = %v, want ErrInvalidRecordingID",
					err,
				)
			}
		})
	}
}

func TestRecordingStorageRejectsZeroTime(t *testing.T) {
	storage, _ := newTestStorage(t)

	_, err := storage.Create(
		context.Background(),
		"recording-004",
		time.Time{},
	)

	if !errors.Is(err, ErrInvalidRecordingID) {
		t.Fatalf("error = %v, want ErrInvalidRecordingID", err)
	}
}

func TestRecordingStorageRejectsCanceledContext(t *testing.T) {
	storage, _ := newTestStorage(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := storage.Create(
		ctx,
		"recording-005",
		testRecordingTime(),
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}

func TestRecordingFileAbortPreservesPartial(t *testing.T) {
	storage, root := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-006",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte("interrupted audio")

	if _, err := recording.Write(payload); err != nil {
		t.Fatal(err)
	}

	if err := recording.Abort(); err != nil {
		t.Fatalf("Abort() error = %v", err)
	}

	partialPath := filepath.Join(
		root,
		"2026",
		"12",
		"07",
		"recording-006.ogg.partial",
	)

	got, err := os.ReadFile(partialPath)
	if err != nil {
		t.Fatalf("partial file should be preserved: %v", err)
	}

	if !bytes.Equal(got, payload) {
		t.Fatalf("partial content = %q, want %q", got, payload)
	}
}

func TestRecordingFileRejectsWriteAfterCommit(t *testing.T) {
	storage, _ := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-007",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := recording.Write([]byte("audio")); err != nil {
		t.Fatal(err)
	}

	if _, err := recording.Commit(); err != nil {
		t.Fatal(err)
	}

	_, err = recording.Write([]byte("more audio"))

	if !errors.Is(err, ErrRecordingFileClosed) {
		t.Fatalf("error = %v, want ErrRecordingFileClosed", err)
	}
}

func TestRecordingFileRejectsSecondCommit(t *testing.T) {
	storage, _ := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-008",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := recording.Write([]byte("audio")); err != nil {
		t.Fatal(err)
	}

	if _, err := recording.Commit(); err != nil {
		t.Fatal(err)
	}

	_, err = recording.Commit()

	if !errors.Is(err, ErrRecordingFileClosed) {
		t.Fatalf("error = %v, want ErrRecordingFileClosed", err)
	}
}

func TestRecordingFileRejectsEmptyCommit(t *testing.T) {
	storage, _ := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-009",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = recording.Commit()

	if !errors.Is(err, ErrEmptyRecordingFile) {
		t.Fatalf("error = %v, want ErrEmptyRecordingFile", err)
	}
}

func TestRecordingStorageDoesNotOverwriteFinalFile(t *testing.T) {
	storage, root := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-010",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer recording.Abort()

	if _, err := recording.Write([]byte("new audio")); err != nil {
		t.Fatal(err)
	}

	finalPath := filepath.Join(
		root,
		"2026",
		"12",
		"07",
		"recording-010.ogg",
	)

	original := []byte("existing recording")

	if err := os.WriteFile(finalPath, original, 0600); err != nil {
		t.Fatal(err)
	}

	_, err = recording.Commit()

	if err == nil {
		t.Fatal("Commit() should reject an existing final file")
	}

	got, readErr := os.ReadFile(finalPath)
	if readErr != nil {
		t.Fatal(readErr)
	}

	if !bytes.Equal(got, original) {
		t.Fatal("existing recording was overwritten")
	}
}

func TestRecordingStorageOpen(t *testing.T) {
	storage, _ := newTestStorage(t)

	recording, err := storage.Create(
		context.Background(),
		"recording-open-001",
		testRecordingTime(),
	)
	if err != nil {
		t.Fatal(err)
	}

	payload := []byte("recorded audio payload")

	if _, err := recording.Write(payload); err != nil {
		t.Fatal(err)
	}

	artifact, err := recording.Commit()
	if err != nil {
		t.Fatal(err)
	}

	file, err := storage.Open(
		context.Background(),
		artifact.StorageKey,
	)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer file.Close()

	got, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, payload) {
		t.Fatalf("content = %q, want %q", got, payload)
	}

	if _, err := file.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}

	got, err = io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, payload) {
		t.Fatal("could not seek to beginning of recording")
	}
}

func TestRecordingStorageOpenRejectsInvalidStorageKeys(t *testing.T) {
	storage, _ := newTestStorage(t)

	keys := []string{
		"",
		"../outside.ogg",
		"/etc/passwd",
		"2026/12/07/../outside.ogg",
		"2026/12/07/recording-001.txt",
		"2026/1/07/recording-001.ogg",
		"2026/13/07/recording-001.ogg",
		"2026/12/07/recording/001.ogg",
		`2026\12\07\recording-001.ogg`,
	}

	for _, key := range keys {
		t.Run(key, func(t *testing.T) {
			_, err := storage.Open(
				context.Background(),
				key,
			)

			if !errors.Is(err, ErrInvalidRecordingStorageKey) {
				t.Fatalf(
					"error = %v, want ErrInvalidRecordingStorageKey",
					err,
				)
			}
		})
	}
}

func TestRecordingStorageOpenReturnsNotFound(t *testing.T) {
	storage, _ := newTestStorage(t)

	_, err := storage.Open(
		context.Background(),
		"2026/12/07/missing-recording.ogg",
	)

	if !errors.Is(err, ErrRecordingFileNotFound) {
		t.Fatalf(
			"error = %v, want ErrRecordingFileNotFound",
			err,
		)
	}
}

func TestRecordingStorageOpenRejectsSymlink(t *testing.T) {
	storage, root := newTestStorage(t)

	directory := filepath.Join(root, "2026", "12", "07")

	if err := os.MkdirAll(directory, 0700); err != nil {
		t.Fatal(err)
	}

	outside := filepath.Join(root, "outside.ogg")

	if err := os.WriteFile(outside, []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}

	link := filepath.Join(directory, "recording-001.ogg")

	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}

	_, err := storage.Open(
		context.Background(),
		"2026/12/07/recording-001.ogg",
	)

	if !errors.Is(err, ErrInvalidRecordingStorageKey) {
		t.Fatalf(
			"error = %v, want ErrInvalidRecordingStorageKey",
			err,
		)
	}
}

func TestRecordingStorageOpenRespectsCanceledContext(t *testing.T) {
	storage, _ := newTestStorage(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := storage.Open(
		ctx,
		"2026/12/07/recording-001.ogg",
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
