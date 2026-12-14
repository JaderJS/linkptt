package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

func (r *recordingQueryRows) TypeMap() *pgtype.Map {
	return pgtype.NewMap()
}

var _ pgx.Rows = (*recordingQueryRows)(nil)

type recordingQueryDB struct {
	rowValues []any
	rowErr    error

	rowsData [][]any
	rowsErr  error

	queryRowSQL  string
	queryRowArgs []any

	querySQL  string
	queryArgs []any
}

var _ DBTX = (*recordingQueryDB)(nil)

func (db *recordingQueryDB) Exec(
	context.Context,
	string,
	...any,
) (pgconn.CommandTag, error) {
	return pgconn.NewCommandTag(""), nil
}

func (db *recordingQueryDB) QueryRow(
	_ context.Context,
	query string,
	args ...any,
) pgx.Row {
	db.queryRowSQL = query
	db.queryRowArgs = append([]any(nil), args...)

	return recordingQueryRow{
		values: db.rowValues,
		err:    db.rowErr,
	}
}

func (db *recordingQueryDB) Query(
	_ context.Context,
	query string,
	args ...any,
) (pgx.Rows, error) {
	db.querySQL = query
	db.queryArgs = append([]any(nil), args...)

	if db.rowsErr != nil {
		return nil, db.rowsErr
	}

	return &recordingQueryRows{
		data: db.rowsData,
	}, nil
}

type recordingQueryRow struct {
	values []any
	err    error
}

func (r recordingQueryRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}

	return assignRecordingValues(dest, r.values)
}

type recordingQueryRows struct {
	data    [][]any
	index   int
	current []any
	err     error
}

func (r *recordingQueryRows) Close() {}

func (r *recordingQueryRows) Err() error {
	return r.err
}

func (r *recordingQueryRows) CommandTag() pgconn.CommandTag {
	return pgconn.CommandTag{}
}

func (r *recordingQueryRows) FieldDescriptions() []pgconn.FieldDescription {
	return nil
}

func (r *recordingQueryRows) Next() bool {
	if r.index >= len(r.data) {
		return false
	}

	r.current = r.data[r.index]
	r.index++

	return true
}

func (r *recordingQueryRows) Scan(dest ...any) error {
	return assignRecordingValues(dest, r.current)
}

func (r *recordingQueryRows) Values() ([]any, error) {
	return r.current, nil
}

func (r *recordingQueryRows) RawValues() [][]byte {
	return nil
}

func (r *recordingQueryRows) Conn() *pgx.Conn {
	return nil
}

// assignRecordingValues simulates the value assignment performed by pgx.
func assignRecordingValues(
	dest []any,
	values []any,
) error {
	if len(dest) != len(values) {
		return fmt.Errorf(
			"scan destination count = %d, values count = %d",
			len(dest),
			len(values),
		)
	}

	for i := range dest {
		if scanner, ok := dest[i].(sql.Scanner); ok {
			if err := scanner.Scan(values[i]); err != nil {
				return fmt.Errorf("scan column %d: %w", i, err)
			}

			continue
		}

		target := reflect.ValueOf(dest[i])

		if target.Kind() != reflect.Pointer || target.IsNil() {
			return fmt.Errorf("destination %d is not a valid pointer", i)
		}

		target = target.Elem()

		if values[i] == nil {
			target.Set(reflect.Zero(target.Type()))
			continue
		}

		source := reflect.ValueOf(values[i])

		if source.Type().AssignableTo(target.Type()) {
			target.Set(source)
			continue
		}

		if source.Type().ConvertibleTo(target.Type()) {
			target.Set(source.Convert(target.Type()))
			continue
		}

		return fmt.Errorf(
			"cannot assign %T to destination %s",
			values[i],
			target.Type(),
		)
	}

	return nil
}

func completedRecordingRow(
	id string,
	startedAt time.Time,
) []any {
	endedAt := startedAt.Add(3 * time.Second)

	return []any{
		id,
		"room-001",
		"participant-001",
		"user-test-001",
		"lease-" + id,
		startedAt,
		endedAt,
		int64(3000),
		int64(144000),
		"2026/12/07/" + id + ".ogg",
		int64(8192),
		"completed",
		"released",
		nil,
	}
}

func noAudioRecordingRow(
	id string,
	startedAt time.Time,
) []any {
	endedAt := startedAt.Add(2 * time.Second)

	return []any{
		id,
		"room-001",
		"participant-002",
		"user-test-001",
		"lease-" + id,
		startedAt,
		endedAt,
		int64(2000),
		int64(0),
		nil,
		int64(0),
		"no_audio",
		"released",
		nil,
	}
}

