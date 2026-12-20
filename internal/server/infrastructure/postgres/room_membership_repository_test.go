package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type roomMembershipTestDB struct {
	execTag pgconn.CommandTag
	execErr error

	queryRowValues []any
	queryRowErr    error

	queryRows [][]any
	queryErr  error

	lastSQL    string
	lastArgs   []any
	execCalls  int
	queryCalls int
}

func (db *roomMembershipTestDB) Exec(
	_ context.Context,
	query string,
	args ...any,
) (pgconn.CommandTag, error) {
	db.execCalls++
	db.lastSQL = query
	db.lastArgs = append([]any(nil), args...)

	return db.execTag, db.execErr
}

func (db *roomMembershipTestDB) QueryRow(
	_ context.Context,
	query string,
	args ...any,
) pgx.Row {
	db.lastSQL = query
	db.lastArgs = append([]any(nil), args...)

	return roomMembershipTestRow{
		values: db.queryRowValues,
		err:    db.queryRowErr,
	}
}

func (db *roomMembershipTestDB) Query(
	_ context.Context,
	query string,
	args ...any,
) (pgx.Rows, error) {
	db.queryCalls++
	db.lastSQL = query
	db.lastArgs = append([]any(nil), args...)

	if db.queryErr != nil {
		return nil, db.queryErr
	}

	return &roomMembershipTestRows{
		values: db.queryRows,
	}, nil
}

type roomMembershipTestRow struct {
	values []any
	err    error
}

func (r roomMembershipTestRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}

	return assignRoomMembershipTestValues(dest, r.values)
}

type roomMembershipTestRows struct {
	pgx.Rows

	values  [][]any
	index   int
	current []any
}

func (r *roomMembershipTestRows) Close() {}

func (r *roomMembershipTestRows) Err() error {
	return nil
}

func (r *roomMembershipTestRows) CommandTag() pgconn.CommandTag {
	return pgconn.NewCommandTag("SELECT")
}

func (r *roomMembershipTestRows) FieldDescriptions() []pgconn.FieldDescription {
	return nil
}

func (r *roomMembershipTestRows) Next() bool {
	if r.index >= len(r.values) {
		return false
	}

	r.current = r.values[r.index]
	r.index++

	return true
}

func (r *roomMembershipTestRows) Scan(dest ...any) error {
	return assignRoomMembershipTestValues(dest, r.current)
}

func (r *roomMembershipTestRows) Values() ([]any, error) {
	return r.current, nil
}

func (r *roomMembershipTestRows) RawValues() [][]byte {
	return nil
}

func (r *roomMembershipTestRows) Conn() *pgx.Conn {
	return nil
}

func assignRoomMembershipTestValues(
	dest []any,
	values []any,
) error {
	if len(dest) != len(values) {
		return errors.New("unexpected number of scan values")
	}

	for i, value := range values {
		switch target := dest[i].(type) {
		case *string:
			v, ok := value.(string)
			if !ok {
				return errors.New("expected string")
			}
			*target = v

		case *time.Time:
			v, ok := value.(time.Time)
			if !ok {
				return errors.New("expected time.Time")
			}
			*target = v

		case *sql.NullTime:
			if value == nil {
				*target = sql.NullTime{}
				continue
			}

			v, ok := value.(time.Time)
			if !ok {
				return errors.New("expected time.Time or nil")
			}

			*target = sql.NullTime{
				Time:  v,
				Valid: true,
			}

		default:
			return errors.New("unsupported scan destination")
		}
	}

	return nil
}

func newRoomMembershipTestRepository(
	t *testing.T,
	db DBTX,
) *RoomMembershipRepository {
	t.Helper()

	repository, err := NewRoomMembershipRepository(db)
	if err != nil {
		t.Fatalf("NewRoomMembershipRepository() error = %v", err)
	}

	return repository
}

func newRoomMembershipTestRecord() domain.RoomMembership {
	return domain.RoomMembership{
		RoomID:    "room-001",
		UserID:    "user-001",
		SessionID: "session-001",
		JoinedAt:  time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC),
	}
}

func TestRoomMembershipRepositoryCreate(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository := newRoomMembershipTestRepository(t, db)
	membership := newRoomMembershipTestRecord()

	err := repository.Create(context.Background(), membership)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if len(db.lastArgs) != 4 {
		t.Fatalf("SQL arguments = %d, want 4", len(db.lastArgs))
	}

	if db.lastArgs[0] != membership.RoomID ||
		db.lastArgs[1] != membership.UserID ||
		db.lastArgs[2] != membership.SessionID {
		t.Fatalf("unexpected SQL arguments: %#v", db.lastArgs)
	}

	if !strings.Contains(db.lastSQL, "room_memberships") {
		t.Fatal("SQL must insert into room_memberships")
	}

	if !strings.Contains(db.lastSQL, "archived_at IS NULL") ||
		!strings.Contains(db.lastSQL, "FOR SHARE") {
		t.Fatal("SQL must validate and lock an active room")
	}
}

