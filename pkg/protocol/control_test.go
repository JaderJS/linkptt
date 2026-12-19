package protocol

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestControlMessageRoundTrip(t *testing.T) {
	wantPayload := PTTRequest{
		RoomID: "room-001",
	}

	message, err := NewControlMessage(
		ControlTypePTTRequest,
		"request-001",
		wantPayload,
	)

	if err != nil {
		t.Fatalf("NewControlMessage() error = %v", err)
	}

	encoded, err := EncodeControlMessage(message)
	if err != nil {
		t.Fatalf("EncodeControlMessage() error = %v", err)
	}

	decoded, err := DecodeControlMessage(encoded)
	if err != nil {
		t.Fatalf("DecodeControlMessage() error = %v", err)
	}

	if decoded.Version != CurrentProtocolVersion {
		t.Errorf(
			"Version = %d, want %d",
			decoded.Version,
			CurrentProtocolVersion,
		)
	}

	if decoded.Type != ControlTypePTTRequest {
		t.Errorf(
			"Type = %s, want %s",
			decoded.Type,
			ControlTypePTTRequest,
		)
	}

	if decoded.RequestID != "request-001" {
		t.Errorf(
			"RequestID = %s, want request-001",
			decoded.RequestID,
		)
	}

	var gotPayload PTTRequest

	if err := decoded.DecodePayload(&gotPayload); err != nil {
		t.Fatalf("DecodePayload() error = %v", err)
	}

	if gotPayload != wantPayload {
		t.Errorf(
			"Payload = %+v, want %+v",
			gotPayload,
			wantPayload,
		)
	}
}

func TestNewControlMessageRejectsEmptyType(t *testing.T) {
	_, err := NewControlMessage(
		"",
		"",
		PTTRequest{},
	)

	if !errors.Is(err, ErrInvalidControlMessage) {
		t.Fatalf("expected ErrInvalidControlMessage, got %v", err)
	}
}

func TestDecodeControlMessageRejectsInvalidVersion(t *testing.T) {
	data := []byte(`{
		"version": 99,
		"type": "ptt.request",
		"payload": {
			"room_id": "room-001"
		}
	}`)

	_, err := DecodeControlMessage(data)

	if !errors.Is(err, ErrUnsupportedProtocolVersion) {
		t.Fatalf(
			"expected ErrUnsupportedProtocolVersion, got %v",
			err,
		)
	}
}

func TestDecodeControlMessageRejectsEmptyType(t *testing.T) {
	data := []byte(`{
		"version": 1,
		"type": "",
		"payload": {}
	}`)

	_, err := DecodeControlMessage(data)

	if !errors.Is(err, ErrInvalidControlMessage) {
		t.Fatalf("expected ErrInvalidControlMessage, got %v", err)
	}
}

func TestDecodeControlMessageRejectsInvalidJSON(t *testing.T) {
	data := []byte(`{"version":`)

	_, err := DecodeControlMessage(data)

	if !errors.Is(err, ErrInvalidControlMessage) {
		t.Fatalf("expected ErrInvalidControlMessage, got %v", err)
	}
}

func TestDecodeControlMessageRejectsOversizedMessage(t *testing.T) {
	data := make([]byte, MAX_CONTROL_MESSAGE_SIZE+1)

	_, err := DecodeControlMessage(data)

	if !errors.Is(err, ErrControlMessageTooLarge) {
		t.Fatalf("expected ErrControlMessageTooLarge, got %v", err)
	}
}

func TestDecodePayloadRejectsMissingPayload(t *testing.T) {
	message := ControlMessage{
		Version: CurrentProtocolVersion,
		Type:    ControlTypePTTRequest,
	}

	var payload PTTRequest

	err := message.DecodePayload(&payload)

	if !errors.Is(err, ErrMissingControlPayload) {
		t.Fatalf("expected ErrMissingControlPayload, got %v", err)
	}
}

func TestDecodeControlMessageAllowsUnknownTypes(t *testing.T) {
	data := []byte(`{
		"version": 1,
		"type": "future.extension",
		"payload": {}
	}`)

	message, err := DecodeControlMessage(data)

	if err != nil {
		t.Fatalf("expected unknown type to be accepted, got %v", err)
	}

	if message.Type != ControlMessageType("future.extension") {
		t.Errorf("unexpected message type: %s", message.Type)
	}
}

