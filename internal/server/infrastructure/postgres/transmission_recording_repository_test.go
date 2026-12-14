package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeTransmissionRecordingDB struct {
	commandTag pgconn.CommandTag
	execError  error

	lastSQL   string
	lastArgs  []any
	execCalls int
}

func (db *fakeTransmissionRecordingDB) Exec(
	_ context.Context,
	sql string,
	args ...any,
) (pgconn.CommandTag, error) {
	db.execCalls++
	db.lastSQL = sql
	db.lastArgs = append([]any(nil), args...)

	return db.commandTag, db.execError
}

func (db *fakeTransmissionRecordingDB) QueryRow(
	_ context.Context,
	_ string,
	_ ...any,
) pgx.Row {
	return fakeTransmissionRecordingRow{}
}

func (db *fakeTransmissionRecordingDB) Query(
	_ context.Context,
	_ string,
	_ ...any,
) (pgx.Rows, error) {
	return nil, errors.New("unexpected Query call")
}

type fakeTransmissionRecordingRow struct{}

func (fakeTransmissionRecordingRow) Scan(...any) error {
	return errors.New("unexpected Scan call")
}

func newTestTransmissionRecording(
	t *testing.T,
) *domain.TransmissionRecording {
	t.Helper()

	recording, err := domain.NewTransmissionRecording(
		"recording-001",
		"room-001",
		"participant-001",
		"user-test-001",
		"lease-001",
		time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatalf("NewTransmissionRecording() error = %v", err)
	}

	if recording.UserID != "user-test-001" {
		t.Fatalf(
			"UserID = %q, want user-test-001",
			recording.UserID,
		)
	}

	return recording
}

func newTestRecordingRepository(
	t *testing.T,
	db DBTX,
) *TransmissionRecordingRepository {
	t.Helper()

	repository, err := NewTransmissionRecordingRepository(db)
	if err != nil {
		t.Fatalf("NewTransmissionRecordingRepository() error = %v", err)
	}

	return repository
}

