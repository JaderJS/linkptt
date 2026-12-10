package application

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

const (
	controlEventBufferSize = 64
	audioFrameBufferSize   = 32
)

type controlResponse struct {
	message protocol.ControlMessage
	err     error
}

type Session struct {
	transport ports.Transport
	options   SessionOptions

	ctx    context.Context
	cancel context.CancelFunc

	sequence atomic.Uint64

	mu           sync.Mutex
	pending      map[string]chan controlResponse
	terminalErr  error
	heartbeatErr error
	closing      bool

	events      chan protocol.ControlMessage
	audioFrames chan protocol.AudioFrame
	done        chan struct{}

	heartbeatWG        sync.WaitGroup
	transportCloseOnce sync.Once
	closeErr           error
}

func NewSession(transport ports.Transport) (*Session, error) {
	return NewSessionWithOptions(transport, SessionOptions{})
}

func NewSessionWithOptions(transport ports.Transport, options SessionOptions) (*Session, error) {
	if transport == nil {
		return nil, ErrMissingTransport
	}

	options, err := normalizeSessionOptions(options)
	if err != nil {
		return nil, err
	}

	ctx, cancel := context.WithCancel(context.Background())
	session := &Session{
		transport:   transport,
		options:     options,
		ctx:         ctx,
		cancel:      cancel,
		pending:     make(map[string]chan controlResponse),
		events:      make(chan protocol.ControlMessage, controlEventBufferSize),
		audioFrames: make(chan protocol.AudioFrame, audioFrameBufferSize),
		done:        make(chan struct{}),
	}

	heartbeater, supportHeartbeat := transport.(ports.Heartbeater)
	if supportHeartbeat {
		session.heartbeatWG.Add(1)
	}

	go session.readLoop()

	if supportHeartbeat {
		go session.heartbeatLoop(heartbeater)
	}
	return session, nil
}

// Events retorna os eventos assíncronos recebidos do servidor.
func (s *Session) Events() <-chan protocol.ControlMessage {
	return s.events
}

// AudioFrames retorna os frames recebidos de outros participantes.
func (s *Session) AudioFrames() <-chan protocol.AudioFrame {
	return s.audioFrames
}

// Done sinaliza o encerramento da sessão.
func (s *Session) Done() <-chan struct{} {
	return s.done
}

// Err retorna o erro que encerrou a sessão, se houver.
func (s *Session) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.terminalErr
}

func (s *Session) heartbeatLoop(
	heartbeater ports.Heartbeater,
) {
	defer s.heartbeatWG.Done()

	ticker := time.NewTicker(s.options.HeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-s.ctx.Done():
			return

		case <-ticker.C:
			pingCtx, cancel := context.WithTimeout(
				s.ctx,
				s.options.HeartbeatTimeout,
			)

			err := heartbeater.Ping(pingCtx)

			cancel()

			if err == nil {
				continue
			}

			s.mu.Lock()

			// Um encerramento solicitado pelo usuário não deve
			// ser interpretado como falha de heartbeat.
			if s.closing || s.ctx.Err() != nil {
				s.mu.Unlock()
				return
			}

			if s.heartbeatErr == nil {
				s.heartbeatErr = fmt.Errorf(
					"%w: %w",
					ErrHeartbeatFailed,
					err,
				)
			}

			s.mu.Unlock()

			s.cancel()
			_ = s.closeTransport()

			return
		}
	}
}

// Request envia uma mensagem de controle e aguarda uma resposta correlacionada.
func (s *Session) Request(
	ctx context.Context,
	messageType protocol.ControlMessageType,
	payload any,
	expectedResponses ...protocol.ControlMessageType,
) (protocol.ControlMessage, error) {
	if s == nil {
		return protocol.ControlMessage{}, ErrSessionClosed
	}

	if ctx == nil {
		return protocol.ControlMessage{}, ErrInvalidContext
	}

	if len(expectedResponses) == 0 {
		return protocol.ControlMessage{}, ErrUnexpectedResponse
	}

	if err := ctx.Err(); err != nil {
		return protocol.ControlMessage{}, err
	}

	requestID := fmt.Sprintf(
		"terminal-%d",
		s.sequence.Add(1),
	)

	message, err := protocol.NewControlMessage(
		messageType,
		requestID,
		payload,
	)
	if err != nil {
		return protocol.ControlMessage{}, err
	}

	encoded, err := protocol.EncodeControlMessage(message)
	if err != nil {
		return protocol.ControlMessage{}, err
	}

	waiter := make(chan controlResponse, 1)

	s.mu.Lock()

	select {
	case <-s.done:
		s.mu.Unlock()
		return protocol.ControlMessage{}, ErrSessionClosed
	default:
	}

	s.pending[requestID] = waiter

	s.mu.Unlock()

	if err := s.transport.WriteControl(ctx, encoded); err != nil {
		s.removePending(requestID, waiter)

		return protocol.ControlMessage{}, err
	}

	select {
	case response := <-waiter:
		if response.err != nil {
			return protocol.ControlMessage{}, response.err
		}

		if response.message.Type == protocol.ControlTypeError {
			var remoteError protocol.ErrorPayload

			if err := response.message.DecodePayload(&remoteError); err != nil {
				return protocol.ControlMessage{}, err
			}

			return protocol.ControlMessage{}, &RemoteError{
				Code:      remoteError.Code,
				Message:   remoteError.Message,
				Retryable: remoteError.Retryable,
			}
		}

		for _, expected := range expectedResponses {
			if response.message.Type == expected {
				return response.message, nil
			}
		}

		return protocol.ControlMessage{}, fmt.Errorf(
			"%w: received %s",
			ErrUnexpectedResponse,
			response.message.Type,
		)

	case <-ctx.Done():
		s.removePending(requestID, waiter)

		return protocol.ControlMessage{}, ctx.Err()

	case <-s.done:
		select {
		case response := <-waiter:
			if response.err != nil {
				return protocol.ControlMessage{}, response.err
			}

			return response.message, nil

		default:
			return protocol.ControlMessage{}, ErrSessionClosed
		}
	}
}