func TestTransmissionRecordingRepositoryFindByID(t *testing.T) {
	startedAt := time.Date(
		2026, 12, 7,
		12, 0, 0, 0,
		time.UTC,
	)

	db := &recordingQueryDB{
		rowValues: completedRecordingRow(
			"recording-001",
			startedAt,
		),
	}

	repository := newTestRecordingRepository(t, db)

	recording, err := repository.FindByID(
		context.Background(),
		"recording-001",
	)
	if err != nil {
		t.Fatalf("FindByID() error = %v", err)
	}

	if recording == nil {
		t.Fatal("expected recording, got nil")
	}

	if recording.ID != "recording-001" {
		t.Errorf("ID = %q, want recording-001", recording.ID)
	}

	if recording.RoomID != "room-001" {
		t.Errorf("RoomID = %q, want room-001", recording.RoomID)
	}

	if recording.ParticipantID != "participant-001" {
		t.Errorf(
			"ParticipantID = %q, want participant-001",
			recording.ParticipantID,
		)
	}

	if recording.Status != "completed" {
		t.Errorf("Status = %q, want completed", recording.Status)
	}

	if recording.PTTDuration != 3*time.Second {
		t.Errorf(
			"PTTDuration = %s, want 3s",
			recording.PTTDuration,
		)
	}

	if recording.EndedAt == nil {
		t.Fatal("expected EndedAt")
	}

	if recording.StorageKey != "2026/12/07/recording-001.ogg" {
		t.Errorf("unexpected StorageKey: %q", recording.StorageKey)
	}

	if recording.FileSizeBytes != 8192 {
		t.Errorf("FileSizeBytes = %d, want 8192", recording.FileSizeBytes)
	}

	if !strings.Contains(db.queryRowSQL, "FROM transmission_recordings") {
		t.Fatalf("unexpected SQL: %s", db.queryRowSQL)
	}

	if !strings.Contains(db.queryRowSQL, "WHERE id = $1") {
		t.Fatalf("query should filter by ID: %s", db.queryRowSQL)
	}

	if len(db.queryRowArgs) != 1 ||
		db.queryRowArgs[0] != "recording-001" {
		t.Fatalf("unexpected query arguments: %v", db.queryRowArgs)
	}
}

func TestTransmissionRecordingRepositoryFindByIDReturnsNilWhenMissing(
	t *testing.T,
) {
	db := &recordingQueryDB{
		rowErr: pgx.ErrNoRows,
	}

	repository := newTestRecordingRepository(t, db)

	recording, err := repository.FindByID(
		context.Background(),
		"missing-recording",
	)

	if err != nil {
		t.Fatalf("FindByID() error = %v, want nil", err)
	}

	if recording != nil {
		t.Fatal("expected nil recording for missing ID")
	}
}

func TestTransmissionRecordingRepositoryFindByIDPropagatesDatabaseError(
	t *testing.T,
) {
	expectedErr := errors.New("database unavailable")

	db := &recordingQueryDB{
		rowErr: expectedErr,
	}

	repository := newTestRecordingRepository(t, db)

	_, err := repository.FindByID(
		context.Background(),
		"recording-001",
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want wrapped database error", err)
	}
}

func TestTransmissionRecordingRepositoryFindByIDRejectsEmptyID(
	t *testing.T,
) {
	db := &recordingQueryDB{}

	repository := newTestRecordingRepository(t, db)

	_, err := repository.FindByID(
		context.Background(),
		" ",
	)

	if !errors.Is(err, ErrInvalidTransmissionRecordingQuery) {
		t.Fatalf(
			"error = %v, want ErrInvalidTransmissionRecordingQuery",
			err,
		)
	}
}

