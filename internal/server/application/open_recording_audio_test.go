package application

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type openAudioRecordingReaderStub struct {
	recording *domain.TransmissionRecording
	err       error
	calls     int
}

func (s *openAudioRecordingReaderStub) FindByID(
	_ context.Context,
	_ string,
) (*domain.TransmissionRecording, error) {
	s.calls++
	return s.recording, s.err
}

func (s *openAudioRecordingReaderStub) ListByRoom(
	_ context.Context,
	_ string,
	_, _ int,
) ([]*domain.TransmissionRecording, int64, error) {
	return nil, 0, nil
}

type openAudioReaderStub struct {
	reader     io.ReadSeekCloser
	err        error
	storageKey string
	calls      int
}

func (s *openAudioReaderStub) Open(
	_ context.Context,
	storageKey string,
) (io.ReadSeekCloser, error) {
	s.calls++
	s.storageKey = storageKey
	return s.reader, s.err
}

type testReadSeekCloser struct {
	*bytes.Reader
	closed bool
}

func (r *testReadSeekCloser) Close() error {
	r.closed = true
	return nil
}

func TestOpenRecordingAudio(t *testing.T) {
	recording := &domain.TransmissionRecording{
		ID:         "recording-001",
		Status:     "completed",
		StorageKey: "2026/12/07/recording-001.ogg",
	}

	audio := &testReadSeekCloser{
		Reader: bytes.NewReader([]byte("ogg-audio")),
	}

	recordingReader := &openAudioRecordingReaderStub{
		recording: recording,
	}

	audioReader := &openAudioReaderStub{
		reader: audio,
	}

	useCase := NewOpenRecordingAudio(recordingReader, audioReader)

	result, err := useCase.Execute(
		context.Background(),
		OpenRecordingAudioCommand{
			RecordingID: recording.ID,
		},
	)

	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result == nil {
		t.Fatal("Execute() returned nil result")
	}

	if result.Recording != recording {
		t.Fatal("Execute() returned unexpected recording")
	}

	if result.Audio == nil {
		t.Fatal("Execute() returned nil audio")
	}

	if audioReader.calls != 1 {
		t.Fatalf("Open() calls = %d, want 1", audioReader.calls)
	}

	if audioReader.storageKey != recording.StorageKey {
		t.Fatalf(
			"storage key = %q, want %q",
			audioReader.storageKey,
			recording.StorageKey,
		)
	}

	payload, err := io.ReadAll(result.Audio)
	if err != nil {
		t.Fatalf("ReadAll() error = %v", err)
	}

	if string(payload) != "ogg-audio" {
		t.Fatalf("audio payload = %q", payload)
	}

	_ = result.Audio.Close()
}

func TestOpenRecordingAudioNotFound(t *testing.T) {
	recordingReader := &openAudioRecordingReaderStub{}

	audioReader := &openAudioReaderStub{}

	useCase := NewOpenRecordingAudio(recordingReader, audioReader)

	_, err := useCase.Execute(
		context.Background(),
		OpenRecordingAudioCommand{
			RecordingID: "missing",
		},
	)

	if !errors.Is(err, ErrTransmissionRecordingNotFound) {
		t.Fatalf("error = %v, want ErrTransmissionRecordingNotFound", err)
	}

	if audioReader.calls != 0 {
		t.Fatalf("Open() calls = %d, want 0", audioReader.calls)
	}
}

func TestOpenRecordingAudioRejectsUnavailableRecording(t *testing.T) {
	statuses := []string{
		"recording",
		"no_audio",
		"incomplete",
		"failed",
	}

	for _, status := range statuses {
		t.Run(status, func(t *testing.T) {
			recordingReader := &openAudioRecordingReaderStub{
				recording: &domain.TransmissionRecording{
					ID:         "recording-001",
					Status:     "recording",
					StorageKey: "2026/12/07/recording-001.ogg",
				},
			}

			audioReader := &openAudioReaderStub{}

			useCase := NewOpenRecordingAudio(recordingReader, audioReader)

			_, err := useCase.Execute(
				context.Background(),
				OpenRecordingAudioCommand{
					RecordingID: "recording-001",
				},
			)

			if !errors.Is(err, ErrRecordingAudioUnavailable) {
				t.Fatalf(
					"error = %v, want ErrRecordingAudioUnavailable",
					err,
				)
			}

			if audioReader.calls != 0 {
				t.Fatalf("Open() calls = %d, want 0", audioReader.calls)
			}
		})
	}
}

func TestOpenRecordingAudioRejectsMissingStorageKey(t *testing.T) {
	recordingReader := &openAudioRecordingReaderStub{
		recording: &domain.TransmissionRecording{
			ID:     "recording-001",
			Status: "completed",
		},
	}

	audioReader := &openAudioReaderStub{}

	useCase := NewOpenRecordingAudio(recordingReader, audioReader)

	_, err := useCase.Execute(
		context.Background(),
		OpenRecordingAudioCommand{
			RecordingID: "recording-001",
		},
	)

	if !errors.Is(err, ErrRecordingAudioUnavailable) {
		t.Fatalf("error = %v, want ErrRecordingAudioUnavailable", err)
	}

	if audioReader.calls != 0 {
		t.Fatalf("Open() calls = %d, want 0", audioReader.calls)
	}
}

func TestOpenRecordingAudioPropagatesRepositoryError(t *testing.T) {
	expectedErr := errors.New("database unavailable")

	recordingReader := &openAudioRecordingReaderStub{
		err: expectedErr,
	}

	useCase := NewOpenRecordingAudio(
		recordingReader,
		&openAudioReaderStub{},
	)

	_, err := useCase.Execute(
		context.Background(),
		OpenRecordingAudioCommand{
			RecordingID: "recording-001",
		},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want wrapped repository error", err)
	}
}

func TestOpenRecordingAudioPropagatesStorageError(t *testing.T) {
	expectedErr := ErrRecordingAudioNotFound

	recordingReader := &openAudioRecordingReaderStub{
		recording: &domain.TransmissionRecording{
			ID:         "recording-001",
			Status:     "completed",
			StorageKey: "2026/12/07/recording-001.ogg",
		},
	}

	audioReader := &openAudioReaderStub{
		err: expectedErr,
	}

	useCase := NewOpenRecordingAudio(recordingReader, audioReader)

	_, err := useCase.Execute(
		context.Background(),
		OpenRecordingAudioCommand{
			RecordingID: "recording-001",
		},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want wrapped storage error", err)
	}
}

func TestOpenRecordingAudioRejectsEmptyID(t *testing.T) {
	useCase := NewOpenRecordingAudio(
		&openAudioRecordingReaderStub{},
		&openAudioReaderStub{},
	)

	_, err := useCase.Execute(
		context.Background(),
		OpenRecordingAudioCommand{},
	)

	if !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("error = %v, want ErrInvalidCommand", err)
	}
}

func TestOpenRecordingAudioRespectsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	recordingReader := &openAudioRecordingReaderStub{}

	audioReader := &openAudioReaderStub{}

	useCase := NewOpenRecordingAudio(recordingReader, audioReader)

	_, err := useCase.Execute(
		ctx,
		OpenRecordingAudioCommand{
			RecordingID: "recording-001",
		},
	)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}

	if recordingReader.calls != 0 {
		t.Fatalf("FindByID() calls = %d, want 0", recordingReader.calls)
	}
}