// SendAudio transmite um frame binário.
func (s *Session) SendAudio(
	ctx context.Context,
	packet []byte,
) error {
	if s == nil {
		return ErrSessionClosed
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if _, err := protocol.DecodeAudioFrame(packet); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidAudioFrame, err)
	}

	return s.transport.WriteAudio(ctx, packet)
}

// Close encerra a sessão e o transporte.
func (s *Session) Close() error {
	if s == nil {
		return nil
	}

	s.mu.Lock()
	s.closing = true
	s.mu.Unlock()

	s.cancel()
	s.closeTransport()

	<-s.done

	return s.closeErr
}

func (s *Session) closeTransport() error {
	s.transportCloseOnce.Do(func() {
		s.closeErr = s.transport.Close()
	})

	return s.closeErr
}

func (s *Session) removePending(
	requestID string,
	waiter chan controlResponse,
) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if current, exists := s.pending[requestID]; exists &&
		current == waiter {
		delete(s.pending, requestID)
	}
}

func (s *Session) readLoop() {
	var terminalErr error

	defer func() {
		// Interrompe o heartbeat caso o leitor termine por
		// qualquer motivo: desconexão, erro de protocolo ou Close.
		s.cancel()

		// Garante que não deixaremos a goroutine de heartbeat ativa.
		s.heartbeatWG.Wait()

		s.mu.Lock()

		// O erro do heartbeat tem prioridade sobre o erro de leitura
		// provocado pelo fechamento da conexão após o Ping falhar.
		if s.heartbeatErr != nil {
			terminalErr = s.heartbeatErr
		}

		if terminalErr == nil {
			terminalErr = ErrSessionClosed
		}

		s.terminalErr = terminalErr

		for _, waiter := range s.pending {
			waiter <- controlResponse{
				err: terminalErr,
			}
		}

		s.pending = make(map[string]chan controlResponse)

		s.mu.Unlock()

		close(s.events)
		close(s.audioFrames)
		close(s.done)
	}()

	for {
		message, err := s.transport.Read(s.ctx)
		if err != nil {
			if s.ctx.Err() != nil {
				terminalErr = ErrSessionClosed
			} else {
				terminalErr = fmt.Errorf("read transport: %w", err)
			}

			return
		}

		switch message.Type {
		case ports.MessageControl:
			controlMessage, err := protocol.DecodeControlMessage(
				message.Payload,
			)
			if err != nil {
				terminalErr = err
				return
			}

			if err := s.dispatchControl(controlMessage); err != nil {
				terminalErr = err
				return
			}

		case ports.MessageAudio:
			frame, err := protocol.DecodeAudioFrame(message.Payload)
			if err != nil {
				terminalErr = fmt.Errorf(
					"%w: %w",
					ErrInvalidAudioFrame,
					err,
				)
				return
			}

			frame.Payload = bytes.Clone(frame.Payload)

			// Prioriza os frames mais recentes para reduzir latência.
			select {
			case s.audioFrames <- frame:
			default:
				select {
				case <-s.audioFrames:
				default:
				}

				select {
				case s.audioFrames <- frame:
				default:
				}
			}

		default:
			terminalErr = ErrUnsupportedMessageType
			return
		}
	}
}

func (s *Session) dispatchControl(
	message protocol.ControlMessage,
) error {
	if message.RequestID != "" {
		s.mu.Lock()

		waiter := s.pending[message.RequestID]
		if waiter != nil {
			delete(s.pending, message.RequestID)
		}

		s.mu.Unlock()

		// Respostas atrasadas ou sem solicitante são ignoradas.
		if waiter == nil {
			return nil
		}

		waiter <- controlResponse{
			message: message,
		}

		return nil
	}

	// Eventos sem RequestID são notificações assíncronas.
	select {
	case s.events <- message:
		return nil

	default:
		return ErrControlEventBufferFull
	}
}
