package websocket

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/pkg/protocol"
	coderws "github.com/coder/websocket"
)

const DefaultMaxMessageSize int64 = int64(protocol.MaxAudioMessageSize)
const writerShutdownTimeout = 5 * time.Second

type SessionHandler interface {
	Serve(ctx context.Context, connection *Connection) error
}

type SessionHandlerFunc func(
	ctx context.Context,
	connection *Connection,
) error

func (f SessionHandlerFunc) Serve(
	ctx context.Context,
	connection *Connection,
) error {
	return f(ctx, connection)
}

type GatewayOptions struct {
	OriginPatterns []string
	MaxMessageSize int64
}

type Gateway struct {
	ctx            context.Context
	handler        SessionHandler
	acceptOptions  coderws.AcceptOptions
	maxMessageSize int64
}

func NewGateway(
	ctx context.Context,
	handler SessionHandler,
	options GatewayOptions,
) (*Gateway, error) {
	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if handler == nil {
		return nil, ErrMissingSessionHandler
	}

	maxMessageSize := options.MaxMessageSize

	if maxMessageSize == 0 {
		maxMessageSize = DefaultMaxMessageSize
	}

	if maxMessageSize < 1 {
		return nil, ErrInvalidMessageLimit
	}

	originPatterns := make([]string, 0, len(options.OriginPatterns))

	for _, pattern := range options.OriginPatterns {
		pattern = strings.TrimSpace(pattern)

		if pattern == "" {
			return nil, ErrInvalidOriginPattern
		}

		originPatterns = append(originPatterns, pattern)
	}

	return &Gateway{
		ctx:     ctx,
		handler: handler,
		acceptOptions: coderws.AcceptOptions{
			OriginPatterns: originPatterns,
		},
		maxMessageSize: maxMessageSize,
	}, nil
}

func (g *Gateway) ServeHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	if g == nil || g.handler == nil {
		http.Error(
			w,
			"WebSocket gateway unavailable",
			http.StatusInternalServerError,
		)
		return
	}

	conn, err := coderws.Accept(
		w,
		r,
		&g.acceptOptions,
	)
	if err != nil {
		return
	}

	defer conn.CloseNow()

	conn.SetReadLimit(g.maxMessageSize)

	sessionCtx, cancelSession := context.WithCancel(r.Context())

	stopGatewayCancellation := context.AfterFunc(
		g.ctx,
		cancelSession,
	)

	defer stopGatewayCancellation()
	defer cancelSession()

	connection := newConnection(conn)

	writerCtx, cancelWriter := context.WithCancel(g.ctx)

	writerDone := make(chan error, 1)

	go func() {
		writerDone <- connection.writePump(writerCtx)
	}()

	handlerErr := g.handler.Serve(
		sessionCtx,
		connection,
	)

	cancelSession()
	connection.closeOutbound()

	shutdownTimer := time.NewTimer(writerShutdownTimeout)
	defer shutdownTimer.Stop()

	var writerErr error

	select {
	case writerErr = <-writerDone:
		// A fila foi drenada normalmente.

	case <-shutdownTimer.C:
		// A escrita demorou demais para encerrar.
		cancelWriter()
		_ = conn.CloseNow()

		writerErr = <-writerDone
	}

	cancelWriter()

	if handlerErr != nil {
		_ = conn.Close(
			coderws.StatusInternalError,
			"session handler failed",
		)
		return
	}

	if writerErr != nil &&
		!errors.Is(writerErr, context.Canceled) &&
		!errors.Is(writerErr, context.DeadlineExceeded) {
		_ = conn.Close(
			coderws.StatusInternalError,
			"session writer failed",
		)
		return
	}

	_ = conn.Close(
		coderws.StatusNormalClosure,
		"",
	)
}
