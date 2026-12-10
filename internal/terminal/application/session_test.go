package application

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

type fakeTransport struct {
	incoming chan ports.Message
	closed   chan struct{}

	closeOnce sync.Once

	mu sync.Mutex

	controlWrites [][]byte
	audioWrites   [][]byte

	onControlWrite func([]byte) error
}

func newFakeTransport() *fakeTransport {
	return &fakeTransport{
		incoming: make(chan ports.Message, 32),
		closed:   make(chan struct{}),
	}
}

func (f *fakeTransport) Read(
	ctx context.Context,
) (ports.Message, error) {
	select {
	case <-ctx.Done():
		return ports.Message{}, ctx.Err()

	case <-f.closed:
		return ports.Message{}, ErrSessionClosed

	case message := <-f.incoming:
		return message, nil
	}
}

func (f *fakeTransport) WriteControl(
	ctx context.Context,
	payload []byte,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	payload = bytes.Clone(payload)

	f.mu.Lock()
	f.controlWrites = append(f.controlWrites, payload)
	callback := f.onControlWrite
	f.mu.Unlock()

	if callback != nil {
		return callback(payload)
	}

	return nil
}

func (f *fakeTransport) WriteAudio(
	ctx context.Context,
	packet []byte,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	f.audioWrites = append(
		f.audioWrites,
		bytes.Clone(packet),
	)

	return nil
}

func (f *fakeTransport) Close() error {
	f.closeOnce.Do(func() {
		close(f.closed)
	})

	return nil
}

func (f *fakeTransport) push(message ports.Message) error {
	select {
	case <-f.closed:
		return ErrSessionClosed

	case f.incoming <- message:
		return nil
	}
}

func createControlResponse(
	t *testing.T,
	messageType protocol.ControlMessageType,
	requestID string,
	payload any,
) []byte {
	t.Helper()

	message, err := protocol.NewControlMessage(
		messageType,
		requestID,
		payload,
	)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := protocol.EncodeControlMessage(message)
	if err != nil {
		t.Fatal(err)
	}

	return encoded
}

func TestSessionRequestCorrelatesResponse(t *testing.T) {
	transport := newFakeTransport()

	transport.onControlWrite = func(payload []byte) error {
		request, err := protocol.DecodeControlMessage(payload)
		if err != nil {
			return err
		}

		response := createControlResponse(
			t,
			protocol.ControlTypeRoomJoined,
			request.RequestID,
			protocol.RoomJoined{
				RoomID:        "room-test",
				ParticipantID: "participant-test",
			},
		)

		return transport.push(ports.Message{
			Type:    ports.MessageControl,
			Payload: response,
		})
	}

	session, err := NewSession(transport)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	response, err := session.Request(
		ctx,
		protocol.ControlTypeRoomJoin,
		protocol.RoomJoinRequest{
			RoomID: "room-test",
		},
		protocol.ControlTypeRoomJoined,
	)
	if err != nil {
		t.Fatalf("Request() error = %v", err)
	}

	if response.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf(
			"response type = %s, want room.joined",
			response.Type,
		)
	}

	var payload protocol.RoomJoined

	if err := response.DecodePayload(&payload); err != nil {
		t.Fatal(err)
	}

	if payload.ParticipantID != "participant-test" {
		t.Fatalf(
			"participant ID = %s, want participant-test",
			payload.ParticipantID,
		)
	}
}

