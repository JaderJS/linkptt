package main

import (
	"context"
	"sync"

	"github.com/JaderJS/linkptt/internal/terminal/application"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

// terminalSessionClient representa as operações utilizadas pelos comandos.
// Tanto application.Session quanto sessionRouter implementam esse contrato.
type terminalSessionClient interface {
	JoinRoom(context.Context, string) (protocol.RoomJoined, error)
	LeaveRoom(context.Context, string) (protocol.RoomLeft, error)

	RequestFloor(
		context.Context,
		string,
	) (application.FloorRequestResult, error)

	RenewFloor(
		context.Context,
		string,
		string,
	) (application.FloorRenewalResult, error)

	ReleaseFloor(
		context.Context,
		string,
		string,
	) (application.FloorReleaseResult, error)

	SendAudio(context.Context, []byte) error
}

type sessionRouter struct {
	mu sync.RWMutex

	current *application.Session
	ready   bool
}

func newSessionRouter() *sessionRouter {
	return &sessionRouter{}
}

// setSession associa uma nova sessão, ainda indisponível aos comandos.
// Ela só será liberada após o processo de restauração das salas.
func (r *sessionRouter) setSession(session *application.Session) {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.current = session
	r.ready = false
}

// markReady libera a sessão para uso dos comandos.
// A identidade é conferida para evitar ativar uma sessão obsoleta.
func (r *sessionRouter) markReady(
	session *application.Session,
) bool {
	if r == nil || session == nil {
		return false
	}

	select {
	case <-session.Done():
		return false
	default:
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.current != session {
		return false
	}

	r.ready = true
	return true
}

// clearSession remove somente a sessão informada.
// Uma notificação atrasada não deve apagar uma conexão mais recente.
func (r *sessionRouter) clearSession(
	session *application.Session,
) bool {
	if r == nil {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if r.current != session {
		return false
	}

	r.current = nil
	r.ready = false

	return true
}

func (r *sessionRouter) currentSession() (
	*application.Session,
	error,
) {
	if r == nil {
		return nil, application.ErrSessionClosed
	}

	r.mu.RLock()
	session := r.current
	ready := r.ready
	r.mu.RUnlock()

	if !ready || session == nil {
		return nil, application.ErrSessionClosed
	}

	select {
	case <-session.Done():
		return nil, application.ErrSessionClosed
	default:
		return session, nil
	}
}

func (r *sessionRouter) JoinRoom(
	ctx context.Context,
	roomID string,
) (protocol.RoomJoined, error) {
	session, err := r.currentSession()
	if err != nil {
		return protocol.RoomJoined{}, err
	}

	return session.JoinRoom(ctx, roomID)
}

func (r *sessionRouter) LeaveRoom(
	ctx context.Context,
	roomID string,
) (protocol.RoomLeft, error) {
	session, err := r.currentSession()
	if err != nil {
		return protocol.RoomLeft{}, err
	}

	return session.LeaveRoom(ctx, roomID)
}

func (r *sessionRouter) RequestFloor(
	ctx context.Context,
	roomID string,
) (application.FloorRequestResult, error) {
	session, err := r.currentSession()
	if err != nil {
		return application.FloorRequestResult{}, err
	}

	return session.RequestFloor(ctx, roomID)
}

func (r *sessionRouter) RenewFloor(
	ctx context.Context,
	roomID string,
	leaseID string,
) (application.FloorRenewalResult, error) {
	session, err := r.currentSession()
	if err != nil {
		return application.FloorRenewalResult{}, err
	}

	return session.RenewFloor(ctx, roomID, leaseID)
}

func (r *sessionRouter) ReleaseFloor(
	ctx context.Context,
	roomID string,
	leaseID string,
) (application.FloorReleaseResult, error) {
	session, err := r.currentSession()
	if err != nil {
		return application.FloorReleaseResult{}, err
	}

	return session.ReleaseFloor(ctx, roomID, leaseID)
}

func (r *sessionRouter) SendAudio(
	ctx context.Context,
	packet []byte,
) error {
	session, err := r.currentSession()
	if err != nil {
		return err
	}

	return session.SendAudio(ctx, packet)
}

var _ terminalSessionClient = (*application.Session)(nil)
var _ terminalSessionClient = (*sessionRouter)(nil)
