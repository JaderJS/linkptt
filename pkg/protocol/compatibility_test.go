package protocol

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"testing"
)

type wireCompatibilityFixture struct {
	Control struct {
		Encoded string `json:"encoded"`
	} `json:"control"`
	AudioV1 audioCompatibilityFixture `json:"audio_v1"`
	AudioV2 audioCompatibilityFixture `json:"audio_v2"`
}

type audioCompatibilityFixture struct {
	Hex        string `json:"hex"`
	RoomID     string `json:"room_id"`
	Flags      uint16 `json:"flags"`
	Sequence   uint32 `json:"sequence"`
	Timestamp  uint32 `json:"timestamp"`
	PayloadHex string `json:"payload_hex"`
}

func loadWireCompatibilityFixture(t *testing.T) wireCompatibilityFixture {
	t.Helper()

	data, err := os.ReadFile("testdata/compatibility.json")
	if err != nil {
		t.Fatalf("read compatibility fixture: %v", err)
	}

	var fixture wireCompatibilityFixture
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode compatibility fixture: %v", err)
	}

	return fixture
}

func TestWireCompatibilityControlFixture(t *testing.T) {
	fixture := loadWireCompatibilityFixture(t)

	message, err := DecodeControlMessage([]byte(fixture.Control.Encoded))
	if err != nil {
		t.Fatalf("DecodeControlMessage() error = %v", err)
	}

	if message.Version != CurrentProtocolVersion {
		t.Fatalf("Version = %d, want %d", message.Version, CurrentProtocolVersion)
	}
	if message.Type != ControlTypePTTRequest {
		t.Fatalf("Type = %q, want %q", message.Type, ControlTypePTTRequest)
	}
	if message.RequestID != "request-001" {
		t.Fatalf("RequestID = %q, want request-001", message.RequestID)
	}

	var payload PTTRequest
	if err := message.DecodePayload(&payload); err != nil {
		t.Fatalf("DecodePayload() error = %v", err)
	}
	if payload.RoomID != "room-001" {
		t.Fatalf("RoomID = %q, want room-001", payload.RoomID)
	}

	encoded, err := EncodeControlMessage(message)
	if err != nil {
		t.Fatalf("EncodeControlMessage() error = %v", err)
	}
	if string(encoded) != fixture.Control.Encoded {
		t.Fatalf("encoded control message = %s, want %s", encoded, fixture.Control.Encoded)
	}
}

func TestWireCompatibilityAudioFixtures(t *testing.T) {
	fixture := loadWireCompatibilityFixture(t)

	tests := []struct {
		name  string
		frame audioCompatibilityFixture
	}{
		{name: "V1", frame: fixture.AudioV1},
		{name: "V2", frame: fixture.AudioV2},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			packet, err := hex.DecodeString(test.frame.Hex)
			if err != nil {
				t.Fatalf("decode fixture hex: %v", err)
			}

			wantPayload, err := hex.DecodeString(test.frame.PayloadHex)
			if err != nil {
				t.Fatalf("decode payload hex: %v", err)
			}

			decoded, err := DecodeAudioFrame(packet)
			if err != nil {
				t.Fatalf("DecodeAudioFrame() error = %v", err)
			}

			if decoded.RoomID != test.frame.RoomID {
				t.Errorf("RoomID = %q, want %q", decoded.RoomID, test.frame.RoomID)
			}
			if uint16(decoded.Flags) != test.frame.Flags {
				t.Errorf("Flags = %d, want %d", decoded.Flags, test.frame.Flags)
			}
			if decoded.Sequence != test.frame.Sequence {
				t.Errorf("Sequence = %d, want %d", decoded.Sequence, test.frame.Sequence)
			}
			if decoded.Timestamp != test.frame.Timestamp {
				t.Errorf("Timestamp = %d, want %d", decoded.Timestamp, test.frame.Timestamp)
			}
			if !bytes.Equal(decoded.Payload, wantPayload) {
				t.Errorf("Payload = %x, want %x", decoded.Payload, wantPayload)
			}

			encoded, err := EncodeAudioFrame(decoded)
			if err != nil {
				t.Fatalf("EncodeAudioFrame() error = %v", err)
			}
			if !bytes.Equal(encoded, packet) {
				t.Fatalf("encoded frame = %x, want %x", encoded, packet)
			}
		})
	}
}
