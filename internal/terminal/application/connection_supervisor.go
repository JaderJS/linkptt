package application

import (
	"context"
	"math/rand"
	"sync"
	"time"
)

type SessionFactory func(context.Context) (*Session, error)

type ConnectionStatus uint8

const (
	ConnectionDisconnected ConnectionStatus = iota
	ConnectionConnecting
	ConnectionConnected
)

type ConnectionUpdate struct {
	Status  ConnectionStatus
	Session *Session
	Err     error
	Attempt int
	RetryIn time.Duration
}

type ConnectionSupervisorOptions struct {
	InitialBackoff         time.Duration
	MaxBackoff             time.Duration
	BackoffMultiplier      float64
	JitterRatio            float64
	StableConnectionPeriod time.Duration

	// Random permite controlar o jitter nos testes.
	// Deve retornar um valor entre 0 e 1.
	Random func() float64
}

type ConnectionSupervisor struct {
	factory SessionFactory
	options ConnectionSupervisorOptions

	mu sync.RWMutex

	current *Session
	status  ConnectionStatus
	lastErr error
	attempt int
	retryIn time.Duration
	started bool

	nextSubscriberID uint64
	subscribers      map[uint64]chan ConnectionUpdate
}

func NewConnectionSupervisor(
	factory SessionFactory,
	options ConnectionSupervisorOptions,
) (*ConnectionSupervisor, error) {
	if factory == nil {
		return nil, ErrMissingSessionFactory
	}

	options, err := normalizeConnectionSupervisorOptions(options)
	if err != nil {
		return nil, err
	}

	return &ConnectionSupervisor{
		factory:     factory,
		options:     options,
		status:      ConnectionDisconnected,
		subscribers: make(map[uint64]chan ConnectionUpdate),
	}, nil
}

func normalizeConnectionSupervisorOptions(
	options ConnectionSupervisorOptions,
) (ConnectionSupervisorOptions, error) {
	if options.InitialBackoff == 0 {
		options.InitialBackoff = time.Second
	}

	if options.MaxBackoff == 0 {
		options.MaxBackoff = 30 * time.Second
	}

	if options.BackoffMultiplier == 0 {
		options.BackoffMultiplier = 2
	}

	if options.JitterRatio == 0 {
		options.JitterRatio = 0.2
	}

	if options.StableConnectionPeriod == 0 {
		options.StableConnectionPeriod = 30 * time.Second
	}

	if options.InitialBackoff < 0 ||
		options.MaxBackoff < options.InitialBackoff ||
		options.BackoffMultiplier < 1 ||
		options.JitterRatio < 0 ||
		options.JitterRatio >= 1 ||
		options.StableConnectionPeriod < 0 {
		return ConnectionSupervisorOptions{},
			ErrInvalidConnectionSupervisorOptions
	}

	if options.Random == nil {
		options.Random = rand.Float64
	}

	return options, nil
}

// Current retorna a sessão ativa, se houver.
func (s *ConnectionSupervisor) Current() (*Session, bool) {
	if s == nil {
		return nil, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.status != ConnectionConnected || s.current == nil {
		return nil, false
	}

	return s.current, true
}

// Subscribe registra um observador das mudanças de conexão.
//
// O canal recebe inicialmente o estado atual. Atualizações intermediárias
// podem ser agrupadas: sempre priorizamos o estado mais recente.
func (s *ConnectionSupervisor) Subscribe() (
	<-chan ConnectionUpdate,
	func(),
) {
	updates := make(chan ConnectionUpdate, 1)

	if s == nil {
		close(updates)
		return updates, func() {}
	}

	s.mu.Lock()

	s.nextSubscriberID++
	id := s.nextSubscriberID

	s.subscribers[id] = updates

	updates <- s.snapshotLocked()

	s.mu.Unlock()

	var once sync.Once

	unsubscribe := func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()

			if ch, exists := s.subscribers[id]; exists {
				delete(s.subscribers, id)
				close(ch)
			}
		})
	}

	return updates, unsubscribe
}

func (s *ConnectionSupervisor) snapshotLocked() ConnectionUpdate {
	return ConnectionUpdate{
		Status:  s.status,
		Session: s.current,
		Err:     s.lastErr,
		Attempt: s.attempt,
		RetryIn: s.retryIn,
	}
}

