package httpserver

import (
	"context"
	"errors"
	"testing"
)

func TestAccessTokenSessionRegistryCancelsOnlyMatchingToken(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()

	ctxB, cancelB := context.WithCancel(context.Background())
	defer cancelB()

	unregisterA, err := registry.Register(
		[]string{"token-a"},
		cancelA,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer unregisterA()

	unregisterB, err := registry.Register(
		[]string{"token-b"},
		cancelB,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer unregisterB()

	registry.CancelSessions("token-a")

	if !errors.Is(ctxA.Err(), context.Canceled) {
		t.Fatal("session associated with token-a was not canceled")
	}

	if ctxB.Err() != nil {
		t.Fatal("session associated with token-b must remain active")
	}
}

func TestAccessTokenSessionRegistryCancelsSessionWithMultipleTokens(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	unregister, err := registry.Register(
		[]string{"token-a", "token-b"},
		cancel,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	registry.CancelSessions("token-b")

	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("session was not canceled by its second token")
	}
}

func TestAccessTokenSessionRegistryUnregistersCompletedSession(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	unregister, err := registry.Register(
		[]string{"token-a"},
		cancel,
	)
	if err != nil {
		t.Fatal(err)
	}

	// Simula o encerramento normal da conexão.
	unregister()

	// Uma revogação posterior não deve afetar essa sessão.
	registry.CancelSessions("token-a")

	if ctx.Err() != nil {
		t.Fatal("completed session must not be canceled again")
	}
}

func TestAccessTokenSessionRegistryDeduplicatesTokenIDs(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	unregister, err := registry.Register(
		[]string{"token-a", " token-a ", "token-a"},
		cancel,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	registry.CancelSessions("token-a")

	if !errors.Is(ctx.Err(), context.Canceled) {
		t.Fatal("session was not canceled")
	}
}

func TestAccessTokenSessionRegistryAllowsEmptyTokenList(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	unregister, err := registry.Register(nil, cancel)
	if err != nil {
		t.Fatal(err)
	}
	defer unregister()

	registry.CancelSessions("token-a")

	if ctx.Err() != nil {
		t.Fatal("empty token list must not register a session")
	}
}

func TestAccessTokenSessionRegistryRejectsInvalidRegistration(
	t *testing.T,
) {
	registry := NewAccessTokenSessionRegistry()

	_, err := registry.Register(
		[]string{"token-a", ""},
		func() {},
	)
	if !errors.Is(err, errInvalidAccessTokenSessionRegistration) {
		t.Fatalf("unexpected error: %v", err)
	}

	_, err = registry.Register(
		[]string{"token-a"},
		nil,
	)
	if !errors.Is(err, errInvalidAccessTokenSessionRegistration) {
		t.Fatalf("unexpected error: %v", err)
	}
}
