package websocket

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/memory"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

type audioTestClock struct {
	now time.Time
}

func (c *audioTestClock) Now() time.Time {
	return c.now
}

func newAudioHandlerFixture(
	t *testing.T,
) (
	*AudioHandler,
	*AudioHub,
	*Connection,
	*Connection,
	*audioTestClock,
) {
	t.Helper()

	ctx := context.Background()

	clock := &audioTestClock{
		now: time.Date(
			2026, 12, 3, 12, 0, 0, 0, time.UTC,
		),
	}

	repository := memory.NewRoomRepository()

	room, err := domain.NewRoom("room-a")
	if err != nil {
		t.Fatal(err)
	}

	if err := repository.Create(ctx, room); err != nil {
		t.Fatal(err)
	}

	participant, err := domain.NewParticipant(
		"participant-a",
		"user-test-001",
		clock.Now(),
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := room.AddParticipant(participant); err != nil {
		t.Fatal(err)
	}

	_, granted, _, err := room.RequestFloor(
		"participant-a",
		"lease-a",
		clock.Now(),
		10*time.Second,
	)
	if err != nil {
		t.Fatal(err)
	}

	if !granted {
		t.Fatal("expected floor to be granted")
	}

	authorize, err := application.NewAuthorizeAudio(
		repository,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	hub := NewAudioHub()

	sender := newTestAudioConnection(16)
	receiver := newTestAudioConnection(16)

	if err := hub.Register(
		"room-a",
		"participant-a",
		sender,
	); err != nil {
		t.Fatal(err)
	}

	if err := hub.Register(
		"room-a",
		"participant-b",
		receiver,
	); err != nil {
		t.Fatal(err)
	}

	handler, err := NewAudioHandler(authorize, hub)
	if err != nil {
		t.Fatal(err)
	}

	return handler, hub, sender, receiver, clock
}

func createTestAudioPacket(t *testing.T) []byte {
	t.Helper()

	packet, err := protocol.EncodeAudioFrame(
		protocol.AudioFrame{
			Sequence:  1,
			Timestamp: 960,
			Payload:   []byte{0x01, 0x02, 0x03, 0x04},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	return packet
}

func TestAudioHandlerForwardsAuthorizedAudio(t *testing.T) {
	handler, _, sender, receiver, _ := newAudioHandlerFixture(t)

	packet := createTestAudioPacket(t)

	result, err := handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"lease-a",
		sender,
		packet,
	)
	if err != nil {
		t.Fatalf("HandleAudio() error = %v", err)
	}

	if result.Delivered != 1 {
		t.Fatalf("delivered = %d, want 1", result.Delivered)
	}

	if len(result.Failures) != 0 {
		t.Fatalf("failures = %d, want 0", len(result.Failures))
	}

	if len(sender.outbound) != 0 {
		t.Fatal("sender must not receive its own audio")
	}

	select {
	case message := <-receiver.outbound:
		if !bytes.Equal(message.Payload, packet) {
			t.Fatal("forwarded packet differs from original packet")
		}

	default:
		t.Fatal("receiver did not receive audio packet")
	}
}

func TestAudioHandlerRejectsUnauthorizedLease(t *testing.T) {
	handler, _, sender, receiver, _ := newAudioHandlerFixture(t)

	packet := createTestAudioPacket(t)

	_, err := handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"another-lease",
		sender,
		packet,
	)

	if !errors.Is(err, ErrAudioNotAuthorized) {
		t.Fatalf("expected ErrAudioNotAuthorized, got %v", err)
	}

	if len(receiver.outbound) != 0 {
		t.Fatal("unauthorized audio must not be forwarded")
	}
}

func TestAudioHandlerRejectsExpiredLease(t *testing.T) {
	handler, _, sender, receiver, clock := newAudioHandlerFixture(t)

	clock.now = clock.now.Add(11 * time.Second)

	packet := createTestAudioPacket(t)

	_, err := handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"lease-a",
		sender,
		packet,
	)

	if !errors.Is(err, ErrAudioNotAuthorized) {
		t.Fatalf("expected ErrAudioNotAuthorized, got %v", err)
	}

	if len(receiver.outbound) != 0 {
		t.Fatal("expired lease must not forward audio")
	}
}

func TestAudioHandlerRejectsMalformedPacket(t *testing.T) {
	handler, _, sender, receiver, _ := newAudioHandlerFixture(t)

	_, err := handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"lease-a",
		sender,
		[]byte{0x01, 0x02},
	)

	if !errors.Is(err, ErrInvalidAudioPacket) {
		t.Fatalf("expected ErrInvalidAudioPacket, got %v", err)
	}

	if len(receiver.outbound) != 0 {
		t.Fatal("invalid audio packet must not be forwarded")
	}
}

