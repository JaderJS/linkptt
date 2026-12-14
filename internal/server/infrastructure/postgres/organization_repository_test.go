package postgres

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type organizationTestTx struct {
	pgx.Tx

	calls      int
	failAt     int
	committed  bool
	rolledBack bool
}

func (tx *organizationTestTx) Exec(
	_ context.Context,
	_ string,
	_ ...any,
) (pgconn.CommandTag, error) {
	tx.calls++

	if tx.failAt > 0 && tx.calls == tx.failAt {
		return pgconn.CommandTag{}, errors.New("simulated database failure")
	}

	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (tx *organizationTestTx) Commit(context.Context) error {
	tx.committed = true
	return nil
}

func (tx *organizationTestTx) Rollback(context.Context) error {
	tx.rolledBack = true
	return nil
}

type organizationTestDB struct {
	tx       *organizationTestTx
	rowsData [][]any
}

func (db *organizationTestDB) Begin(
	context.Context,
) (pgx.Tx, error) {
	return db.tx, nil
}

func (db *organizationTestDB) Exec(
	context.Context,
	string,
	...any,
) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, errors.New("unexpected DB Exec")
}

func (db *organizationTestDB) QueryRow(
	context.Context,
	string,
	...any,
) pgx.Row {
	return fakeTransmissionRecordingRow{}
}

func (db *organizationTestDB) Query(
	context.Context,
	string,
	...any,
) (pgx.Rows, error) {
	return &organizationTestRows{
		data: db.rowsData,
	}, nil
}

type organizationTestRows struct {
	pgx.Rows

	data    [][]any
	index   int
	current []any
}

func (r *organizationTestRows) Close() {}

func (r *organizationTestRows) Err() error {
	return nil
}

func (r *organizationTestRows) CommandTag() pgconn.CommandTag {
	return pgconn.NewCommandTag("SELECT")
}

func (r *organizationTestRows) FieldDescriptions() []pgconn.FieldDescription {
	return nil
}

func (r *organizationTestRows) Next() bool {
	if r.index >= len(r.data) {
		return false
	}

	r.current = r.data[r.index]
	r.index++

	return true
}

func (r *organizationTestRows) Scan(dest ...any) error {
	return assignRecordingValues(dest, r.current)
}

func (r *organizationTestRows) Values() ([]any, error) {
	return r.current, nil
}

func (r *organizationTestRows) RawValues() [][]byte {
	return nil
}

func (r *organizationTestRows) Conn() *pgx.Conn {
	return nil
}

func newOrganizationTestAggregate(
	t *testing.T,
) *domain.Organization {
	t.Helper()

	createdAt := time.Date(
		2026, 12, 14, 12, 0, 0, 0, time.UTC,
	)

	organization, err := domain.NewOrganization(
		"organization-001",
		"Fieldlink Norte",
		"user-owner",
		createdAt,
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := organization.AddMember(
		"user-operator",
		domain.OrganizationRoleOperator,
		createdAt.Add(time.Hour),
	); err != nil {
		t.Fatal(err)
	}

	return organization
}

func TestOrganizationRepositoryCreateIsTransactional(t *testing.T) {
	tx := &organizationTestTx{}
	db := &organizationTestDB{tx: tx}

	repository, err := NewOrganizationRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	organization := newOrganizationTestAggregate(t)

	if err := repository.Create(
		context.Background(),
		organization,
	); err != nil {
		t.Fatal(err)
	}

	// Uma inserção da organização e duas dos membros.
	if tx.calls != 3 {
		t.Fatalf("transaction operations = %d, want 3", tx.calls)
	}

	if !tx.committed {
		t.Fatal("transaction was not committed")
	}

	if tx.rolledBack {
		t.Fatal("transaction unexpectedly rolled back")
	}
}

func TestOrganizationRepositoryCreateRollsBackOnMemberFailure(t *testing.T) {
	tx := &organizationTestTx{
		failAt: 2,
	}

	db := &organizationTestDB{tx: tx}

	repository, err := NewOrganizationRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	organization := newOrganizationTestAggregate(t)

	err = repository.Create(
		context.Background(),
		organization,
	)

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

func TestOrganizationRepositoryFindByIDRebuildsAggregate(t *testing.T) {
	createdAt := time.Date(
		2026, 12, 14, 12, 0, 0, 0, time.UTC,
	)

	adminJoinedAt := createdAt.Add(time.Hour)

	db := &organizationTestDB{
		rowsData: [][]any{
			{
				"organization-001",
				"Fieldlink Norte",
				"active",
				createdAt,
				"user-admin",
				"admin",
				"active",
				adminJoinedAt,
			},
			{
				"organization-001",
				"Fieldlink Norte",
				"active",
				createdAt,
				"user-owner",
				"owner",
				"active",
				createdAt,
			},
		},
	}

	repository, err := NewOrganizationRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	organization, err := repository.FindByID(
		context.Background(),
		"organization-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if organization.OwnerUserID() != "user-owner" {
		t.Fatalf("owner = %s, want user-owner", organization.OwnerUserID())
	}

	if len(organization.Members()) != 2 {
		t.Fatalf("members = %d, want 2", len(organization.Members()))
	}

	admin, exists := organization.Member("user-admin")
	if !exists {
		t.Fatal("admin was not restored")
	}

	if admin.Role != domain.OrganizationRoleAdmin {
		t.Fatalf("admin role = %s", admin.Role)
	}

	if !admin.JoinedAt.Equal(adminJoinedAt) {
		t.Fatal("member joined_at was not preserved")
	}
}

func TestOrganizationRepositoryFindByIDReturnsNotFound(t *testing.T) {
	db := &organizationTestDB{}

	repository, err := NewOrganizationRepository(db)
	if err != nil {
		t.Fatal(err)
	}

	_, err = repository.FindByID(
		context.Background(),
		"missing-organization",
	)

	if !errors.Is(err, ErrOrganizationNotFound) {
		t.Fatalf("error = %v, want ErrOrganizationNotFound", err)
	}
}
