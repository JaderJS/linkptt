package application

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

type recordingTestRepository struct {
	mu sync.Mutex

	records     map[string]*domain.TransmissionRecording
	createCalls int
	updateCalls int
}

func newRecordingTestRepository() *recordingTestRepository {
	return &recordingTestRepository{
		records: make(map[string]*domain.TransmissionRecording),
	}
}

func (r *recordingTestRepository) Create(
	ctx context.Context,
	record *domain.TransmissionRecording,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.records[record.ID]; exists {
		return errors.New("recording already exists")
	}

	r.records[record.ID] = record
	r.createCalls++

	return nil
}

func (r *recordingTestRepository) Update(
	ctx context.Context,
	record *domain.TransmissionRecording,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.records[record.ID]; !exists {
		return errors.New("recording not found")
	}

	r.records[record.ID] = record
	r.updateCalls++

	return nil
}

func (r *recordingTestRepository) get(id string) *domain.TransmissionRecording {
	r.mu.Lock()
	defer r.mu.Unlock()

	return r.records[id]
}

type recordingTestStorage struct {
	files []*recordingTestFile
}

func (s *recordingTestStorage) Create(
	ctx context.Context,
	recordingID string,
	startedAt time.Time,
) (RecordingFile, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	file := &recordingTestFile{
		storageKey: "2026/12/07/" + recordingID + ".ogg",
	}

	s.files = append(s.files, file)

	return file, nil
}

type recordingTestFile struct {
	bytes.Buffer

	storageKey string
	committed  bool
	aborted    bool
}

func (f *recordingTestFile) Commit() (RecordingArtifact, error) {
	if f.aborted {
		return RecordingArtifact{}, errors.New("file was aborted")
	}

	f.committed = true

	return RecordingArtifact{
		StorageKey:    f.storageKey,
		FileSizeBytes: int64(f.Len()),
	}, nil
}

func (f *recordingTestFile) Abort() error {
	f.aborted = true
	return nil
}

type recordingTestStream struct {
	destination io.Writer

	audioSamples uint64
	writeErr     error
	closeErr     error

	closed  bool
	aborted bool
}

func (s *recordingTestStream) WriteFrame(
	frame protocol.AudioFrame,
) error {
	if s.writeErr != nil {
		return s.writeErr
	}

	if _, err := s.destination.Write(frame.Payload); err != nil {
		return err
	}

	s.audioSamples += 960

	return nil
}

func (s *recordingTestStream) AudioSamples() uint64 {
	return s.audioSamples
}

func (s *recordingTestStream) Close() error {
	s.closed = true
	return s.closeErr
}

func (s *recordingTestStream) Abort() {
	s.aborted = true
}

func newRecordingServiceFixture(
	t *testing.T,
	streamCreateErr error,
	streamWriteErr error,
) (
	*RecordingService,
	*recordingTestRepository,
	*recordingTestStorage,
	*fixedClock,
) {
	t.Helper()

	repository := newRecordingTestRepository()
	storage := &recordingTestStorage{}

	clock := &fixedClock{
		now: time.Date(
			2026,
			time.December,
			7,
			12,
			0,
			0,
			0,
			time.UTC,
		),
	}

	ids := &sequenceIDGenerator{
		ids: []string{"recording-001"},
	}

	factory := func(
		destination io.Writer,
	) (RecordingAudioStream, error) {
		if streamCreateErr != nil {
			return nil, streamCreateErr
		}

		return &recordingTestStream{
			destination: destination,
			writeErr:    streamWriteErr,
		}, nil
	}

	service, err := NewRecordingService(
		repository,
		storage,
		clock,
		ids,
		factory,
	)
	if err != nil {
		t.Fatal(err)
	}

	return service, repository, storage, clock
}