func TestControlMessageTypes(t *testing.T) {
	tests := []struct {
		name string
		got  ControlMessageType
		want string
	}{
		{"room join", ControlTypeRoomJoin, "room.join"},
		{"room joined", ControlTypeRoomJoined, "room.joined"},
		{"room leave", ControlTypeRoomLeave, "room.leave"},
		{"room left", ControlTypeRoomLeft, "room.left"},
		{"room access list", ControlTypeRoomAccessList, "room.access.list"},
		{"room access listed", ControlTypeRoomAccessListed, "room.access.listed"},
		{"participant joined", ControlTypeRoomParticipantJoined, "room.participant_joined"},
		{"participant left", ControlTypeRoomParticipantLeft, "room.participant_left"},
		{"ptt request", ControlTypePTTRequest, "ptt.request"},
		{"ptt granted", ControlTypePTTGranted, "ptt.granted"},
		{"ptt denied", ControlTypePTTDenied, "ptt.denied"},
		{"ptt renew", ControlTypePTTRenew, "ptt.renew"},
		{"ptt renewed", ControlTypePTTRenewed, "ptt.renewed"},
		{"ptt release", ControlTypePTTRelease, "ptt.release"},
		{"ptt released", ControlTypePTTReleased, "ptt.released"},
		{"ptt expired", ControlTypePTTExpired, "ptt.expired"},
		{"error", ControlTypeError, "error"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if string(tt.got) != tt.want {
				t.Fatalf("got %q, want %q", tt.got, tt.want)
			}
		})
	}
}

func TestPTTRenewControlMessageRoundTrip(t *testing.T) {
	wantPayload := PTTRenewRequest{
		RoomID:  "room-001",
		LeaseID: "lease-001",
	}

	message, err := NewControlMessage(
		ControlTypePTTRenew,
		"request-001",
		wantPayload,
	)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := EncodeControlMessage(message)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := DecodeControlMessage(encoded)
	if err != nil {
		t.Fatal(err)
	}

	if decoded.Type != ControlTypePTTRenew {
		t.Fatalf("unexpected type: %s", decoded.Type)
	}

	if decoded.RequestID != "request-001" {
		t.Fatalf("unexpected request ID: %s", decoded.RequestID)
	}

	var gotPayload PTTRenewRequest

	if err := decoded.DecodePayload(&gotPayload); err != nil {
		t.Fatal(err)
	}

	if gotPayload != wantPayload {
		t.Fatalf("payload = %+v, want %+v", gotPayload, wantPayload)
	}
}

func TestRoomJoinedControlMessageRoundTrip(t *testing.T) {
	wantPayload := RoomJoined{
		RoomID:        "room-001",
		ParticipantID: "terminal-001",
		Participants: []RoomJoinedParticipant{
			{
				ParticipantID: "terminal-001",
			},
			{
				ParticipantID: "terminal-002",
			},
		},
		Floor: &RoomJoinedFloor{
			ParticipantID: "terminal-002",
			LeaseID:       "lease-001",
			ExpiresAt: time.Date(
				2026, time.December, 11,
				14, 30, 0, 0, time.UTC,
			),
		},
	}

	message, err := NewControlMessage(
		ControlTypeRoomJoined,
		"request-001",
		wantPayload,
	)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := EncodeControlMessage(message)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := DecodeControlMessage(encoded)
	if err != nil {
		t.Fatal(err)
	}

	var gotPayload RoomJoined

	if err := decoded.DecodePayload(&gotPayload); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(gotPayload, wantPayload) {
		t.Fatalf(
			"payload = %+v, want %+v",
			gotPayload,
			wantPayload,
		)
	}
}

func TestRoomAccessListedControlMessageRoundTrip(t *testing.T) {
	wantPayload := RoomAccessListed{
		RoomIDs: []string{
			"4f5ead47-6cdf-4291-aeda-dd7a79c73816",
			"a8648627-873f-4b2e-965b-06b122727136",
		},
	}

	message, err := NewControlMessage(
		ControlTypeRoomAccessListed,
		"request-001",
		wantPayload,
	)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := EncodeControlMessage(message)
	if err != nil {
		t.Fatal(err)
	}

	decoded, err := DecodeControlMessage(encoded)
	if err != nil {
		t.Fatal(err)
	}

	if decoded.Type != ControlTypeRoomAccessListed {
		t.Fatalf(
			"Type = %s, want %s",
			decoded.Type,
			ControlTypeRoomAccessListed,
		)
	}

	var gotPayload RoomAccessListed

	if err := decoded.DecodePayload(&gotPayload); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(gotPayload, wantPayload) {
		t.Fatalf(
			"Payload = %+v, want %+v",
			gotPayload,
			wantPayload,
		)
	}
}