func (s *ConnectionSupervisor) publish(update ConnectionUpdate) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.status = update.Status
	s.current = update.Session
	s.lastErr = update.Err
	s.attempt = update.Attempt
	s.retryIn = update.RetryIn

	for _, subscriber := range s.subscribers {
		// Preserva a atualização mais recente sem bloquear
		// o supervisor caso um observador esteja atrasado.
		select {
		case subscriber <- update:
		default:
			select {
			case <-subscriber:
			default:
			}

			select {
			case subscriber <- update:
			default:
			}
		}
	}
}

// Run mantém o terminal conectado até que o contexto seja cancelado.
func (s *ConnectionSupervisor) Run(ctx context.Context) error {
	if s == nil || ctx == nil {
		return ErrInvalidContext
	}

	s.mu.Lock()

	if s.started {
		s.mu.Unlock()
		return ErrConnectionSupervisorAlreadyStarted
	}

	s.started = true
	s.mu.Unlock()

	attempt := 0

	for {
		if ctx.Err() != nil {
			s.publish(ConnectionUpdate{
				Status: ConnectionDisconnected,
			})
			return nil
		}

		s.publish(ConnectionUpdate{
			Status:  ConnectionConnecting,
			Attempt: attempt + 1,
		})

		session, err := s.factory(ctx)

		if ctx.Err() != nil {
			if session != nil {
				_ = session.Close()
			}

			s.publish(ConnectionUpdate{
				Status: ConnectionDisconnected,
				Err:    ctx.Err(),
			})

			return nil
		}

		if err != nil || session == nil {
			if session != nil {
				_ = session.Close()
			}

			if err == nil {
				err = ErrMissingSession
			}

			retryIn := s.nextBackoff(attempt)
			attempt++

			s.publish(ConnectionUpdate{
				Status:  ConnectionDisconnected,
				Err:     err,
				Attempt: attempt,
				RetryIn: retryIn,
			})

			if !waitForReconnect(ctx, retryIn) {
				s.publish(ConnectionUpdate{
					Status: ConnectionDisconnected,
				})
				return nil
			}

			continue
		}

		connectedAt := time.Now()

		s.publish(ConnectionUpdate{
			Status:  ConnectionConnected,
			Session: session,
			Attempt: attempt + 1,
		})

		select {
		case <-ctx.Done():
			_ = session.Close()

			s.publish(ConnectionUpdate{
				Status: ConnectionDisconnected,
			})

			return nil

		case <-session.Done():
		}

		sessionErr := session.Err()
		_ = session.Close()

		if ctx.Err() != nil {
			s.publish(ConnectionUpdate{
				Status: ConnectionDisconnected,
			})
			return nil
		}

		if sessionErr == nil {
			sessionErr = ErrSessionClosed
		}

		if time.Since(connectedAt) >=
			s.options.StableConnectionPeriod {
			attempt = 0
		}

		retryIn := s.nextBackoff(attempt)
		attempt++

		s.publish(ConnectionUpdate{
			Status:  ConnectionDisconnected,
			Err:     sessionErr,
			Attempt: attempt,
			RetryIn: retryIn,
		})

		if !waitForReconnect(ctx, retryIn) {
			s.publish(ConnectionUpdate{
				Status: ConnectionDisconnected,
			})
			return nil
		}
	}
}

func (s *ConnectionSupervisor) nextBackoff(
	attempt int,
) time.Duration {
	delay := float64(s.options.InitialBackoff)
	maximum := float64(s.options.MaxBackoff)

	for i := 0; i < attempt; i++ {
		delay *= s.options.BackoffMultiplier

		if delay >= maximum {
			delay = maximum
			break
		}
	}

	if delay > maximum {
		delay = maximum
	}

	random := s.options.Random()

	if random < 0 {
		random = 0
	} else if random > 1 {
		random = 1
	}

	jitter := 1 -
		s.options.JitterRatio +
		(2 * s.options.JitterRatio * random)

	delay *= jitter

	if delay > maximum {
		delay = maximum
	}

	return time.Duration(delay)
}

func waitForReconnect(
	ctx context.Context,
	delay time.Duration,
) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false

	case <-timer.C:
		return true
	}
}