func startTestRecording(
	t *testing.T,
	service *RecordingService,
) {
	t.Helper()

	err := service.Start(
		context.Background(),
		StartRecordingCommand{
			RoomID:        "room-001",
			ParticipantID: "participant-001",
			UserID:        "user-test-001",
			LeaseID:       "lease-001",
			StartedAt: time.Date(
				2026,
				time.December,
				7,
				12,
				0,
				0,
				0,
				time.UTC,
			),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
}

func testRecordingFrame() protocol.AudioFrame {
	return protocol.AudioFrame{
		RoomID:    "room-001",
		Sequence:  1,
		Timestamp: 0,
		Payload:   []byte{0x01, 0x02, 0x03, 0x04},
	}
}

func TestRecordingServiceStartsWithoutCreatingAudioFile(t *testing.T) {
	service, repository, storage, clock := newRecordingServiceFixture(
		t,
		nil,
		nil,
	)

	startTestRecording(t, service)

	if repository.createCalls != 1 {
		t.Fatalf("metadata creates = %d, want 1", repository.createCalls)
	}

	if len(storage.files) != 0 {
		t.Fatal("audio file must not exist before the first audio frame")
	}

	clock.now = clock.now.Add(2 * time.Second)

	err := service.Finish(
		context.Background(),
		"room-001",
		"participant-001",
		"lease-001",
		domain.RecordingEndReleased,
	)
	if err != nil {
		t.Fatal(err)
	}

	record := repository.get("recording-001")

	if record.Status != domain.RecordingStatusNoAudio {
		t.Fatalf(
			"status = %s, want %s",
			record.Status,
			domain.RecordingStatusNoAudio,
		)
	}

	if len(storage.files) != 0 {
		t.Fatal("no-audio recording must not create a file")
	}
}

func TestRecordingServiceCompletesAudioRecording(t *testing.T) {
	service, repository, storage, clock := newRecordingServiceFixture(
		t,
		nil,
		nil,
	)

	startTestRecording(t, service)

	if err := service.WriteFrame(
		context.Background(),
		"room-001",
		"participant-001",
		"lease-001",
		testRecordingFrame(),
	); err != nil {
		t.Fatal(err)
	}

	if len(storage.files) != 1 {
		t.Fatalf("files created = %d, want 1", len(storage.files))
	}

	if storage.files[0].committed {
		t.Fatal("file must not be committed before PTT finishes")
	}

	secondFrame := testRecordingFrame()
	secondFrame.Sequence = 2
	secondFrame.Timestamp = 960

	if err := service.WriteFrame(
		context.Background(),
		"room-001",
		"participant-001",
		"lease-001",
		secondFrame,
	); err != nil {
		t.Fatal(err)
	}

	clock.now = clock.now.Add(2 * time.Second)

	err := service.Finish(
		context.Background(),
		"room-001",
		"participant-001",
		"lease-001",
		domain.RecordingEndReleased,
	)
	if err != nil {
		t.Fatal(err)
	}

	record := repository.get("recording-001")

	if record.Status != domain.RecordingStatusCompleted {
		t.Fatalf(
			"status = %s, want %s",
			record.Status,
			domain.RecordingStatusCompleted,
		)
	}

	if record.AudioSamples != 1920 {
		t.Fatalf("audio samples = %d, want 1920", record.AudioSamples)
	}

	if record.StorageKey != "2026/12/07/recording-001.ogg" {
		t.Fatalf("unexpected storage key: %s", record.StorageKey)
	}

	if record.FileSizeBytes == 0 {
		t.Fatal("expected non-empty recording file")
	}

	if !storage.files[0].committed {
		t.Fatal("recording file was not committed")
	}

	if storage.files[0].aborted {
		t.Fatal("completed recording must not be aborted")
	}
}

func TestRecordingServiceMarksWriteFailureAsIncomplete(t *testing.T) {
	writeErr := errors.New("simulated audio write failure")

	service, repository, storage, clock := newRecordingServiceFixture(
		t,
		nil,
		writeErr,
	)

	startTestRecording(t, service)

	err := service.WriteFrame(
		context.Background(),
		"room-001",
		"participant-001",
		"lease-001",
		testRecordingFrame(),
	)
	if !errors.Is(err, writeErr) {
		t.Fatalf("expected write failure, got %v", err)
	}

	clock.now = clock.now.Add(2 * time.Second)

	err = service.Finish(
		context.Background(),
		"room-001",
		"participant-001",
		"lease-001",
		domain.RecordingEndReleased,
	)
	if !errors.Is(err, writeErr) {
		t.Fatalf("expected original write failure, got %v", err)
	}

	record := repository.get("recording-001")

	if record.Status != domain.RecordingStatusIncomplete {
		t.Fatalf(
			"status = %s, want %s",
			record.Status,
			domain.RecordingStatusIncomplete,
		)
	}

	if record.FailureCode != recordingFailureAudioWrite {
		t.Fatalf("failure code = %q", record.FailureCode)
	}

	if len(storage.files) != 1 {
		t.Fatalf("files created = %d, want 1", len(storage.files))
	}

	if !storage.files[0].aborted {
		t.Fatal("failed recording must preserve its partial file")
	}

	if storage.files[0].committed {
		t.Fatal("failed recording must not be published")
	}
}

func TestRecordingServiceRejectsDuplicateLease(t *testing.T) {
	service, _, _, _ := newRecordingServiceFixture(t, nil, nil)

	startTestRecording(t, service)

	err := service.Start(
		context.Background(),
		StartRecordingCommand{
			RoomID:        "room-001",
			ParticipantID: "participant-001",
			UserID:        "user-test-001",
			LeaseID:       "lease-001",
			StartedAt:     time.Now().UTC(),
		},
	)

	if !errors.Is(err, ErrRecordingAlreadyActive) {
		t.Fatalf("expected ErrRecordingAlreadyActive, got %v", err)
	}
}

func TestRecordingServiceRejectsDifferentParticipant(t *testing.T) {
	service, _, _, _ := newRecordingServiceFixture(t, nil, nil)

	startTestRecording(t, service)

	err := service.WriteFrame(
		context.Background(),
		"room-001",
		"another-participant",
		"lease-001",
		testRecordingFrame(),
	)

	if !errors.Is(err, ErrRecordingIdentity) {
		t.Fatalf("expected ErrRecordingIdentity, got %v", err)
	}
}

func TestRecordingServiceFinishIsIdempotent(t *testing.T) {
	service, repository, _, clock := newRecordingServiceFixture(
		t,
		nil,
		nil,
	)

	startTestRecording(t, service)

	clock.now = clock.now.Add(time.Second)

	for range 2 {
		err := service.Finish(
			context.Background(),
			"room-001",
			"participant-001",
			"lease-001",
			domain.RecordingEndReleased,
		)
		if err != nil {
			t.Fatal(err)
		}
	}

	if repository.updateCalls != 1 {
		t.Fatalf("metadata updates = %d, want 1", repository.updateCalls)
	}
}
