package websocket

import (
	"context"
	"errors"
	"testing"

	coderws "github.com/coder/websocket"
)

func TestConnectionWriteRejectsFullOutboundQueue(t *testing.T) {
	connection := &Connection{
		outbound: make(chan Message, 1),
	}

	ctx := context.Background()

	first := Message{
		Type:    coderws.MessageBinary,
		Payload: []byte{0x01, 0x02},
	}

	if err := connection.Write(ctx, first); err != nil {
		t.Fatalf("first Write() error = %v", err)
	}

	second := Message{
		Type:    coderws.MessageBinary,
		Payload: []byte{0x03, 0x04},
	}

	err := connection.Write(ctx, second)

	if !errors.Is(err, ErrOutboundQueueFull) {
		t.Fatalf(
			"expected ErrOutboundQueueFull, got %v",
			err,
		)
	}
}

func TestConnectionWriteRejectsClosedQueue(t *testing.T) {
	connection := &Connection{
		outbound: make(chan Message, 1),
	}

	connection.closeOutbound()

	err := connection.Write(
		context.Background(),
		Message{
			Type:    coderws.MessageText,
			Payload: []byte("test"),
		},
	)

	if !errors.Is(err, ErrConnectionUnavailable) {
		t.Fatalf(
			"expected ErrConnectionUnavailable, got %v",
			err,
		)
	}
}

func TestConnectionWriteRejectsInvalidMessageType(t *testing.T) {
	connection := &Connection{
		outbound: make(chan Message, 1),
	}

	err := connection.Write(
		context.Background(),
		Message{
			Type: 99,
		},
	)

	if !errors.Is(err, ErrUnsupportedMessageType) {
		t.Fatalf(
			"expected ErrUnsupportedMessageType, got %v",
			err,
		)
	}
}

func TestConnectionWriteCopiesPayload(t *testing.T) {
	connection := &Connection{
		outbound: make(chan Message, 1),
	}

	payload := []byte{0x01, 0x02}

	err := connection.Write(
		context.Background(),
		Message{
			Type:    coderws.MessageBinary,
			Payload: payload,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	payload[0] = 0xFF

	got := <-connection.outbound

	if got.Payload[0] != 0x01 {
		t.Fatal("queued payload should not reference caller buffer")
	}
}