func TestRoomMembershipRepositoryCreateRejectsDuplicate(t *testing.T) {
	db := &roomMembershipTestDB{
		execErr: &pgconn.PgError{
			Code:           "23505",
			ConstraintName: "room_memberships_pk",
		},
	}

	repository := newRoomMembershipTestRepository(t, db)

	err := repository.Create(
		context.Background(),
		newRoomMembershipTestRecord(),
	)

	if !errors.Is(err, domain.ErrRoomMembershipAlreadyExists) {
		t.Fatalf(
			"error = %v, want ErrRoomMembershipAlreadyExists",
			err,
		)
	}
}

func TestRoomMembershipRepositoryCreateRejectsMissingRoom(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("INSERT 0 0"),
	}

	repository := newRoomMembershipTestRepository(t, db)

	err := repository.Create(
		context.Background(),
		newRoomMembershipTestRecord(),
	)

	if !errors.Is(err, ErrRoomNotFound) {
		t.Fatalf("error = %v, want ErrRoomNotFound", err)
	}
}

func TestRoomMembershipRepositoryCreateRejectsKickedMembership(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository := newRoomMembershipTestRepository(t, db)
	membership := newRoomMembershipTestRecord()

	kickedAt := membership.JoinedAt.Add(time.Minute)
	membership.KickedAt = &kickedAt

	err := repository.Create(context.Background(), membership)

	if !errors.Is(err, domain.ErrInvalidRoomMembership) {
		t.Fatalf(
			"error = %v, want ErrInvalidRoomMembership",
			err,
		)
	}

	if db.execCalls != 0 {
		t.Fatalf("Exec calls = %d, want 0", db.execCalls)
	}
}

func TestRoomMembershipRepositoryFindByRoomUserSession(t *testing.T) {
	membership := newRoomMembershipTestRecord()

	db := &roomMembershipTestDB{
		queryRowValues: []any{
			membership.RoomID,
			membership.UserID,
			membership.SessionID,
			membership.JoinedAt,
			nil,
		},
	}

	repository := newRoomMembershipTestRepository(t, db)

	result, found, err := repository.FindByRoomUserSession(
		context.Background(),
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
	)
	if err != nil {
		t.Fatalf("FindByRoomUserSession() error = %v", err)
	}

	if !found {
		t.Fatal("membership must be found")
	}

	if result.RoomID != membership.RoomID ||
		result.UserID != membership.UserID ||
		result.SessionID != membership.SessionID {
		t.Fatalf("unexpected membership: %+v", result)
	}

	if !result.IsActive() {
		t.Fatal("membership must be active")
	}
}

func TestRoomMembershipRepositoryFindByRoomUserSessionNotFound(t *testing.T) {
	db := &roomMembershipTestDB{
		queryRowErr: pgx.ErrNoRows,
	}

	repository := newRoomMembershipTestRepository(t, db)

	_, found, err := repository.FindByRoomUserSession(
		context.Background(),
		"room-001",
		"user-001",
		"session-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if found {
		t.Fatal("membership must not be found")
	}
}

func TestRoomMembershipRepositoryListActiveByUserSession(t *testing.T) {
	first := newRoomMembershipTestRecord()

	second := first
	second.RoomID = "room-002"
	second.JoinedAt = second.JoinedAt.Add(time.Minute)

	db := &roomMembershipTestDB{
		queryRows: [][]any{
			{
				first.RoomID,
				first.UserID,
				first.SessionID,
				first.JoinedAt,
				nil,
			},
			{
				second.RoomID,
				second.UserID,
				second.SessionID,
				second.JoinedAt,
				nil,
			},
		},
	}

	repository := newRoomMembershipTestRepository(t, db)

	result, err := repository.ListActiveByUserSession(
		context.Background(),
		"user-001",
		"session-001",
	)
	if err != nil {
		t.Fatalf("ListActiveByUserSession() error = %v", err)
	}

	if len(result) != 2 {
		t.Fatalf("memberships = %d, want 2", len(result))
	}

	if result[0].RoomID != "room-001" ||
		result[1].RoomID != "room-002" {
		t.Fatalf("unexpected room ordering: %+v", result)
	}

	if !strings.Contains(db.lastSQL, "m.kicked_at IS NULL") ||
		!strings.Contains(db.lastSQL, "r.archived_at IS NULL") {
		t.Fatal("SQL must exclude kicked memberships and archived rooms")
	}
}

