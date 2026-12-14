package application

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type recordingQueryReaderStub struct {
	byID map[string]*domain.TransmissionRecording

	records []*domain.TransmissionRecording
	total   int64

	findErr error
	listErr error

	gotRoomID string
	gotLimit  int
	gotOffset int
}

func (r *recordingQueryReaderStub) FindByID(
	ctx context.Context,
	recordingID string,
) (*domain.TransmissionRecording, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if r.findErr != nil {
		return nil, r.findErr
	}

	return r.byID[recordingID], nil
}

func (r *recordingQueryReaderStub) ListByRoom(
	ctx context.Context,
	roomID string,
	limit int,
	offset int,
) ([]*domain.TransmissionRecording, int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, 0, err
	}

	r.gotRoomID = roomID
	r.gotLimit = limit
	r.gotOffset = offset

	if r.listErr != nil {
		return nil, 0, r.listErr
	}

	return r.records, r.total, nil
}

func newQueryTestRecording(
	t *testing.T,
	id string,
	roomID string,
) *domain.TransmissionRecording {
	t.Helper()

	recording, err := domain.NewTransmissionRecording(
		id,
		roomID,
		"participant-001",
		"user-test-001",
		"lease-"+id,
		time.Date(
			2026,
			time.December,
			7,
			12,
			0,
			0,
			0,
			time.UTC,
		),
	)
	if err != nil {
		t.Fatalf("NewTransmissionRecording() error = %v", err)
	}

	return recording
}

func TestListRoomRecordings(t *testing.T) {
	recording := newQueryTestRecording(
		t,
		"recording-001",
		"room-001",
	)

	reader := &recordingQueryReaderStub{
		records: []*domain.TransmissionRecording{
			recording,
		},
		total: 1,
	}

	uc, err := NewListRoomRecordings(reader)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		ListRoomRecordingsCommand{
			RoomID: " room-001 ",
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if len(result.Recordings) != 1 {
		t.Fatalf("recordings = %d, want 1", len(result.Recordings))
	}

	if result.Total != 1 {
		t.Fatalf("total = %d, want 1", result.Total)
	}

	if result.Limit != defaultRecordingPageSize {
		t.Fatalf(
			"limit = %d, want %d",
			result.Limit,
			defaultRecordingPageSize,
		)
	}

	if reader.gotRoomID != "room-001" {
		t.Fatalf("room ID = %q", reader.gotRoomID)
	}

	if reader.gotLimit != defaultRecordingPageSize {
		t.Fatalf("repository limit = %d", reader.gotLimit)
	}
}

func TestListRoomRecordingsRejectsInvalidPagination(t *testing.T) {
	tests := []struct {
		name    string
		command ListRoomRecordingsCommand
	}{
		{
			name: "empty room ID",
			command: ListRoomRecordingsCommand{
				RoomID: " ",
			},
		},
		{
			name: "negative limit",
			command: ListRoomRecordingsCommand{
				RoomID: "room-001",
				Limit:  -1,
			},
		},
		{
			name: "limit above maximum",
			command: ListRoomRecordingsCommand{
				RoomID: "room-001",
				Limit:  maxRecordingPageSize + 1,
			},
		},
		{
			name: "negative offset",
			command: ListRoomRecordingsCommand{
				RoomID: "room-001",
				Offset: -1,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			uc, err := NewListRoomRecordings(
				&recordingQueryReaderStub{},
			)
			if err != nil {
				t.Fatal(err)
			}

			_, err = uc.Execute(
				context.Background(),
				test.command,
			)

			if !errors.Is(err, ErrInvalidCommand) {
				t.Fatalf(
					"error = %v, want ErrInvalidCommand",
					err,
				)
			}
		})
	}
}

func TestListRoomRecordingsPropagatesRepositoryError(t *testing.T) {
	expectedErr := errors.New("database unavailable")

	uc, err := NewListRoomRecordings(
		&recordingQueryReaderStub{
			listErr: expectedErr,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		ListRoomRecordingsCommand{
			RoomID: "room-001",
		},
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want wrapped repository error", err)
	}
}

func TestGetRecording(t *testing.T) {
	recording := newQueryTestRecording(
		t,
		"recording-001",
		"room-001",
	)

	uc, err := NewGetRecording(
		&recordingQueryReaderStub{
			byID: map[string]*domain.TransmissionRecording{
				recording.ID: recording,
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	result, err := uc.Execute(
		context.Background(),
		GetRecordingCommand{
			RecordingID: recording.ID,
		},
	)
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}

	if result.Recording == nil {
		t.Fatal("expected recording")
	}

	if result.Recording.ID != recording.ID {
		t.Fatalf(
			"recording ID = %q, want %q",
			result.Recording.ID,
			recording.ID,
		)
	}
}

func TestGetRecordingNotFound(t *testing.T) {
	uc, err := NewGetRecording(
		&recordingQueryReaderStub{},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		GetRecordingCommand{
			RecordingID: "missing",
		},
	)

	if !errors.Is(err, ErrTransmissionRecordingNotFound) {
		t.Fatalf(
			"error = %v, want ErrTransmissionRecordingNotFound",
			err,
		)
	}
}

func TestGetRecordingRejectsEmptyID(t *testing.T) {
	uc, err := NewGetRecording(
		&recordingQueryReaderStub{},
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = uc.Execute(
		context.Background(),
		GetRecordingCommand{
			RecordingID: " ",
		},
	)

	if !errors.Is(err, ErrInvalidCommand) {
		t.Fatalf("error = %v, want ErrInvalidCommand", err)
	}
}
