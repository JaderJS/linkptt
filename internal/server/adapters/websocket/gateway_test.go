package websocket

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"
)

func TestGatewayUpgradesAndHandlesConnection(t *testing.T) {
	handler := SessionHandlerFunc(
		func(
			ctx context.Context,
			connection *Connection,
		) error {
			message, err := connection.Read(ctx)
			if err != nil {
				return err
			}

			return connection.Write(ctx, message)
		},
	)

	gateway, err := NewGateway(
		context.Background(),
		handler,
		GatewayOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(gateway)
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(
		server.URL,
		"http",
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	client, _, err := coderws.Dial(ctx, wsURL, nil)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer client.CloseNow()

	wantPayload := []byte("linkptt-test")

	if err := client.Write(
		ctx,
		coderws.MessageText,
		wantPayload,
	); err != nil {
		t.Fatalf("Write() error = %v", err)
	}

	messageType, payload, err := client.Read(ctx)
	if err != nil {
		t.Fatalf("Read() error = %v", err)
	}

	if messageType != coderws.MessageText {
		t.Fatalf(
			"message type = %v, want %v",
			messageType,
			coderws.MessageText,
		)
	}

	if string(payload) != string(wantPayload) {
		t.Fatalf(
			"payload = %q, want %q",
			payload,
			wantPayload,
		)
	}

	// The test handler finishes after echoing one message.
	// The gateway should close the session normally.
	_, _, err = client.Read(ctx)

	var closeErr coderws.CloseError
	if !errors.As(err, &closeErr) {
		t.Fatalf(
			"expected WebSocket close error, got %v",
			err,
		)
	}

	if closeErr.Code != coderws.StatusNormalClosure {
		t.Fatalf(
			"close code = %v, want %v",
			closeErr.Code,
			coderws.StatusNormalClosure,
		)
	}
}

func TestNewGatewayRejectsMissingDependencies(t *testing.T) {
	handler := SessionHandlerFunc(
		func(context.Context, *Connection) error {
			return nil
		},
	)

	tests := []struct {
		name    string
		ctx     context.Context
		handler SessionHandler
		wantErr error
	}{
		{
			name:    "nil context",
			ctx:     nil,
			handler: handler,
			wantErr: ErrInvalidContext,
		},
		{
			name:    "missing handler",
			ctx:     context.Background(),
			handler: nil,
			wantErr: ErrMissingSessionHandler,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := NewGateway(
				tt.ctx,
				tt.handler,
				GatewayOptions{},
			)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"error = %v, want %v",
					err,
					tt.wantErr,
				)
			}
		})
	}
}

func TestNewGatewayRejectsInvalidMessageLimit(t *testing.T) {
	handler := SessionHandlerFunc(
		func(context.Context, *Connection) error {
			return nil
		},
	)

	_, err := NewGateway(
		context.Background(),
		handler,
		GatewayOptions{
			MaxMessageSize: -1,
		},
	)

	if !errors.Is(err, ErrInvalidMessageLimit) {
		t.Fatalf(
			"expected ErrInvalidMessageLimit, got %v",
			err,
		)
	}
}

func TestNewGatewayRejectsEmptyOriginPattern(t *testing.T) {
	handler := SessionHandlerFunc(
		func(context.Context, *Connection) error {
			return nil
		},
	)

	_, err := NewGateway(
		context.Background(),
		handler,
		GatewayOptions{
			OriginPatterns: []string{"example.com", "   "},
		},
	)

	if !errors.Is(err, ErrInvalidOriginPattern) {
		t.Fatalf(
			"expected ErrInvalidOriginPattern, got %v",
			err,
		)
	}
}
