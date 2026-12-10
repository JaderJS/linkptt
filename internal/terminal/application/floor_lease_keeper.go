package application

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

const (
	floorRenewalMaxRequestTimeout = 5 * time.Second
)

var (
	ErrPTTLeaseExpired = errors.New("PTT lease expired")

	ErrInvalidPTTLeaseRenewal = errors.New(
		"invalid PTT lease renewal response",
	)
)

type floorLeaseController interface {
	RenewFloor(
		ctx context.Context,
		roomID string,
		leaseID string,
	) (FloorRenewalResult, error)

	ReleaseFloor(
		ctx context.Context,
		roomID string,
		leaseID string,
	) (FloorReleaseResult, error)
}

type FloorLeaseKeeper struct {
	session floorLeaseController

	roomID  string
	leaseID string

	ctx    context.Context
	cancel context.CancelFunc

	mu        sync.RWMutex
	expiresAt time.Time
	err       error

	done chan struct{}

	releaseMu     sync.Mutex
	released      bool
	releaseResult FloorReleaseResult
	releaseErr    error
}

func NewFloorLeaseKeeper(
	ctx context.Context,
	session floorLeaseController,
	granted protocol.PTTGranted,
) (*FloorLeaseKeeper, error) {
	if ctx == nil {
		return nil, ErrInvalidContext
	}

	if session == nil {
		return nil, errors.New("floor lease session is required")
	}

	if granted.RoomID == "" ||
		granted.LeaseID == "" ||
		granted.ExpiresAt.IsZero() {
		return nil, errors.New("invalid PTT grant")
	}

	if !granted.ExpiresAt.After(time.Now()) {
		return nil, ErrPTTLeaseExpired
	}

	leaseCtx, cancel := context.WithCancel(ctx)

	keeper := &FloorLeaseKeeper{
		session:   session,
		roomID:    granted.RoomID,
		leaseID:   granted.LeaseID,
		ctx:       leaseCtx,
		cancel:    cancel,
		expiresAt: granted.ExpiresAt,
		done:      make(chan struct{}),
	}

	go keeper.renewLoop()

	return keeper, nil
}

func (k *FloorLeaseKeeper) LeaseID() string {
	return k.leaseID
}

func (k *FloorLeaseKeeper) ExpiresAt() time.Time {
	k.mu.RLock()
	defer k.mu.RUnlock()

	return k.expiresAt
}

func (k *FloorLeaseKeeper) Done() <-chan struct{} {
	return k.done
}

func (k *FloorLeaseKeeper) Err() error {
	k.mu.RLock()
	defer k.mu.RUnlock()

	return k.err
}

func (k *FloorLeaseKeeper) renewLoop() {
	defer close(k.done)

	for {
		remaining := time.Until(k.ExpiresAt())

		if remaining <= 0 {
			k.setError(ErrPTTLeaseExpired)
			return
		}

		// Renova na metade do tempo restante.
		// Para um lease de 30 segundos, a primeira renovação
		// ocorrerá aproximadamente após 15 segundos.
		renewDelay := remaining / 2

		timer := time.NewTimer(renewDelay)

		select {
		case <-k.ctx.Done():
			timer.Stop()
			return

		case <-timer.C:
		}

		if k.ctx.Err() != nil {
			return
		}

		requestTimeout := remaining / 4

		if requestTimeout > floorRenewalMaxRequestTimeout {
			requestTimeout = floorRenewalMaxRequestTimeout
		}

		if requestTimeout <= 0 {
			k.setError(ErrPTTLeaseExpired)
			return
		}

		requestCtx, cancel := context.WithTimeout(
			k.ctx,
			requestTimeout,
		)

		result, err := k.session.RenewFloor(
			requestCtx,
			k.roomID,
			k.leaseID,
		)

		cancel()

		if k.ctx.Err() != nil {
			return
		}

		if err != nil {
			k.setError(fmt.Errorf("renew PTT lease: %w", err))
			return
		}

		if result.Expired != nil {
			k.setError(ErrPTTLeaseExpired)
			return
		}

		if result.Renewed == nil {
			k.setError(ErrInvalidPTTLeaseRenewal)
			return
		}

		renewed := result.Renewed

		if renewed.RoomID != k.roomID ||
			renewed.LeaseID != k.leaseID ||
			renewed.ExpiresAt.IsZero() ||
			!renewed.ExpiresAt.After(time.Now()) {
			k.setError(ErrInvalidPTTLeaseRenewal)
			return
		}

		k.mu.Lock()
		k.expiresAt = renewed.ExpiresAt
		k.mu.Unlock()
	}
}

func (k *FloorLeaseKeeper) setError(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()

	if k.err == nil {
		k.err = err
	}
}

// Stop interrompe a renovação automática sem solicitar
// a liberação do lease no servidor.
//
// Útil quando a conexão já foi perdida.
func (k *FloorLeaseKeeper) Stop() {
	if k == nil {
		return
	}

	k.cancel()
	<-k.done
}

// Release interrompe a renovação automática e libera o lease no servidor.
func (k *FloorLeaseKeeper) Release(
	ctx context.Context,
) (FloorReleaseResult, error) {
	if ctx == nil {
		return FloorReleaseResult{}, ErrInvalidContext
	}

	k.releaseMu.Lock()
	defer k.releaseMu.Unlock()

	if k.released {
		return k.releaseResult, k.releaseErr
	}

	stopped := make(chan struct{})

	go func() {
		k.Stop()
		close(stopped)
	}()

	select {
	case <-stopped:
	case <-ctx.Done():
		return FloorReleaseResult{}, ctx.Err()
	}

	result, err := k.session.ReleaseFloor(
		ctx,
		k.roomID,
		k.leaseID,
	)
	if err != nil {
		return FloorReleaseResult{}, err
	}

	k.released = true
	k.releaseResult = result

	return result, nil
}