func TestTransmissionRecordingRepositoryCreate(t *testing.T) {
	db := &fakeTransmissionRecordingDB{
		commandTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository := newTestRecordingRepository(t, db)
	recording := newTestTransmissionRecording(t)

	err := repository.Create(context.Background(), recording)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if !strings.Contains(db.lastSQL, "INSERT INTO transmission_recordings") {
		t.Fatalf("unexpected SQL: %s", db.lastSQL)
	}

	if len(db.lastArgs) != 9 {
		t.Fatalf("SQL arguments = %d, want 9", len(db.lastArgs))
	}

	if got := db.lastArgs[0]; got != recording.ID {
		t.Errorf("ID argument = %v, want %s", got, recording.ID)
	}

	if got := db.lastArgs[1]; got != recording.RoomID {
		t.Errorf("room ID argument = %v, want %s", got, recording.RoomID)
	}

	if got := db.lastArgs[2]; got != recording.ParticipantID {
		t.Errorf(
			"participant ID argument = %v, want %s",
			got,
			recording.ParticipantID,
		)
	}

	if got := db.lastArgs[3]; got != recording.UserID {
		t.Errorf("user ID argument = %v, want %s", got, recording.UserID)
	}

	if got := db.lastArgs[4]; got != recording.LeaseID {
		t.Errorf("lease ID argument = %v, want %s", got, recording.LeaseID)
	}

	if got := db.lastArgs[6]; got != string(domain.RecordingStatusRecording) {
		t.Errorf("status argument = %v, want recording", got)
	}
}

func TestTransmissionRecordingRepositoryCreateRejectsDuplicate(t *testing.T) {
	db := &fakeTransmissionRecordingDB{
		execError: &pgconn.PgError{
			Code: "23505",
		},
	}

	repository := newTestRecordingRepository(t, db)
	recording := newTestTransmissionRecording(t)

	err := repository.Create(context.Background(), recording)

	if !errors.Is(err, ErrTransmissionRecordingAlreadyExists) {
		t.Fatalf(
			"error = %v, want ErrTransmissionRecordingAlreadyExists",
			err,
		)
	}
}

func TestTransmissionRecordingRepositoryCreatePropagatesDatabaseError(t *testing.T) {
	expectedError := errors.New("database unavailable")

	db := &fakeTransmissionRecordingDB{
		execError: expectedError,
	}

	repository := newTestRecordingRepository(t, db)
	recording := newTestTransmissionRecording(t)

	err := repository.Create(context.Background(), recording)

	if !errors.Is(err, expectedError) {
		t.Fatalf("error = %v, want wrapped database error", err)
	}
}

func TestTransmissionRecordingRepositoryUpdateCompleted(t *testing.T) {
	db := &fakeTransmissionRecordingDB{
		commandTag: pgconn.NewCommandTag("UPDATE 1"),
	}

	repository := newTestRecordingRepository(t, db)
	recording := newTestTransmissionRecording(t)

	endedAt := recording.StartedAt.Add(2 * time.Second)

	err := recording.Complete(
		endedAt,
		96000,
		"2026/12/07/recording-001.ogg",
		4096,
		domain.RecordingEndReleased,
	)
	if err != nil {
		t.Fatalf("Complete() error = %v", err)
	}

	err = repository.Update(context.Background(), recording)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if !strings.Contains(db.lastSQL, "UPDATE transmission_recordings") {
		t.Fatalf("unexpected SQL: %s", db.lastSQL)
	}

	if len(db.lastArgs) != 9 {
		t.Fatalf("SQL arguments = %d, want 9", len(db.lastArgs))
	}

	if got := db.lastArgs[0]; got != recording.ID {
		t.Errorf("ID argument = %v, want %s", got, recording.ID)
	}

	if got := db.lastArgs[2]; got != int64(2000) {
		t.Errorf("duration argument = %v, want 2000", got)
	}

	if got := db.lastArgs[3]; got != int64(96000) {
		t.Errorf("audio samples argument = %v, want 96000", got)
	}

	if got := db.lastArgs[6]; got != string(domain.RecordingStatusCompleted) {
		t.Errorf("status argument = %v, want completed", got)
	}

	if got := db.lastArgs[7]; got != string(domain.RecordingEndReleased) {
		t.Errorf("end reason argument = %v, want released", got)
	}
}
func TestTransmissionRecordingRepositoryUpdateNoAudio(t *testing.T) {
	db := &fakeTransmissionRecordingDB{
		commandTag: pgconn.NewCommandTag("UPDATE 1"),
	}

	repository := newTestRecordingRepository(t, db)
	recording := newTestTransmissionRecording(t)

	err := recording.FinishWithoutAudio(
		recording.StartedAt.Add(time.Second),
		domain.RecordingEndReleased,
	)
	if err != nil {
		t.Fatalf("FinishWithoutAudio() error = %v", err)
	}

	err = repository.Update(context.Background(), recording)
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}

	if got := db.lastArgs[4]; got != nil {
		t.Errorf("storage key = %v, want nil", got)
	}

	if got := db.lastArgs[5]; got != int64(0) {
		t.Errorf("file size = %v, want 0", got)
	}

	if got := db.lastArgs[6]; got != string(domain.RecordingStatusNoAudio) {
		t.Errorf("status = %v, want no_audio", got)
	}
}

func TestTransmissionRecordingRepositoryUpdateRejectsMissingRecording(t *testing.T) {
	db := &fakeTransmissionRecordingDB{
		commandTag: pgconn.NewCommandTag("UPDATE 0"),
	}

	repository := newTestRecordingRepository(t, db)
	recording := newTestTransmissionRecording(t)

	if err := recording.FinishWithoutAudio(
		recording.StartedAt.Add(time.Second),
		domain.RecordingEndReleased,
	); err != nil {
		t.Fatal(err)
	}

	err := repository.Update(context.Background(), recording)

	if !errors.Is(err, ErrTransmissionRecordingNotFound) {
		t.Fatalf(
			"error = %v, want ErrTransmissionRecordingNotFound",
			err,
		)
	}
}

func TestTransmissionRecordingRepositoryRejectsCanceledContext(t *testing.T) {
	db := &fakeTransmissionRecordingDB{
		commandTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository := newTestRecordingRepository(t, db)
	recording := newTestTransmissionRecording(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := repository.Create(ctx, recording)

	if !errors.Is(err, ErrInvalidContext) {
		t.Fatalf("error = %v, want ErrInvalidContext", err)
	}

	if db.execCalls != 0 {
		t.Fatalf("Exec calls = %d, want 0", db.execCalls)
	}
}
