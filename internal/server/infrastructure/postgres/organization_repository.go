package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	ErrInvalidOrganization = errors.New(
		"postgres: invalid organization",
	)

	ErrOrganizationAlreadyExists = errors.New(
		"postgres: organization already exists",
	)

	ErrOrganizationNotFound = errors.New(
		"postgres: organization not found",
	)

	ErrOrganizationTransactionsUnsupported = errors.New(
		"postgres: database does not support transactions",
	)
)

type organizationTransaction interface {
	Exec(
		ctx context.Context,
		sql string,
		arguments ...any,
	) (pgconn.CommandTag, error)

	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

type organizationTransactionBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

type OrganizationRepository struct {
	db      DBTX
	beginTx func(context.Context) (organizationTransaction, error)
}

var _ application.OrganizationRepository = (*OrganizationRepository)(nil)

func NewOrganizationRepository(
	db DBTX,
) (*OrganizationRepository, error) {
	if db == nil {
		return nil, ErrNilDatabase
	}

	beginner, ok := db.(organizationTransactionBeginner)
	if !ok {
		return nil, ErrOrganizationTransactionsUnsupported
	}

	return &OrganizationRepository{
		db: db,
		beginTx: func(
			ctx context.Context,
		) (organizationTransaction, error) {
			return beginner.Begin(ctx)
		},
	}, nil
}

func validateOrganization(
	organization *domain.Organization,
) ([]domain.OrganizationMember, error) {
	if organization == nil {
		return nil, ErrInvalidOrganization
	}

	if strings.TrimSpace(organization.ID()) == "" ||
		strings.TrimSpace(organization.Name()) == "" ||
		strings.TrimSpace(organization.OwnerUserID()) == "" ||
		organization.CreatedAt().IsZero() {
		return nil, ErrInvalidOrganization
	}

	switch organization.Status() {
	case domain.OrganizationStatusActive,
		domain.OrganizationStatusSuspended:
	default:
		return nil, ErrInvalidOrganization
	}

	members := organization.Members()
	ownerCount := 0

	for _, member := range members {
		if strings.TrimSpace(member.UserID) == "" ||
			member.JoinedAt.IsZero() {
			return nil, ErrInvalidOrganization
		}

		switch member.Role {
		case domain.OrganizationRoleOwner,
			domain.OrganizationRoleAdmin,
			domain.OrganizationRoleOperator,
			domain.OrganizationRoleViewer:
		default:
			return nil, ErrInvalidOrganization
		}

		switch member.Status {
		case domain.OrganizationMemberStatusActive,
			domain.OrganizationMemberStatusSuspended:
		default:
			return nil, ErrInvalidOrganization
		}

		if member.Role == domain.OrganizationRoleOwner {
			ownerCount++

			if member.UserID != organization.OwnerUserID() ||
				member.Status != domain.OrganizationMemberStatusActive {
				return nil, ErrInvalidOrganization
			}
		}
	}

	if ownerCount != 1 {
		return nil, ErrInvalidOrganization
	}

	return members, nil
}

func organizationWriteError(
	err error,
	organizationID string,
) error {
	var pgErr *pgconn.PgError

	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		if pgErr.ConstraintName == "organizations_pkey" {
			return fmt.Errorf(
				"%w: %s",
				ErrOrganizationAlreadyExists,
				organizationID,
			)
		}

		return fmt.Errorf(
			"%w: constraint %s",
			ErrInvalidOrganization,
			pgErr.ConstraintName,
		)
	}

	return err
}

func rollbackOrganizationTransaction(
	tx organizationTransaction,
) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	_ = tx.Rollback(ctx)
}

func insertOrganizationMembers(
	ctx context.Context,
	tx organizationTransaction,
	organizationID string,
	members []domain.OrganizationMember,
) error {
	for _, member := range members {
		_, err := tx.Exec(
			ctx,
			`
            INSERT INTO organization_members (
                organization_id,
                user_id,
                role,
                status,
                joined_at
            )
            VALUES ($1, $2, $3, $4, $5)
            `,
			organizationID,
			member.UserID,
			string(member.Role),
			string(member.Status),
			member.JoinedAt,
		)
		if err != nil {
			return fmt.Errorf(
				"postgres: insert organization member %q: %w",
				member.UserID,
				err,
			)
		}
	}

	return nil
}

func (r *OrganizationRepository) Create(
	ctx context.Context,
	organization *domain.Organization,
) error {
	if r == nil || r.db == nil || r.beginTx == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	members, err := validateOrganization(organization)
	if err != nil {
		return err
	}

	tx, err := r.beginTx(ctx)
	if err != nil {
		return fmt.Errorf(
			"postgres: begin organization creation: %w",
			err,
		)
	}

	committed := false
	defer func() {
		if !committed {
			rollbackOrganizationTransaction(tx)
		}
	}()

	_, err = tx.Exec(
		ctx,
		`
        INSERT INTO organizations (
            id,
            name,
            status,
            created_at
        )
        VALUES ($1, $2, $3, $4)
        `,
		organization.ID(),
		organization.Name(),
		string(organization.Status()),
		organization.CreatedAt(),
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: create organization: %w",
			organizationWriteError(err, organization.ID()),
		)
	}

	if err := insertOrganizationMembers(
		ctx,
		tx,
		organization.ID(),
		members,
	); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf(
			"postgres: commit organization creation: %w",
			err,
		)
	}

	committed = true

	return nil
}

