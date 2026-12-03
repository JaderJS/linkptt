package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultPingTimeout = 5 * time.Second

var (
	ErrMissingDatabaseURL = errors.New(
		"database URL is required",
	)

	ErrInvalidPoolConfig = errors.New(
		"invalid PostgreSQL pool configuration",
	)

	ErrInvalidDatabaseContext = errors.New(
		"database context is required",
	)
)

type PoolConfig struct {
	URL string

	MaxConns int32
	MinConns int32

	PingTimeout time.Duration
}

// OpenPool cria um pool PostgreSQL e verifica a conectividade.
func OpenPool(
	ctx context.Context,
	config PoolConfig,
) (*pgxpool.Pool, error) {
	if ctx == nil {
		return nil, ErrInvalidDatabaseContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if strings.TrimSpace(config.URL) == "" {
		return nil, ErrMissingDatabaseURL
	}

	if config.MaxConns < 0 || config.MinConns < 0 {
		return nil, ErrInvalidPoolConfig
	}

	poolConfig, err := pgxpool.ParseConfig(config.URL)
	if err != nil {
		return nil, fmt.Errorf(
			"parse PostgreSQL configuration: %w",
			err,
		)
	}

	if config.MaxConns > 0 {
		poolConfig.MaxConns = config.MaxConns
	}

	if config.MinConns > 0 {
		poolConfig.MinConns = config.MinConns
	}

	if poolConfig.MinConns > poolConfig.MaxConns {
		return nil, ErrInvalidPoolConfig
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf(
			"create PostgreSQL connection pool: %w",
			err,
		)
	}

	pingTimeout := config.PingTimeout
	if pingTimeout <= 0 {
		pingTimeout = defaultPingTimeout
	}

	pingCtx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()

	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()

		return nil, fmt.Errorf(
			"verify PostgreSQL connection: %w",
			err,
		)
	}

	return pool, nil
}
