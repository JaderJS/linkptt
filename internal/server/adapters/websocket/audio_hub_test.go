package websocket

import (
	"bytes"
	"context"
	"errors"
	"testing"

	coderws "github.com/coder/websocket"
)

func newTestAudioConnection(bufferSize int) *Connection {
	return &Connection{
		outbound: make(chan Message, bufferSize),
	}
}

func TestAudioHubBroadcastsOnlyToOtherRoomParticipants(t *testing.T) {
	hub := NewAudioHub()

	senderA := newTestAudioConnection(4)
	receiverB := newTestAudioConnection(4)
	receiverC := newTestAudioConnection(4)

	otherRoom := newTestAudioConnection(4)

	if err := hub.Register("room-a", "participant-a", senderA); err != nil {
		t.Fatal(err)
	}

	if err := hub.Register("room-a", "participant-b", receiverB); err != nil {
		t.Fatal(err)
	}

	if err := hub.Register("room-a", "participant-c", receiverC); err != nil {
		t.Fatal(err)
	}

	if err := hub.Register("room-b", "participant-d", otherRoom); err != nil {
		t.Fatal(err)
	}

	packet := []byte{0x01, 0x02, 0x03, 0x04}

	result, err := hub.Broadcast(
		context.Background(),
		"room-a",
		"participant-a",
		senderA,
		packet,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Delivered != 2 {
		t.Fatalf("delivered = %d, want 2", result.Delivered)
	}

	if len(result.Failures) != 0 {
		t.Fatalf("failures = %d, want 0", len(result.Failures))
	}

	assertAudioMessage(t, receiverB, packet)
	assertAudioMessage(t, receiverC, packet)

	if len(senderA.outbound) != 0 {
		t.Fatal("sender must not receive its own audio")
	}

	if len(otherRoom.outbound) != 0 {
		t.Fatal("audio must not reach another room")
	}
}

func TestAudioHubRejectsDuplicateParticipant(t *testing.T) {
	hub := NewAudioHub()

	first := newTestAudioConnection(4)
	second := newTestAudioConnection(4)

	if err := hub.Register("room-a", "participant-a", first); err != nil {
		t.Fatal(err)
	}

	err := hub.Register("room-a", "participant-a", second)

	if !errors.Is(err, ErrAudioHubParticipantAlreadyRegistered) {
		t.Fatalf(
			"expected ErrAudioHubParticipantAlreadyRegistered, got %v",
			err,
		)
	}
}

func TestAudioHubRejectsUnregisteredSender(t *testing.T) {
	hub := NewAudioHub()

	sender := newTestAudioConnection(4)
	receiver := newTestAudioConnection(4)

	if err := hub.Register("room-a", "participant-b", receiver); err != nil {
		t.Fatal(err)
	}

	_, err := hub.Broadcast(
		context.Background(),
		"room-a",
		"participant-a",
		sender,
		[]byte{0x01},
	)

	if !errors.Is(err, ErrAudioHubParticipantNotRegistered) {
		t.Fatalf(
			"expected ErrAudioHubParticipantNotRegistered, got %v",
			err,
		)
	}
}

func TestAudioHubUnregisterRequiresMatchingConnection(t *testing.T) {
	hub := NewAudioHub()

	registered := newTestAudioConnection(4)
	other := newTestAudioConnection(4)

	if err := hub.Register("room-a", "participant-a", registered); err != nil {
		t.Fatal(err)
	}

	if hub.Unregister("room-a", "participant-a", other) {
		t.Fatal("expected unregister to reject a different connection")
	}

	if got := hub.MemberCount("room-a"); got != 1 {
		t.Fatalf("member count = %d, want 1", got)
	}

	if !hub.Unregister("room-a", "participant-a", registered) {
		t.Fatal("expected matching connection to be unregistered")
	}

	if got := hub.MemberCount("room-a"); got != 0 {
		t.Fatalf("member count = %d, want 0", got)
	}
}

func TestAudioHubSlowRecipientDoesNotBlockOthers(t *testing.T) {
	hub := NewAudioHub()

	sender := newTestAudioConnection(4)
	slow := newTestAudioConnection(1)
	fast := newTestAudioConnection(4)

	// Fill the slow recipient's queue.
	slow.outbound <- Message{
		Type:    coderws.MessageBinary,
		Payload: []byte{0xFF},
	}

	if err := hub.Register("room-a", "sender", sender); err != nil {
		t.Fatal(err)
	}

	if err := hub.Register("room-a", "slow", slow); err != nil {
		t.Fatal(err)
	}

	if err := hub.Register("room-a", "fast", fast); err != nil {
		t.Fatal(err)
	}

	packet := []byte{0x01, 0x02, 0x03}

	result, err := hub.Broadcast(
		context.Background(),
		"room-a",
		"sender",
		sender,
		packet,
	)
	if err != nil {
		t.Fatal(err)
	}

	if result.Delivered != 1 {
		t.Fatalf("delivered = %d, want 1", result.Delivered)
	}

	if len(result.Failures) != 1 {
		t.Fatalf("failures = %d, want 1", len(result.Failures))
	}

	if result.Failures[0].ParticipantID != "slow" {
		t.Fatalf(
			"failed participant = %s, want slow",
			result.Failures[0].ParticipantID,
		)
	}

	if !errors.Is(
		result.Failures[0].Err,
		ErrOutboundQueueFull,
	) {
		t.Fatalf(
			"expected ErrOutboundQueueFull, got %v",
			result.Failures[0].Err,
		)
	}

	assertAudioMessage(t, fast, packet)

	if got := hub.MemberCount("room-a"); got != 2 {
		t.Fatalf(
			"member count = %d, want 2 after removing slow recipient",
			got,
		)
	}
}

func TestAudioHubBroadcastRejectsEmptyPacket(t *testing.T) {
	hub := NewAudioHub()

	sender := newTestAudioConnection(4)

	if err := hub.Register("room-a", "sender", sender); err != nil {
		t.Fatal(err)
	}

	_, err := hub.Broadcast(
		context.Background(),
		"room-a",
		"sender",
		sender,
		nil,
	)

	if !errors.Is(err, ErrAudioHubInvalidPacket) {
		t.Fatalf(
			"expected ErrAudioHubInvalidPacket, got %v",
			err,
		)
	}
}

func assertAudioMessage(
	t *testing.T,
	connection *Connection,
	expectedPayload []byte,
) {
	t.Helper()

	select {
	case message := <-connection.outbound:
		if message.Type != coderws.MessageBinary {
			t.Fatalf(
				"message type = %v, want binary",
				message.Type,
			)
		}

		if !bytes.Equal(message.Payload, expectedPayload) {
			t.Fatalf(
				"payload = %v, want %v",
				message.Payload,
				expectedPayload,
			)
		}

	default:
		t.Fatal("expected audio message was not delivered")
	}
}
