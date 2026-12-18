package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type accessTokenTestTx struct {
	pgx.Tx

	roomRows [][]any

	execCalls int
	failAt    int

	execSQL   []string
	execArgs  [][]any
	execError error

	committed  bool
	rolledBack bool
}

func (tx *accessTokenTestTx) Exec(
	_ context.Context,
	query string,
	args ...any,
) (pgconn.CommandTag, error) {
	tx.execCalls++
	tx.execSQL = append(tx.execSQL, query)
	tx.execArgs = append(tx.execArgs, append([]any(nil), args...))

	if tx.failAt > 0 && tx.execCalls == tx.failAt {
		if tx.execError != nil {
			return pgconn.CommandTag{}, tx.execError
		}

		return pgconn.CommandTag{}, errors.New(
			"simulated database failure",
		)
	}

	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (tx *accessTokenTestTx) Query(
	_ context.Context,
	_ string,
	_ ...any,
) (pgx.Rows, error) {
	return &accessTokenTestRows{
		data: tx.roomRows,
	}, nil
}

func (tx *accessTokenTestTx) Commit(context.Context) error {
	tx.committed = true
	return nil
}

func (tx *accessTokenTestTx) Rollback(context.Context) error {
	tx.rolledBack = true
	return nil
}

type accessTokenTestDB struct {
	tx *accessTokenTestTx

	rowsData [][]any

	commandTag pgconn.CommandTag
	execError  error
	execCalls  int
	lastSQL    string
	lastArgs   []any

	queryCalls int
	querySQL   string
	queryArgs  []any
	queryError error
}

func (db *accessTokenTestDB) Begin(context.Context) (pgx.Tx, error) {
	return db.tx, nil
}

func (db *accessTokenTestDB) Exec(
	_ context.Context,
	query string,
	args ...any,
) (pgconn.CommandTag, error) {
	db.execCalls++
	db.lastSQL = query
	db.lastArgs = append([]any(nil), args...)

	return db.commandTag, db.execError
}

func (db *accessTokenTestDB) QueryRow(
	context.Context,
	string,
	...any,
) pgx.Row {
	return fakeTransmissionRecordingRow{}
}

func (db *accessTokenTestDB) Query(
	_ context.Context,
	query string,
	args ...any,
) (pgx.Rows, error) {
	db.queryCalls++
	db.querySQL = query
	db.queryArgs = append([]any(nil), args...)

	if db.queryError != nil {
		return nil, db.queryError
	}

	return &accessTokenTestRows{
		data: db.rowsData,
	}, nil
}

type accessTokenTestRows struct {
	pgx.Rows

	data    [][]any
	index   int
	current []any
}

func (rows *accessTokenTestRows) Close() {}

func (rows *accessTokenTestRows) Err() error {
	return nil
}

func (rows *accessTokenTestRows) Next() bool {
	if rows.index >= len(rows.data) {
		return false
	}

	rows.current = rows.data[rows.index]
	rows.index++

	return true
}

func (rows *accessTokenTestRows) Scan(dest ...any) error {
	return assignRecordingValues(dest, rows.current)
}

func newAccessTokenTestAggregate(
	t *testing.T,
) (*domain.AccessToken, []byte, time.Time) {
	t.Helper()

	const secret = "lptt_test-secret-that-is-never-persisted"

	rawHash := sha256.Sum256([]byte(secret))
	hash := domain.AccessTokenHash(rawHash)

	createdAt := time.Date(
		2026, time.December, 18,
		12, 0, 0, 0,
		time.UTC,
	)

	expiresAt := createdAt.Add(24 * time.Hour)

	token, err := domain.NewAccessToken(
		"token-001",
		"user-001",
		"Terminal Norte",
		hash,
		"lptt_test",
		"admin-001",
		createdAt,
		&expiresAt,
		[]string{"room-002", "room-001"},
	)
	if err != nil {
		t.Fatal(err)
	}

	return token, []byte(secret), createdAt
}

func newAccessTokenTestRepository(
	t *testing.T,
	db DBTX,
) *AccessTokenRepository {
	t.Helper()

	repository, err := NewAccessTokenRepository(db)
	if err != nil {
		t.Fatalf("NewAccessTokenRepository() error = %v", err)
	}

	return repository
}

func TestAccessTokenRepositoryCreateIsTransactional(t *testing.T) {
	tx := &accessTokenTestTx{
		roomRows: [][]any{
			{"room-001"},
			{"room-002"},
		},
	}

	db := &accessTokenTestDB{tx: tx}
	repository := newAccessTokenTestRepository(t, db)

	token, secret, _ := newAccessTokenTestAggregate(t)

	if err := repository.Create(context.Background(), token); err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	// Uma inserção do token e duas associações de sala.
	if tx.execCalls != 3 {
		t.Fatalf("transaction operations = %d, want 3", tx.execCalls)
	}

	if !tx.committed {
		t.Fatal("transaction was not committed")
	}

	if tx.rolledBack {
		t.Fatal("transaction unexpectedly rolled back")
	}

	if len(tx.execArgs[0]) != 8 {
		t.Fatalf("token insert arguments = %d, want 8", len(tx.execArgs[0]))
	}

	storedHash, ok := tx.execArgs[0][3].([]byte)
	if !ok {
		t.Fatalf("stored hash argument has type %T, want []byte", tx.execArgs[0][3])
	}

	expectedHash := token.TokenHash()

	if !bytes.Equal(storedHash, expectedHash[:]) {
		t.Fatal("persisted hash does not match token hash")
	}

	if bytes.Equal(storedHash, secret) {
		t.Fatal("plain-text secret must never be persisted")
	}

	if tx.execArgs[1][1] != "room-001" ||
		tx.execArgs[2][1] != "room-002" {
		t.Fatalf("unexpected room associations: %#v", tx.execArgs)
	}
}

func TestAccessTokenRepositoryCreateRollsBackOnRoomFailure(t *testing.T) {
	tx := &accessTokenTestTx{
		roomRows: [][]any{
			{"room-001"},
			{"room-002"},
		},
		failAt: 2,
	}

	db := &accessTokenTestDB{tx: tx}
	repository := newAccessTokenTestRepository(t, db)

	token, _, _ := newAccessTokenTestAggregate(t)

	err := repository.Create(context.Background(), token)
	if err == nil {
		t.Fatal("expected database failure")
	}

	if tx.committed {
		t.Fatal("transaction must not commit after failure")
	}

	if !tx.rolledBack {
		t.Fatal("transaction was not rolled back")
	}
}

func TestAccessTokenRepositoryCreateRejectsUnavailableRoom(t *testing.T) {
	tx := &accessTokenTestTx{
		// O token pede duas salas, mas somente uma está ativa.
		roomRows: [][]any{
			{"room-001"},
		},
	}

	db := &accessTokenTestDB{tx: tx}
	repository := newAccessTokenTestRepository(t, db)

	token, _, _ := newAccessTokenTestAggregate(t)

	err := repository.Create(context.Background(), token)

	if !errors.Is(err, ErrAccessTokenRoomsUnavailable) {
		t.Fatalf(
			"error = %v, want ErrAccessTokenRoomsUnavailable",
			err,
		)
	}

	if tx.execCalls != 0 {
		t.Fatalf("transaction writes = %d, want 0", tx.execCalls)
	}

	if tx.committed {
		t.Fatal("transaction must not commit")
	}

	if !tx.rolledBack {
		t.Fatal("transaction was not rolled back")
	}
}

func TestAccessTokenRepositoryCreateRejectsDuplicate(t *testing.T) {
	tx := &accessTokenTestTx{
		roomRows: [][]any{
			{"room-001"},
			{"room-002"},
		},
		failAt: 1,
		execError: &pgconn.PgError{
			Code:           "23505",
			ConstraintName: "access_tokens_token_hash_idx",
		},
	}

	// Simula violação de unicidade no INSERT do token.
	// O teste verifica o rollback e a tradução de erro separadamente.
	db := &accessTokenTestDB{tx: tx}
	repository := newAccessTokenTestRepository(t, db)

	token, _, _ := newAccessTokenTestAggregate(t)

	err := repository.Create(context.Background(), token)
	if err == nil {
		t.Fatal("expected database failure")
	}

	if !errors.Is(err, ErrAccessTokenAlreadyExists) {
		t.Fatalf(
			"error = %v, want ErrAccessTokenAlreadyExists",
			err,
		)
	}

	if !tx.rolledBack {
		t.Fatal("transaction was not rolled back")
	}
}

func TestAccessTokenRepositoryFindByHash(t *testing.T) {
	token, _, createdAt := newAccessTokenTestAggregate(t)

	lastUsedAt := createdAt.Add(time.Hour)
	hash := token.TokenHash()

	db := &accessTokenTestDB{
		rowsData: [][]any{
			{
				token.ID(),
				token.UserID(),
				token.Name(),
				[]byte(hash[:]),
				token.TokenPrefix(),
				token.CreatedByUserID(),
				token.CreatedAt(),
				*token.ExpiresAt(),
				nil,
				lastUsedAt,
				"room-001",
			},
			{
				token.ID(),
				token.UserID(),
				token.Name(),
				[]byte(hash[:]),
				token.TokenPrefix(),
				token.CreatedByUserID(),
				token.CreatedAt(),
				*token.ExpiresAt(),
				nil,
				lastUsedAt,
				"room-002",
			},
		},
	}

	repository := newAccessTokenTestRepository(t, db)

	found, err := repository.FindByHash(context.Background(), hash)
	if err != nil {
		t.Fatalf("FindByHash() error = %v", err)
	}

	if found == nil {
		t.Fatal("expected access token")
	}

	if found.ID() != token.ID() {
		t.Fatalf("ID = %q, want %q", found.ID(), token.ID())
	}

	if found.UserID() != token.UserID() {
		t.Fatalf("UserID = %q, want %q", found.UserID(), token.UserID())
	}

	foundLastUsedAt := found.LastUsedAt()

	if foundLastUsedAt == nil ||
		!foundLastUsedAt.Equal(lastUsedAt) {
		t.Fatal("last_used_at was not restored")
	}

	rooms := found.RoomIDs()
	if len(rooms) != 2 ||
		rooms[0] != "room-001" ||
		rooms[1] != "room-002" {
		t.Fatalf("unexpected restored rooms: %v", rooms)
	}
}

func TestAccessTokenRepositoryFindByUserID(t *testing.T) {
	token, _, createdAt := newAccessTokenTestAggregate(t)
	hash := token.TokenHash()

	db := &accessTokenTestDB{
		rowsData: [][]any{
			{
				token.ID(),
				token.UserID(),
				token.Name(),
				[]byte(hash[:]),
				token.TokenPrefix(),
				token.CreatedByUserID(),
				token.CreatedAt(),
				*token.ExpiresAt(),
				nil,
				nil,
				"room-001",
			},
			{
				token.ID(),
				token.UserID(),
				token.Name(),
				[]byte(hash[:]),
				token.TokenPrefix(),
				token.CreatedByUserID(),
				token.CreatedAt(),
				*token.ExpiresAt(),
				nil,
				nil,
				"room-002",
			},
		},
	}

	repository := newAccessTokenTestRepository(t, db)

	tokens, err := repository.FindByUserID(
		context.Background(),
		"user-001",
	)
	if err != nil {
		t.Fatalf("FindByUserID() error = %v", err)
	}

	if len(tokens) != 1 {
		t.Fatalf("tokens = %d, want 1", len(tokens))
	}

	if tokens[0].ID() != token.ID() {
		t.Fatalf("ID = %q, want %q", tokens[0].ID(), token.ID())
	}

	if db.queryArgs[0] != "user-001" {
		t.Fatalf("query user = %v", db.queryArgs[0])
	}

	if createdAt.IsZero() {
		t.Fatal("invalid test fixture")
	}
}

func TestAccessTokenRepositoryMarkUsed(t *testing.T) {
	db := &accessTokenTestDB{
		commandTag: pgconn.NewCommandTag("UPDATE 1"),
	}

	repository := newAccessTokenTestRepository(t, db)

	now := time.Date(
		2026, time.December, 18,
		13, 0, 0, 0,
		time.UTC,
	)

	err := repository.MarkUsed(
		context.Background(),
		"token-001",
		now,
	)
	if err != nil {
		t.Fatalf("MarkUsed() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if db.lastArgs[0] != "token-001" {
		t.Fatalf("token ID argument = %v", db.lastArgs[0])
	}

	if !db.lastArgs[1].(time.Time).Equal(now) {
		t.Fatal("last_used_at argument was not normalized")
	}
}

func TestAccessTokenRepositoryRevoke(t *testing.T) {
	db := &accessTokenTestDB{
		commandTag: pgconn.NewCommandTag("UPDATE 1"),
	}

	repository := newAccessTokenTestRepository(t, db)

	now := time.Date(
		2026, time.December, 18,
		14, 0, 0, 0,
		time.UTC,
	)

	err := repository.Revoke(
		context.Background(),
		"token-001",
		now,
	)
	if err != nil {
		t.Fatalf("Revoke() error = %v", err)
	}

	if db.execCalls != 1 {
		t.Fatalf("Exec calls = %d, want 1", db.execCalls)
	}

	if db.lastArgs[0] != "token-001" {
		t.Fatalf("token ID argument = %v", db.lastArgs[0])
	}

	if !db.lastArgs[1].(time.Time).Equal(now) {
		t.Fatal("revoked_at argument was not normalized")
	}
}