func TestAudioHandlerRejectsDifferentRoom(t *testing.T) {
	handler, _, sender, receiver, _ := newAudioHandlerFixture(t)

	packet := createTestAudioPacket(t)

	_, err := handler.HandleAudio(
		context.Background(),
		"room-b",
		"participant-a",
		"lease-a",
		sender,
		packet,
	)

	if err == nil {
		t.Fatal("expected an error for an unregistered sender in another room")
	}

	if len(receiver.outbound) != 0 {
		t.Fatal("audio must not be forwarded to another room")
	}
}

func TestAudioHandlerRejectsRoomMismatch(t *testing.T) {
	handler, _, sender, receiver, _ := newAudioHandlerFixture(t)

	packet, err := protocol.EncodeAudioFrame(protocol.AudioFrame{
		RoomID:  "room-b",
		Payload: []byte{0x01, 0x02},
	})
	if err != nil {
		t.Fatal(err)
	}

	_, err = handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"lease-a",
		sender,
		packet,
	)

	if !errors.Is(err, ErrAudioRoomMismatch) {
		t.Fatalf(
			"expected ErrAudioRoomMismatch, got %v",
			err,
		)
	}

	if len(receiver.outbound) != 0 {
		t.Fatal("audio must not be forwarded to another room")
	}
}

type recordingWriterSpy struct {
	calls         int
	roomID        string
	participantID string
	leaseID       string
	frame         protocol.AudioFrame
	err           error
}

func (s *recordingWriterSpy) WriteFrame(
	ctx context.Context,
	roomID string,
	participantID string,
	leaseID string,
	frame protocol.AudioFrame,
) error {
	s.calls++
	s.roomID = roomID
	s.participantID = participantID
	s.leaseID = leaseID
	s.frame = frame

	return s.err
}

func TestAudioHandlerRecordsAuthorizedAudio(t *testing.T) {
	handler, _, sender, _, _ := newAudioHandlerFixture(t)

	recorder := &recordingWriterSpy{}
	handler.recordings = recorder

	packet := createTestAudioPacket(t)

	_, err := handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"lease-a",
		sender,
		packet,
	)
	if err != nil {
		t.Fatal(err)
	}

	if recorder.calls != 1 {
		t.Fatalf("recording calls = %d, want 1", recorder.calls)
	}

	if recorder.roomID != "room-a" ||
		recorder.participantID != "participant-a" ||
		recorder.leaseID != "lease-a" {
		t.Fatal("recording received incorrect session identity")
	}

	if len(recorder.frame.Payload) == 0 {
		t.Fatal("recording received an empty audio payload")
	}
}

func TestAudioHandlerDoesNotRecordUnauthorizedAudio(t *testing.T) {
	handler, _, sender, _, _ := newAudioHandlerFixture(t)

	recorder := &recordingWriterSpy{}
	handler.recordings = recorder

	packet := createTestAudioPacket(t)

	_, err := handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"another-lease",
		sender,
		packet,
	)

	if !errors.Is(err, ErrAudioNotAuthorized) {
		t.Fatalf("expected ErrAudioNotAuthorized, got %v", err)
	}

	if recorder.calls != 0 {
		t.Fatalf("recording calls = %d, want 0", recorder.calls)
	}
}

func TestAudioHandlerRecordingFailureDoesNotInterruptBroadcast(
	t *testing.T,
) {
	handler, _, sender, receiver, _ := newAudioHandlerFixture(t)

	recordingErr := errors.New("simulated disk failure")

	handler.recordings = &recordingWriterSpy{
		err: recordingErr,
	}

	packet := createTestAudioPacket(t)

	result, err := handler.HandleAudio(
		context.Background(),
		"room-a",
		"participant-a",
		"lease-a",
		sender,
		packet,
	)

	if err != nil {
		t.Fatalf("HandleAudio() error = %v", err)
	}

	if !errors.Is(result.RecordingError, recordingErr) {
		t.Fatalf(
			"recording error = %v, want %v",
			result.RecordingError,
			recordingErr,
		)
	}

	if result.Delivered != 1 {
		t.Fatalf("delivered = %d, want 1", result.Delivered)
	}

	select {
	case message := <-receiver.outbound:
		if !bytes.Equal(message.Payload, packet) {
			t.Fatal("forwarded packet differs from original")
		}
	default:
		t.Fatal("receiver did not receive audio packet")
	}
}
