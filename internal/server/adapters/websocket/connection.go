package websocket

import (
	"bytes"
	"context"
	"sync"
	"time"

	coderws "github.com/coder/websocket"
)

const outboundBufferSize = 16
const writerMessageTimeout = 5 * time.Second

type Message struct {
	Type    coderws.MessageType
	Payload []byte
}

type Connection struct {
	conn *coderws.Conn

	outbound chan Message

	mu             sync.Mutex
	outboundClosed bool
}

func newConnection(conn *coderws.Conn) *Connection {
	return &Connection{
		conn:     conn,
		outbound: make(chan Message, outboundBufferSize),
	}
}

func (c *Connection) Read(
	ctx context.Context,
) (Message, error) {
	if c == nil || c.conn == nil {
		return Message{}, ErrConnectionUnavailable
	}

	if ctx == nil {
		return Message{}, ErrInvalidContext
	}

	messageType, payload, err := c.conn.Read(ctx)
	if err != nil {
		return Message{}, err
	}

	if messageType != coderws.MessageText &&
		messageType != coderws.MessageBinary {
		return Message{}, ErrUnsupportedMessageType
	}

	return Message{
		Type:    messageType,
		Payload: payload,
	}, nil
}

// Write enqueues a message for the connection writer.
//
// It never waits for network I/O. If the queue is full,
// the caller receives ErrOutboundQueueFull.
func (c *Connection) Write(
	ctx context.Context,
	message Message,
) error {
	if c == nil || c.outbound == nil {
		return ErrConnectionUnavailable
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if message.Type != coderws.MessageText &&
		message.Type != coderws.MessageBinary {
		return ErrUnsupportedMessageType
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	outboundMessage := Message{
		Type:    message.Type,
		Payload: bytes.Clone(message.Payload),
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.outboundClosed {
		return ErrConnectionUnavailable
	}

	select {
	case c.outbound <- outboundMessage:
		return nil

	default:
		return ErrOutboundQueueFull
	}
}

// writePump is the only goroutine allowed to write
// directly to the underlying WebSocket connection.
func (c *Connection) writePump(ctx context.Context) error {
	if c == nil || c.conn == nil {
		return ErrConnectionUnavailable
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	for message := range c.outbound {
		writeCtx, cancel := context.WithTimeout(
			ctx,
			writerMessageTimeout,
		)

		err := c.conn.Write(
			writeCtx,
			message.Type,
			message.Payload,
		)

		// O contexto só é cancelado depois que a escrita termina.
		cancel()

		if err != nil {
			_ = c.conn.Close(
				coderws.StatusInternalError,
				"outbound write failed",
			)

			return err
		}
	}

	return nil
}
func (c *Connection) closeOutbound() {
	if c == nil {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.outboundClosed {
		return
	}

	c.outboundClosed = true
	close(c.outbound)
}

func (c *Connection) Close(
	code coderws.StatusCode,
	reason string,
) error {
	if c == nil || c.conn == nil {
		return ErrConnectionUnavailable
	}

	c.closeOutbound()

	return c.conn.Close(code, reason)
}
