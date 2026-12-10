package application

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func testSupervisorOptions() ConnectionSupervisorOptions {
	return ConnectionSupervisorOptions{
		InitialBackoff:         5 * time.Millisecond,
		MaxBackoff:             20 * time.Millisecond,
		BackoffMultiplier:      2,
		JitterRatio:            0.2,
		StableConnectionPeriod: time.Second,
		Random: func() float64 {
			// Neutraliza o jitter no teste.
			return 0.5
		},
	}
}

func TestConnectionSupervisorBackoff(t *testing.T) {
	supervisor, err := NewConnectionSupervisor(
		func(context.Context) (*Session, error) {
			return nil, errors.New("not used")
		},
		testSupervisorOptions(),
	)
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{attempt: 0, want: 5 * time.Millisecond},
		{attempt: 1, want: 10 * time.Millisecond},
		{attempt: 2, want: 20 * time.Millisecond},
		{attempt: 3, want: 20 * time.Millisecond},
		{attempt: 4, want: 20 * time.Millisecond},
	}

	for _, test := range tests {
		got := supervisor.nextBackoff(test.attempt)

		if got != test.want {
			t.Errorf(
				"nextBackoff(%d) = %v, want %v",
				test.attempt,
				got,
				test.want,
			)
		}
	}
}

func TestConnectionSupervisorRetriesUntilConnected(t *testing.T) {
	var attempts atomic.Int32

	transport := newFakeTransport()

	factory := func(
		context.Context,
	) (*Session, error) {
		attempt := attempts.Add(1)

		if attempt < 3 {
			return nil, errors.New("temporary dial failure")
		}

		return NewSession(transport)
	}

	supervisor, err := NewConnectionSupervisor(
		factory,
		testSupervisorOptions(),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updates, unsubscribe := supervisor.Subscribe()
	defer unsubscribe()

	runDone := make(chan error, 1)

	go func() {
		runDone <- supervisor.Run(ctx)
	}()

	timeout := time.After(2 * time.Second)

	for {
		select {
		case update := <-updates:
			if update.Status == ConnectionConnected {
				if update.Session == nil {
					t.Fatal("connected update has no session")
				}

				if attempts.Load() != 3 {
					t.Fatalf(
						"factory attempts = %d, want 3",
						attempts.Load(),
					)
				}

				cancel()

				select {
				case err := <-runDone:
					if err != nil {
						t.Fatalf("Run() error = %v", err)
					}

				case <-time.After(time.Second):
					t.Fatal("supervisor did not stop")
				}

				return
			}

		case <-timeout:
			t.Fatalf(
				"supervisor did not connect; attempts = %d",
				attempts.Load(),
			)
		}
	}
}

func TestConnectionSupervisorReconnectsAfterSessionEnds(t *testing.T) {
	transports := make(chan *fakeTransport, 4)

	factory := func(
		context.Context,
	) (*Session, error) {
		transport := newFakeTransport()
		transports <- transport

		return NewSession(transport)
	}

	supervisor, err := NewConnectionSupervisor(
		factory,
		testSupervisorOptions(),
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	updates, unsubscribe := supervisor.Subscribe()
	defer unsubscribe()

	runDone := make(chan error, 1)

	go func() {
		runDone <- supervisor.Run(ctx)
	}()

	waitConnected := func(
		previous *Session,
	) *Session {
		t.Helper()

		timeout := time.After(2 * time.Second)

		for {
			select {
			case update := <-updates:
				if update.Status == ConnectionConnected &&
					update.Session != nil &&
					update.Session != previous {
					return update.Session
				}

			case <-timeout:
				t.Fatal("timed out waiting for connection")
			}
		}
	}

	firstSession := waitConnected(nil)
	firstTransport := <-transports

	if err := firstTransport.Close(); err != nil {
		t.Fatal(err)
	}

	secondSession := waitConnected(firstSession)

	if secondSession == firstSession {
		t.Fatal("supervisor reused the previous session")
	}

	secondTransport := <-transports

	cancel()

	select {
	case err := <-runDone:
		if err != nil {
			t.Fatalf("Run() error = %v", err)
		}

	case <-time.After(time.Second):
		t.Fatal("supervisor did not stop")
	}

	select {
	case <-secondTransport.closed:
	default:
		t.Fatal("active transport was not closed")
	}
}
