package main

import (
	"context"
	"sync"
	"testing"

	"github.com/JaderJS/linkptt/internal/terminal/application"
	"github.com/JaderJS/linkptt/internal/terminal/ports"
)

type routerTestTransport struct {
	closed chan struct{}
	once   sync.Once
}

func newRouterTestTransport() *routerTestTransport {
	return &routerTestTransport{
		closed: make(chan struct{}),
	}
}

func (t *routerTestTransport) Read(
	ctx context.Context,
) (ports.Message, error) {
	select {
	case <-ctx.Done():
		return ports.Message{}, ctx.Err()
	case <-t.closed:
		return ports.Message{}, application.ErrSessionClosed
	}
}

func (t *routerTestTransport) WriteControl(
	ctx context.Context,
	_ []byte,
) error {
	return ctx.Err()
}

func (t *routerTestTransport) WriteAudio(
	ctx context.Context,
	_ []byte,
) error {
	return ctx.Err()
}

func (t *routerTestTransport) Close() error {
	t.once.Do(func() {
		close(t.closed)
	})
	return nil
}

func createRouterTestSession(
	t *testing.T,
) *application.Session {
	t.Helper()

	session, err := application.NewSession(
		newRouterTestTransport(),
	)
	if err != nil {
		t.Fatal(err)
	}

	return session
}

func TestSessionRouterRequiresReadySession(t *testing.T) {
	router := newSessionRouter()

	if _, err := router.currentSession(); err != application.ErrSessionClosed {
		t.Fatalf("expected ErrSessionClosed, got %v", err)
	}

	session := createRouterTestSession(t)
	defer session.Close()

	router.setSession(session)

	if _, err := router.currentSession(); err != application.ErrSessionClosed {
		t.Fatalf(
			"session should not be available before markReady: %v",
			err,
		)
	}

	if !router.markReady(session) {
		t.Fatal("markReady() returned false")
	}

	current, err := router.currentSession()
	if err != nil {
		t.Fatalf("currentSession() error = %v", err)
	}

	if current != session {
		t.Fatal("router returned an unexpected session")
	}
}

func TestSessionRouterIgnoresStaleSessionUpdates(t *testing.T) {
	router := newSessionRouter()

	first := createRouterTestSession(t)
	defer first.Close()

	second := createRouterTestSession(t)
	defer second.Close()

	router.setSession(first)
	router.setSession(second)

	if router.markReady(first) {
		t.Fatal("stale session must not become ready")
	}

	if !router.markReady(second) {
		t.Fatal("current session should become ready")
	}

	if router.clearSession(first) {
		t.Fatal("stale session must not clear current session")
	}

	current, err := router.currentSession()
	if err != nil {
		t.Fatal(err)
	}

	if current != second {
		t.Fatal("router lost the current session")
	}

	if !router.clearSession(second) {
		t.Fatal("current session should be cleared")
	}

	if _, err := router.currentSession(); err != application.ErrSessionClosed {
		t.Fatalf("expected ErrSessionClosed, got %v", err)
	}
}