func (r *OrganizationRepository) FindByID(
	ctx context.Context,
	organizationID string,
) (*domain.Organization, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	organizationID = strings.TrimSpace(organizationID)

	if organizationID == "" {
		return nil, ErrInvalidOrganization
	}

	rows, err := r.db.Query(
		ctx,
		`
        SELECT
            o.id,
            o.name,
            o.status,
            o.created_at,
            m.user_id,
            m.role,
            m.status,
            m.joined_at
        FROM organizations o
        LEFT JOIN organization_members m
            ON m.organization_id = o.id
        WHERE o.id = $1
        ORDER BY m.user_id
        `,
		organizationID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"postgres: query organization %q: %w",
			organizationID,
			err,
		)
	}
	defer rows.Close()

	var (
		found     bool
		id        string
		name      string
		status    string
		createdAt time.Time
		members   []domain.OrganizationMember
	)

	for rows.Next() {
		var (
			memberUserID sql.NullString
			memberRole   sql.NullString
			memberStatus sql.NullString
			memberJoined sql.NullTime
		)

		if err := rows.Scan(
			&id,
			&name,
			&status,
			&createdAt,
			&memberUserID,
			&memberRole,
			&memberStatus,
			&memberJoined,
		); err != nil {
			return nil, fmt.Errorf(
				"postgres: scan organization: %w",
				err,
			)
		}

		found = true

		// LEFT JOIN: uma organização sem membros é inválida.
		if !memberUserID.Valid &&
			!memberRole.Valid &&
			!memberStatus.Valid &&
			!memberJoined.Valid {
			continue
		}

		if !memberUserID.Valid ||
			!memberRole.Valid ||
			!memberStatus.Valid ||
			!memberJoined.Valid {
			return nil, ErrInvalidOrganization
		}

		members = append(members, domain.OrganizationMember{
			UserID:   memberUserID.String,
			Role:     domain.OrganizationRole(memberRole.String),
			Status:   domain.OrganizationMemberStatus(memberStatus.String),
			JoinedAt: memberJoined.Time,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(
			"postgres: iterate organization members: %w",
			err,
		)
	}

	if !found {
		return nil, nil
	}

	var ownerUserID string
	ownerCount := 0

	for _, member := range members {
		if member.Role == domain.OrganizationRoleOwner {
			ownerUserID = member.UserID
			ownerCount++
		}
	}

	if ownerCount != 1 {
		return nil, ErrInvalidOrganization
	}

	organization, err := domain.RestoreOrganization(
		id,
		name,
		ownerUserID,
		domain.OrganizationStatus(status),
		createdAt,
		members,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"postgres: restore organization %q: %w",
			organizationID,
			err,
		)
	}

	return organization, nil
}

func (r *OrganizationRepository) Update(
	ctx context.Context,
	organization *domain.Organization,
) error {
	if r == nil || r.db == nil || r.beginTx == nil {
		return ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return err
	}

	members, err := validateOrganization(organization)
	if err != nil {
		return err
	}

	tx, err := r.beginTx(ctx)
	if err != nil {
		return fmt.Errorf(
			"postgres: begin organization update: %w",
			err,
		)
	}

	committed := false
	defer func() {
		if !committed {
			rollbackOrganizationTransaction(tx)
		}
	}()

	tag, err := tx.Exec(
		ctx,
		`
        UPDATE organizations
        SET
            name = $2,
            status = $3
        WHERE id = $1
        `,
		organization.ID(),
		organization.Name(),
		string(organization.Status()),
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: update organization %q: %w",
			organization.ID(),
			err,
		)
	}

	if tag.RowsAffected() == 0 {
		return fmt.Errorf(
			"%w: %s",
			ErrOrganizationNotFound,
			organization.ID(),
		)
	}

	_, err = tx.Exec(
		ctx,
		`
        DELETE FROM organization_members
        WHERE organization_id = $1
        `,
		organization.ID(),
	)
	if err != nil {
		return fmt.Errorf(
			"postgres: replace organization members: %w",
			err,
		)
	}

	if err := insertOrganizationMembers(
		ctx,
		tx,
		organization.ID(),
		members,
	); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf(
			"postgres: commit organization update: %w",
			err,
		)
	}

	committed = true

	return nil
}

func (r *OrganizationRepository) FindByUserID(
	ctx context.Context,
	userID string,
) ([]*domain.Organization, error) {
	if r == nil || r.db == nil {
		return nil, ErrNilDatabase
	}

	if err := validateRoomRepositoryContext(ctx); err != nil {
		return nil, err
	}

	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, ErrInvalidOrganization
	}

	rows, err := r.db.Query(
		ctx,
		`
        SELECT o.id
        FROM organizations o
        INNER JOIN organization_members m
            ON m.organization_id = o.id
        WHERE m.user_id = $1
          AND m.status = 'active'
        ORDER BY o.created_at DESC, o.id
        `,
		userID,
	)
	if err != nil {
		return nil, fmt.Errorf(
			"postgres: list organizations for user %q: %w",
			userID,
			err,
		)
	}

	var organizationIDs []string

	for rows.Next() {
		if err := ctx.Err(); err != nil {
			rows.Close()
			return nil, err
		}

		var organizationID string

		if err := rows.Scan(&organizationID); err != nil {
			rows.Close()
			return nil, fmt.Errorf(
				"postgres: scan organization ID: %w",
				err,
			)
		}

		organizationIDs = append(organizationIDs, organizationID)
	}

	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf(
			"postgres: iterate organization IDs: %w",
			err,
		)
	}

	rows.Close()

	organizations := make(
		[]*domain.Organization,
		0,
		len(organizationIDs),
	)

	for _, organizationID := range organizationIDs {
		organization, err := r.FindByID(ctx, organizationID)
		if err != nil {
			return nil, err
		}

		if organization != nil {
			organizations = append(organizations, organization)
		}
	}

	return organizations, nil
}
