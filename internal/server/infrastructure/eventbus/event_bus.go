package eventbus

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/JaderJS/linkptt/internal/server/application"
)

var (
	ErrBusClosed     = errors.New("event bus is closed")
	ErrInvalidBuffer = errors.New("subscriber buffer must be positive")
	ErrInvalidEvent  = errors.New("invalid application event")
	ErrInvalidRoomID = errors.New("room ID is required")
)

type subscriber struct {
	roomID string
	events chan application.Event
}

type EventBus struct {
	mu          sync.Mutex
	subscribers map[uint64]*subscriber
	nextID      uint64
	closed      bool
}

type Subscription struct {
	bus    *EventBus
	id     uint64
	events <-chan application.Event
	once   sync.Once
}

var _ application.EventPublisher = (*EventBus)(nil)

func NewEventBus() *EventBus {
	return &EventBus{
		subscribers: make(map[uint64]*subscriber),
	}
}

// Subscribe creates a global subscription.
//
// Global subscriptions receive events from every room.
func (b *EventBus) Subscribe(
	bufferSize int,
) (*Subscription, error) {
	return b.subscribe("", bufferSize)
}

// SubscribeRoom creates a subscription restricted to one room.
func (b *EventBus) SubscribeRoom(
	roomID string,
	bufferSize int,
) (*Subscription, error) {
	roomID = strings.TrimSpace(roomID)

	if roomID == "" {
		return nil, ErrInvalidRoomID
	}

	return b.subscribe(roomID, bufferSize)
}

func (b *EventBus) subscribe(
	roomID string,
	bufferSize int,
) (*Subscription, error) {
	if b == nil {
		return nil, ErrBusClosed
	}

	if bufferSize <= 0 {
		return nil, ErrInvalidBuffer
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return nil, ErrBusClosed
	}

	b.nextID++

	entry := &subscriber{
		roomID: roomID,
		events: make(chan application.Event, bufferSize),
	}

	b.subscribers[b.nextID] = entry

	return &Subscription{
		bus:    b,
		id:     b.nextID,
		events: entry.events,
	}, nil
}

func (s *Subscription) Events() <-chan application.Event {
	if s == nil {
		return nil
	}

	return s.events
}

func (s *Subscription) Close() {
	if s == nil || s.bus == nil {
		return
	}

	s.once.Do(func() {
		s.bus.unsubscribe(s.id)
	})
}

func (b *EventBus) unsubscribe(id uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()

	entry, exists := b.subscribers[id]
	if !exists {
		return
	}

	delete(b.subscribers, id)
	close(entry.events)
}

func (b *EventBus) Publish(
	ctx context.Context,
	events ...application.Event,
) error {
	if b == nil {
		return ErrBusClosed
	}

	if ctx == nil {
		return application.ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	// Validate all events before publishing any of them.
	for _, event := range events {
		if event == nil ||
			strings.TrimSpace(string(event.Type())) == "" ||
			strings.TrimSpace(event.RoomID()) == "" ||
			event.OccurredAt().IsZero() {
			return ErrInvalidEvent
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return ErrBusClosed
	}

	for _, event := range events {
		for id, entry := range b.subscribers {
			// Empty roomID means global subscription.
			// Room-specific subscriptions ignore unrelated events.
			if entry.roomID != "" && entry.roomID != event.RoomID() {
				continue
			}

			select {
			case entry.events <- event:
				// Event successfully delivered.
			default:
				// Slow subscriber: remove and close its channel.
				delete(b.subscribers, id)
				close(entry.events)
			}
		}
	}

	return nil
}

func (b *EventBus) Close() {
	if b == nil {
		return
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}

	b.closed = true

	for id, entry := range b.subscribers {
		delete(b.subscribers, id)
		close(entry.events)
	}
}