func TestTransmissionRecordingRepositoryListByRoom(t *testing.T) {
	startedAt := time.Date(
		2026, 12, 7,
		12, 0, 0, 0,
		time.UTC,
	)

	db := &recordingQueryDB{
		rowValues: []any{int64(2)},
		rowsData: [][]any{
			completedRecordingRow("recording-001", startedAt),
			noAudioRecordingRow(
				"recording-002",
				startedAt.Add(-time.Minute),
			),
		},
	}

	repository := newTestRecordingRepository(t, db)

	recordings, total, err := repository.ListByRoom(
		context.Background(),
		" room-001 ",
		25,
		50,
	)
	if err != nil {
		t.Fatalf("ListByRoom() error = %v", err)
	}

	if total != 2 {
		t.Fatalf("total = %d, want 2", total)
	}

	if len(recordings) != 2 {
		t.Fatalf("recordings = %d, want 2", len(recordings))
	}

	if recordings[0].ID != "recording-001" {
		t.Errorf("first recording ID = %q", recordings[0].ID)
	}

	if recordings[0].Status != "completed" {
		t.Errorf("first status = %q, want completed", recordings[0].Status)
	}

	if recordings[1].ID != "recording-002" {
		t.Errorf("second recording ID = %q", recordings[1].ID)
	}

	if recordings[1].Status != "no_audio" {
		t.Errorf("second status = %q, want no_audio", recordings[1].Status)
	}

	if recordings[1].EndedAt == nil {
		t.Error("expected EndedAt on no_audio recording")
	}

	if recordings[1].StorageKey != "" {
		t.Errorf(
			"no_audio StorageKey = %q, want empty",
			recordings[1].StorageKey,
		)
	}

	if !strings.Contains(db.querySQL, "ORDER BY started_at DESC, id DESC") {
		t.Errorf("query must have deterministic ordering: %s", db.querySQL)
	}

	if !strings.Contains(db.querySQL, "LIMIT $2 OFFSET $3") {
		t.Errorf("query must support pagination: %s", db.querySQL)
	}

	if len(db.queryArgs) != 3 {
		t.Fatalf("query arguments = %v, want 3 arguments", db.queryArgs)
	}

	if db.queryArgs[0] != "room-001" ||
		db.queryArgs[1] != 25 ||
		db.queryArgs[2] != 50 {
		t.Errorf("unexpected pagination arguments: %v", db.queryArgs)
	}
}

func TestTransmissionRecordingRepositoryListByRoomReturnsEmptySlice(
	t *testing.T,
) {
	db := &recordingQueryDB{
		rowValues: []any{int64(0)},
		rowsData:  [][]any{},
	}

	repository := newTestRecordingRepository(t, db)

	recordings, total, err := repository.ListByRoom(
		context.Background(),
		"room-001",
		50,
		0,
	)
	if err != nil {
		t.Fatalf("ListByRoom() error = %v", err)
	}

	if recordings == nil {
		t.Fatal("expected empty slice, got nil")
	}

	if len(recordings) != 0 {
		t.Fatalf("recordings = %d, want 0", len(recordings))
	}

	if total != 0 {
		t.Fatalf("total = %d, want 0", total)
	}
}

func TestTransmissionRecordingRepositoryListByRoomPropagatesCountError(
	t *testing.T,
) {
	expectedErr := errors.New("count query failed")

	db := &recordingQueryDB{
		rowErr: expectedErr,
	}

	repository := newTestRecordingRepository(t, db)

	_, _, err := repository.ListByRoom(
		context.Background(),
		"room-001",
		50,
		0,
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want wrapped database error", err)
	}
}

func TestTransmissionRecordingRepositoryListByRoomPropagatesQueryError(
	t *testing.T,
) {
	expectedErr := errors.New("list query failed")

	db := &recordingQueryDB{
		rowValues: []any{int64(1)},
		rowsErr:   expectedErr,
	}

	repository := newTestRecordingRepository(t, db)

	_, _, err := repository.ListByRoom(
		context.Background(),
		"room-001",
		50,
		0,
	)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("error = %v, want wrapped database error", err)
	}
}

func TestTransmissionRecordingRepositoryListByRoomRejectsInvalidQuery(
	t *testing.T,
) {
	tests := []struct {
		name   string
		roomID string
		limit  int
		offset int
	}{
		{
			name:   "empty room ID",
			roomID: " ",
			limit:  50,
		},
		{
			name:   "zero limit",
			roomID: "room-001",
			limit:  0,
		},
		{
			name:   "negative limit",
			roomID: "room-001",
			limit:  -1,
		},
		{
			name:   "negative offset",
			roomID: "room-001",
			limit:  50,
			offset: -1,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			db := &recordingQueryDB{}
			repository := newTestRecordingRepository(t, db)

			_, _, err := repository.ListByRoom(
				context.Background(),
				test.roomID,
				test.limit,
				test.offset,
			)

			if !errors.Is(err, ErrInvalidTransmissionRecordingQuery) {
				t.Fatalf(
					"error = %v, want ErrInvalidTransmissionRecordingQuery",
					err,
				)
			}

			if db.queryRowSQL != "" || db.querySQL != "" {
				t.Fatal("database must not be queried for invalid input")
			}
		})
	}
}

func TestTransmissionRecordingRepositoryListByRoomRespectsCanceledContext(
	t *testing.T,
) {
	db := &recordingQueryDB{}

	repository := newTestRecordingRepository(t, db)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, _, err := repository.ListByRoom(
		ctx,
		"room-001",
		50,
		0,
	)

	if !errors.Is(err, ErrInvalidContext) {
		t.Fatalf("error = %v, want ErrInvalidContext", err)
	}

	if db.queryRowSQL != "" || db.querySQL != "" {
		t.Fatal("database must not be queried with canceled context")
	}
}
