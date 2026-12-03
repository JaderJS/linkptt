package postgres

import (
	"context"
	"errors"
	"testing"
)

func TestOpenPoolRejectsNilContext(t *testing.T) {
	_, err := OpenPool(nil, PoolConfig{
		URL: "postgres://localhost/linkptt",
	})

	if !errors.Is(err, ErrInvalidDatabaseContext) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOpenPoolRejectsMissingURL(t *testing.T) {
	_, err := OpenPool(
		context.Background(),
		PoolConfig{},
	)

	if !errors.Is(err, ErrMissingDatabaseURL) {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestOpenPoolRejectsInvalidLimits(t *testing.T) {
	tests := []struct {
		name   string
		config PoolConfig
	}{
		{
			name: "negative maximum",
			config: PoolConfig{
				URL:      "postgres://localhost/linkptt",
				MaxConns: -1,
			},
		},
		{
			name: "negative minimum",
			config: PoolConfig{
				URL:      "postgres://localhost/linkptt",
				MinConns: -1,
			},
		},
		{
			name: "minimum greater than maximum",
			config: PoolConfig{
				URL:      "postgres://localhost/linkptt",
				MinConns: 10,
				MaxConns: 5,
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := OpenPool(
				context.Background(),
				test.config,
			)

			if !errors.Is(err, ErrInvalidPoolConfig) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestOpenPoolRejectsInvalidURL(t *testing.T) {
	_, err := OpenPool(
		context.Background(),
		PoolConfig{
			URL: "://invalid",
		},
	)

	if err == nil {
		t.Fatal("expected invalid URL error")
	}
}
