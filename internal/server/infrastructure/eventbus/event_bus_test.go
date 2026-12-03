package eventbus

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
)

func testEvent(id string) application.Event {
	return application.RoomCreated{
		EventBase: application.EventBase{
			Room: id,
			At:   time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC),
		},
	}
}

func TestEventBusPublishesToSubscribers(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	first, err := bus.Subscribe(4)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	second, err := bus.Subscribe(4)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()

	events := []application.Event{
		testEvent("room-001"),
		testEvent("room-002"),
	}

	if err := bus.Publish(context.Background(), events...); err != nil {
		t.Fatal(err)
	}

	for _, subscription := range []*Subscription{first, second} {
		for _, expected := range events {
			select {
			case got := <-subscription.Events():
				if got.RoomID() != expected.RoomID() {
					t.Fatalf(
						"room ID = %s, want %s",
						got.RoomID(),
						expected.RoomID(),
					)
				}

			case <-time.After(time.Second):
				t.Fatal("timed out waiting for event")
			}
		}
	}
}

func TestEventBusDisconnectsSlowSubscriber(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	subscription, err := bus.Subscribe(1)
	if err != nil {
		t.Fatal(err)
	}

	if err := bus.Publish(
		context.Background(),
		testEvent("room-001"),
		testEvent("room-002"),
	); err != nil {
		t.Fatal(err)
	}

	// The first event remains buffered.
	got := <-subscription.Events()

	if got.RoomID() != "room-001" {
		t.Fatalf("unexpected event: %s", got.RoomID())
	}

	// The subscription must be closed after overflow.
	if _, ok := <-subscription.Events(); ok {
		t.Fatal("expected slow subscriber to be disconnected")
	}

	subscription.Close()
}

func TestEventBusCloseTerminatesSubscribers(t *testing.T) {
	bus := NewEventBus()

	subscription, err := bus.Subscribe(4)
	if err != nil {
		t.Fatal(err)
	}

	bus.Close()
	bus.Close()

	if _, ok := <-subscription.Events(); ok {
		t.Fatal("expected subscription channel to be closed")
	}

	if _, err := bus.Subscribe(4); !errors.Is(err, ErrBusClosed) {
		t.Fatalf("expected ErrBusClosed, got %v", err)
	}
}

func TestEventBusRejectsInvalidEvents(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	err := bus.Publish(
		context.Background(),
		nil,
	)

	if !errors.Is(err, ErrInvalidEvent) {
		t.Fatalf("expected ErrInvalidEvent, got %v", err)
	}
}

func TestEventBusRespectsCanceledContext(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := bus.Publish(ctx, testEvent("room-001"))

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestEventBusSubscribeRoomOnlyReceivesMatchingRoom(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	roomA, err := bus.SubscribeRoom(" room-a ", 4)
	if err != nil {
		t.Fatal(err)
	}
	defer roomA.Close()

	roomB, err := bus.SubscribeRoom("room-b", 4)
	if err != nil {
		t.Fatal(err)
	}
	defer roomB.Close()

	global, err := bus.Subscribe(4)
	if err != nil {
		t.Fatal(err)
	}
	defer global.Close()

	events := []application.Event{
		testEvent("room-a"),
		testEvent("room-b"),
	}

	if err := bus.Publish(context.Background(), events...); err != nil {
		t.Fatal(err)
	}

	assertEventRoom(t, roomA.Events(), "room-a")
	assertEventRoom(t, roomB.Events(), "room-b")

	assertNoEvent(t, roomA.Events())
	assertNoEvent(t, roomB.Events())

	// The global subscriber must receive both events.
	assertEventRoom(t, global.Events(), "room-a")
	assertEventRoom(t, global.Events(), "room-b")
}

func TestEventBusSubscribeRoomRejectsEmptyRoomID(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	_, err := bus.SubscribeRoom("   ", 4)

	if !errors.Is(err, ErrInvalidRoomID) {
		t.Fatalf("expected ErrInvalidRoomID, got %v", err)
	}
}

func TestEventBusRoomSubscriberIgnoresOtherRoomsForBufferCapacity(
	t *testing.T,
) {
	bus := NewEventBus()
	defer bus.Close()

	subscription, err := bus.SubscribeRoom("room-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	// These events must not consume the room-a buffer.
	if err := bus.Publish(
		context.Background(),
		testEvent("room-b"),
		testEvent("room-b"),
	); err != nil {
		t.Fatal(err)
	}

	if err := bus.Publish(
		context.Background(),
		testEvent("room-a"),
	); err != nil {
		t.Fatal(err)
	}

	assertEventRoom(t, subscription.Events(), "room-a")
	assertNoEvent(t, subscription.Events())
}

func TestEventBusDisconnectsSlowRoomSubscriber(t *testing.T) {
	bus := NewEventBus()
	defer bus.Close()

	subscription, err := bus.SubscribeRoom("room-a", 1)
	if err != nil {
		t.Fatal(err)
	}
	defer subscription.Close()

	if err := bus.Publish(
		context.Background(),
		testEvent("room-a"),
		testEvent("room-a"),
	); err != nil {
		t.Fatal(err)
	}

	// First event remains buffered.
	assertEventRoom(t, subscription.Events(), "room-a")

	// Second event exceeded the buffer and closed the subscription.
	select {
	case _, ok := <-subscription.Events():
		if ok {
			t.Fatal("expected subscriber channel to be closed")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for subscriber closure")
	}
}

func assertEventRoom(
	t *testing.T,
	events <-chan application.Event,
	expectedRoomID string,
) {
	t.Helper()

	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("subscriber channel closed unexpectedly")
		}

		if event.RoomID() != expectedRoomID {
			t.Fatalf(
				"received room %q, want %q",
				event.RoomID(),
				expectedRoomID,
			)
		}

	case <-time.After(time.Second):
		t.Fatalf("timed out waiting for event from room %q", expectedRoomID)
	}
}

func assertNoEvent(
	t *testing.T,
	events <-chan application.Event,
) {
	t.Helper()

	select {
	case event, ok := <-events:
		if !ok {
			t.Fatal("subscriber channel closed unexpectedly")
		}

		t.Fatalf("received unexpected event from room %q", event.RoomID())

	default:
		// No event received, as expected.
	}
}
