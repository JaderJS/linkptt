package websocket

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	terminalports "github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
	coderws "github.com/coder/websocket"
)

const defaultMaxMessageSize int64 = int64(protocol.MaxAudioMessageSize)

type MessageType = terminalports.MessageType

const (
	MessageText   = terminalports.MessageControl
	MessageBinary = terminalports.MessageAudio
)

type DialOptions struct {
	AccessToken string
}

type Message = terminalports.Message

type Client struct {
	conn *coderws.Conn

	writeMu sync.Mutex
	closed  bool
}

// Dial estabelece uma conexão WebSocket com o servidor LinkPTT.
func Dial(
	ctx context.Context,
	endpoint string,
) (*Client, error) {
	return DialWithOptions(
		ctx,
		endpoint,
		DialOptions{},
	)
}

func DialWithOptions(
	ctx context.Context,
	endpoint string,
	options DialOptions,
) (*Client, error) {
	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	endpoint = strings.TrimSpace(endpoint)

	if endpoint == "" {
		return nil, ErrInvalidEndpoint
	}

	headers := make(http.Header)

	accessToken := strings.TrimSpace(options.AccessToken)

	if accessToken != "" {
		if strings.ContainsAny(accessToken, " \t\r\n") {
			return nil, fmt.Errorf(
				"invalid access token: whitespace is not allowed",
			)
		}

		headers.Set(
			"Authorization",
			"Bearer "+accessToken,
		)
	}

	conn, response, err := coderws.Dial(
		ctx,
		endpoint,
		&coderws.DialOptions{
			HTTPHeader: headers,
		},
	)

	if err != nil {
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}

		return nil, fmt.Errorf("%w: %w", ErrDialFailed, err)
	}

	conn.SetReadLimit(defaultMaxMessageSize)

	return &Client{
		conn: conn,
	}, nil
}

// Read recebe uma mensagem do servidor.
func (c *Client) Read(
	ctx context.Context,
) (Message, error) {
	if c == nil || c.conn == nil {
		return Message{}, ErrClientUnavailable
	}

	if ctx == nil {
		return Message{}, ErrInvalidContext
	}

	messageType, payload, err := c.conn.Read(ctx)
	if err != nil {
		return Message{}, err
	}

	var messageTypeResult MessageType

	switch messageType {
	case coderws.MessageText:
		messageTypeResult = MessageText

	case coderws.MessageBinary:
		messageTypeResult = MessageBinary

	default:
		return Message{}, ErrUnsupportedMessageType
	}

	return Message{
		Type:    messageTypeResult,
		Payload: bytes.Clone(payload),
	}, nil
}

// WriteControl envia uma mensagem de controle JSON.
func (c *Client) WriteControl(
	ctx context.Context,
	payload []byte,
) error {
	if _, err := protocol.DecodeControlMessage(payload); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidControlMessage, err)
	}

	return c.write(ctx, coderws.MessageText, payload)
}

// WriteAudio envia um frame de áudio binário.
func (c *Client) WriteAudio(
	ctx context.Context,
	packet []byte,
) error {
	if _, err := protocol.DecodeAudioFrame(packet); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAudioPacket, err)
	}

	return c.write(ctx, coderws.MessageBinary, packet)
}

func (c *Client) write(
	ctx context.Context,
	messageType coderws.MessageType,
	payload []byte,
) error {
	if c == nil || c.conn == nil {
		return ErrClientUnavailable
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.closed {
		return ErrClientUnavailable
	}

	return c.conn.Write(ctx, messageType, payload)
}

// Close encerra normalmente a conexão.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return ErrClientUnavailable
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.closed {
		return nil
	}

	c.closed = true

	return c.conn.Close(
		coderws.StatusNormalClosure,
		"client shutdown",
	)
}

// CloseNow encerra imediatamente a conexão.
func (c *Client) CloseNow() error {
	if c == nil || c.conn == nil {
		return ErrClientUnavailable
	}

	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	if c.closed {
		return nil
	}

	c.closed = true

	return c.conn.CloseNow()
}

func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.conn == nil {
		return ErrClientUnavailable
	}
	if ctx == nil {
		return ErrInvalidContext
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	c.writeMu.Lock()
	closed := c.closed
	c.writeMu.Unlock()

	if closed {
		return ErrClientUnavailable
	}

	if err := c.conn.Ping(ctx); err != nil {
		return fmt.Errorf("websocket ping: %w", err)
	}
	return nil
}

var _ terminalports.Transport = (*Client)(nil)
var _ terminalports.Heartbeater = (*Client)(nil)