func TestSessionReceivesAsyncControlEvent(t *testing.T) {
	transport := newFakeTransport()

	session, err := NewSession(transport)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	payload := protocol.RoomParticipantJoined{
		RoomID:        "room-test",
		ParticipantID: "participant-b",
	}

	encoded := createControlResponse(
		t,
		protocol.ControlTypeRoomParticipantJoined,
		"",
		payload,
	)

	if err := transport.push(ports.Message{
		Type:    ports.MessageControl,
		Payload: encoded,
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case event := <-session.Events():
		if event.Type != protocol.ControlTypeRoomParticipantJoined {
			t.Fatalf(
				"event type = %s, want room.participant_joined",
				event.Type,
			)
		}

	case <-ctx.Done():
		t.Fatal("timed out waiting for control event")
	}
}

func TestSessionReceivesAudioFrames(t *testing.T) {
	transport := newFakeTransport()

	session, err := NewSession(transport)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	packet, err := protocol.EncodeAudioFrame(
		protocol.AudioFrame{
			Sequence:  10,
			Timestamp: 960,
			Payload:   []byte{0x01, 0x02, 0x03},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := transport.push(ports.Message{
		Type:    ports.MessageAudio,
		Payload: packet,
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case frame := <-session.AudioFrames():
		if frame.Sequence != 10 {
			t.Fatalf("sequence = %d, want 10", frame.Sequence)
		}

		if !bytes.Equal(frame.Payload, []byte{0x01, 0x02, 0x03}) {
			t.Fatalf("unexpected audio payload: %v", frame.Payload)
		}

	case <-ctx.Done():
		t.Fatal("timed out waiting for audio frame")
	}
}

func TestSessionSendAudio(t *testing.T) {
	transport := newFakeTransport()

	session, err := NewSession(transport)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	ctx := context.Background()

	packet, err := protocol.EncodeAudioFrame(
		protocol.AudioFrame{
			Sequence: 1,
			Payload:  []byte{0x01, 0x02},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := session.SendAudio(ctx, packet); err != nil {
		t.Fatalf("SendAudio() error = %v", err)
	}

	transport.mu.Lock()
	defer transport.mu.Unlock()

	if len(transport.audioWrites) != 1 {
		t.Fatalf(
			"audio writes = %d, want 1",
			len(transport.audioWrites),
		)
	}

	if !bytes.Equal(transport.audioWrites[0], packet) {
		t.Fatal("sent audio differs from original")
	}

	if err := session.SendAudio(ctx, []byte{0x01}); !errors.Is(
		err,
		ErrInvalidAudioFrame,
	) {
		t.Fatalf(
			"expected ErrInvalidAudioFrame, got %v",
			err,
		)
	}
}

func TestSessionReturnsRemoteError(t *testing.T) {
	transport := newFakeTransport()

	transport.onControlWrite = func(payload []byte) error {
		request, err := protocol.DecodeControlMessage(payload)
		if err != nil {
			return err
		}

		response := createControlResponse(
			t,
			protocol.ControlTypeError,
			request.RequestID,
			protocol.ErrorPayload{
				Code:    "room_not_found",
				Message: "Room does not exist",
			},
		)

		return transport.push(ports.Message{
			Type:    ports.MessageControl,
			Payload: response,
		})
	}

	session, err := NewSession(transport)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	_, err = session.Request(
		ctx,
		protocol.ControlTypeRoomJoin,
		protocol.RoomJoinRequest{
			RoomID: "unknown-room",
		},
		protocol.ControlTypeRoomJoined,
	)

	var remoteError *RemoteError

	if !errors.As(err, &remoteError) {
		t.Fatalf("expected RemoteError, got %v", err)
	}

	if remoteError.Code != "room_not_found" {
		t.Fatalf("remote error code = %s", remoteError.Code)
	}
}

func TestSessionCloseUnblocksPendingRequest(t *testing.T) {
	transport := newFakeTransport()
	written := make(chan struct{}, 1)

	transport.onControlWrite = func([]byte) error {
		written <- struct{}{}
		return nil
	}

	session, err := NewSession(transport)
	if err != nil {
		t.Fatal(err)
	}

	requestResult := make(chan error, 1)

	go func() {
		_, err := session.Request(
			context.Background(),
			protocol.ControlTypeRoomJoin,
			protocol.RoomJoinRequest{
				RoomID: "room-test",
			},
			protocol.ControlTypeRoomJoined,
		)

		requestResult <- err
	}()

	select {
	case <-written:
	case <-time.After(2 * time.Second):
		t.Fatal("request was not written")
	}

	if err := session.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	select {
	case err := <-requestResult:
		if !errors.Is(err, ErrSessionClosed) {
			t.Fatalf(
				"expected ErrSessionClosed, got %v",
				err,
			)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("pending request was not released")
	}
}

type fakeHeartbeatTransport struct {
	*fakeTransport

	pingCalls chan struct{}
	pingFunc  func(context.Context) error
}

func newFakeHeartbeatTransport(
	pingFunc func(context.Context) error,
) *fakeHeartbeatTransport {
	return &fakeHeartbeatTransport{
		fakeTransport: newFakeTransport(),
		pingCalls:     make(chan struct{}, 16),
		pingFunc:      pingFunc,
	}
}

func (f *fakeHeartbeatTransport) Ping(
	ctx context.Context,
) error {
	select {
	case f.pingCalls <- struct{}{}:
	default:
	}

	if f.pingFunc != nil {
		return f.pingFunc(ctx)
	}

	return nil
}

func TestSessionHeartbeatRunsPeriodically(t *testing.T) {
	transport := newFakeHeartbeatTransport(nil)

	session, err := NewSessionWithOptions(
		transport,
		SessionOptions{
			HeartbeatInterval: 10 * time.Millisecond,
			HeartbeatTimeout:  100 * time.Millisecond,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()

	for i := 0; i < 2; i++ {
		select {
		case <-transport.pingCalls:
			// Ping executado.

		case <-session.Done():
			t.Fatalf(
				"session ended unexpectedly: %v",
				session.Err(),
			)

		case <-time.After(time.Second):
			t.Fatal("heartbeat was not executed")
		}
	}

	select {
	case <-session.Done():
		t.Fatalf(
			"session ended unexpectedly: %v",
			session.Err(),
		)

	default:
	}
}
func TestSessionHeartbeatFailureClosesSession(t *testing.T) {
	pingErr := errors.New("pong timeout")

	transport := newFakeHeartbeatTransport(
		func(context.Context) error {
			return pingErr
		},
	)

	session, err := NewSessionWithOptions(
		transport,
		SessionOptions{
			HeartbeatInterval: 5 * time.Millisecond,
			HeartbeatTimeout:  100 * time.Millisecond,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-session.Done():
		// Sessão encerrada.

	case <-time.After(2 * time.Second):
		t.Fatal("session did not close after heartbeat failure")
	}

	if err := session.Err(); !errors.Is(err, ErrHeartbeatFailed) {
		t.Fatalf(
			"expected ErrHeartbeatFailed, got %v",
			err,
		)
	}

	if err := session.Err(); !errors.Is(err, pingErr) {
		t.Fatalf(
			"expected original ping error, got %v",
			err,
		)
	}

	select {
	case <-transport.closed:
		// Transporte fechado.

	default:
		t.Fatal("transport was not closed")
	}

	if err := session.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
}