func TestRoomMembershipRepositoryListActiveByUserSessionReturnsEmptySlice(
	t *testing.T,
) {
	db := &roomMembershipTestDB{}

	repository := newRoomMembershipTestRepository(t, db)

	result, err := repository.ListActiveByUserSession(
		context.Background(),
		"user-001",
		"session-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if result == nil || len(result) != 0 {
		t.Fatalf("result = %#v, want empty non-nil slice", result)
	}
}

func TestRoomMembershipRepositoryKick(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("UPDATE 1"),
	}

	repository := newRoomMembershipTestRepository(t, db)
	membership := newRoomMembershipTestRecord()

	kickedAt := membership.JoinedAt.Add(time.Hour)

	err := repository.Kick(
		context.Background(),
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
		kickedAt,
	)
	if err != nil {
		t.Fatalf("Kick() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if !strings.Contains(db.lastSQL, "COALESCE(kicked_at") {
		t.Fatal("Kick SQL must preserve the original kick timestamp")
	}
}

func TestRoomMembershipRepositoryKickIsIdempotent(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("UPDATE 1"),
	}

	repository := newRoomMembershipTestRepository(t, db)
	membership := newRoomMembershipTestRecord()

	err := repository.Kick(
		context.Background(),
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
		membership.JoinedAt.Add(time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}

	// Simula a segunda tentativa de expulsão.
	if err := repository.Kick(
		context.Background(),
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
		membership.JoinedAt.Add(2*time.Hour),
	); err != nil {
		t.Fatal(err)
	}
}

func TestRoomMembershipRepositoryKickReturnsNotFound(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag:     pgconn.NewCommandTag("UPDATE 0"),
		queryRowErr: pgx.ErrNoRows,
	}

	repository := newRoomMembershipTestRepository(t, db)
	membership := newRoomMembershipTestRecord()

	err := repository.Kick(
		context.Background(),
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
		membership.JoinedAt.Add(time.Hour),
	)

	if !errors.Is(err, domain.ErrRoomMembershipNotFound) {
		t.Fatalf(
			"error = %v, want ErrRoomMembershipNotFound",
			err,
		)
	}
}

func TestRoomMembershipRepositoryKickRejectsInvalidTime(t *testing.T) {
	membership := newRoomMembershipTestRecord()

	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("UPDATE 0"),
		queryRowValues: []any{
			membership.JoinedAt,
		},
	}

	repository := newRoomMembershipTestRepository(t, db)

	err := repository.Kick(
		context.Background(),
		membership.RoomID,
		membership.UserID,
		membership.SessionID,
		membership.JoinedAt.Add(-time.Second),
	)

	if !errors.Is(err, domain.ErrInvalidTime) {
		t.Fatalf("error = %v, want ErrInvalidTime", err)
	}
}

func TestRoomMembershipRepositoryDeleteByUserSession(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("DELETE 2"),
	}

	repository := newRoomMembershipTestRepository(t, db)

	err := repository.DeleteByUserSession(
		context.Background(),
		"user-001",
		"session-001",
	)
	if err != nil {
		t.Fatalf("DeleteByUserSession() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if !strings.Contains(db.lastSQL, "DELETE FROM room_memberships") {
		t.Fatalf("unexpected SQL: %s", db.lastSQL)
	}
}

func TestRoomMembershipRepositoryDeleteByUserSessionIsIdempotent(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("DELETE 0"),
	}

	repository := newRoomMembershipTestRepository(t, db)

	err := repository.DeleteByUserSession(
		context.Background(),
		"user-001",
		"session-001",
	)
	if err != nil {
		t.Fatalf("deleting an absent session must succeed: %v", err)
	}
}

func TestRoomMembershipRepositoryRejectsCanceledContext(t *testing.T) {
	db := &roomMembershipTestDB{
		execTag: pgconn.NewCommandTag("INSERT 0 1"),
	}

	repository := newRoomMembershipTestRepository(t, db)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := repository.Create(ctx, newRoomMembershipTestRecord())

	if !errors.Is(err, ErrInvalidContext) {
		t.Fatalf("error = %v, want ErrInvalidContext", err)
	}

	if db.execCalls != 0 {
		t.Fatalf("Exec calls = %d, want 0", db.execCalls)
	}
}
