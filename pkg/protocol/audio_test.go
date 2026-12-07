package protocol

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"
)

func TestAudioFrameRoundTrip(t *testing.T) {
	want := AudioFrame{
		Flags:     AudioFlagTalkspurtStart,
		Sequence:  42,
		Timestamp: 960,
		Payload:   []byte{0x01, 0x02, 0x03, 0x04},
	}

	encoded, err := EncodeAudioFrame(want)
	if err != nil {
		t.Fatalf("EncodeAudioFrame() error = %v", err)
	}

	got, err := DecodeAudioFrame(encoded)
	if err != nil {
		t.Fatalf("DecodeAudioFrame() error = %v", err)
	}

	if got.Flags != want.Flags {
		t.Errorf("Flags = %v, want %v", got.Flags, want.Flags)
	}

	if got.Sequence != want.Sequence {
		t.Errorf("Sequence = %d, want %d", got.Sequence, want.Sequence)
	}

	if got.Timestamp != want.Timestamp {
		t.Errorf("Timestamp = %d, want %d", got.Timestamp, want.Timestamp)
	}

	if !bytes.Equal(got.Payload, want.Payload) {
		t.Errorf("Payload = %v, want %v", got.Payload, want.Payload)
	}
}

func TestEncodeAudioFrameRejectsInvalidPayload(t *testing.T) {
	tests := []struct {
		name    string
		payload []byte
	}{
		{
			name:    "empty payload",
			payload: nil,
		},
		{
			name: "payload too large",
			payload: make(
				[]byte,
				MaxAudioPayloadSize+1,
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := EncodeAudioFrame(AudioFrame{
				Payload: tt.payload,
			})

			if !errors.Is(err, ErrInvalidAudioPayloadLength) {
				t.Fatalf(
					"expected ErrInvalidAudioPayloadLength, got %v",
					err,
				)
			}
		})
	}
}

func TestEncodeAudioFrameRejectsUnknownFlags(t *testing.T) {
	_, err := EncodeAudioFrame(AudioFrame{
		Flags:   1 << 10,
		Payload: []byte{0x01},
	})

	if !errors.Is(err, ErrInvalidAudioFlags) {
		t.Fatalf("expected ErrInvalidAudioFlags, got %v", err)
	}
}

func TestDecodeAudioFrameRejectsMalformedPackets(t *testing.T) {
	validPacket, err := EncodeAudioFrame(AudioFrame{
		Sequence: 1,
		Payload:  []byte{0x01, 0x02, 0x03},
	})

	if err != nil {
		t.Fatalf("EncodeAudioFrame() error = %v", err)
	}

	tests := []struct {
		name    string
		mutate  func([]byte)
		wantErr error
	}{
		{
			name: "invalid magic",
			mutate: func(packet []byte) {
				packet[0] = 'X'
			},
			wantErr: ErrInvalidAudioFrame,
		},
		{
			name: "unsupported version",
			mutate: func(packet []byte) {
				packet[4] = 99
			},
			wantErr: ErrUnsupportedProtocolVersion,
		},
		{
			name: "unsupported packet type",
			mutate: func(packet []byte) {
				packet[5] = 99
			},
			wantErr: ErrInvalidAudioFrame,
		},
		{
			name: "invalid flags",
			mutate: func(packet []byte) {
				packet[7] |= 0x80
			},
			wantErr: ErrInvalidAudioFlags,
		},
		{
			name: "zero payload length",
			mutate: func(packet []byte) {
				binary.BigEndian.PutUint16(packet[16:18], 0)
			},
			wantErr: ErrInvalidAudioPayloadLength,
		},
		{
			name: "payload length mismatch",
			mutate: func(packet []byte) {
				binary.BigEndian.PutUint16(packet[16:18], 10)
			},
			wantErr: ErrInvalidAudioFrame,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packet := bytes.Clone(validPacket)

			tt.mutate(packet)

			_, err := DecodeAudioFrame(packet)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"expected %v, got %v",
					tt.wantErr,
					err,
				)
			}
		})
	}
}

func TestDecodeAudioFrameRejectsIncompleteHeader(t *testing.T) {
	_, err := DecodeAudioFrame([]byte{0x01, 0x02})

	if !errors.Is(err, ErrInvalidAudioFrame) {
		t.Fatalf("expected ErrInvalidAudioFrame, got %v", err)
	}
}

func TestDecodeAudioFramePayloadReferencesOriginalBuffer(t *testing.T) {
	packet, err := EncodeAudioFrame(AudioFrame{
		Payload: []byte{0x01, 0x02, 0x03},
	})

	if err != nil {
		t.Fatal(err)
	}

	frame, err := DecodeAudioFrame(packet)
	if err != nil {
		t.Fatal(err)
	}

	packet[AudioHeaderSize] = 0xFF

	if frame.Payload[0] != 0xFF {
		t.Fatal("expected payload to reference original buffer")
	}
}

func TestAudioFrameV2RoundTrip(t *testing.T) {
	want := AudioFrame{
		RoomID:    "room-001",
		Flags:     AudioFlagTalkspurtStart,
		Sequence:  42,
		Timestamp: 960,
		Payload:   []byte{0x01, 0x02, 0x03, 0x04},
	}

	encoded, err := EncodeAudioFrame(want)
	if err != nil {
		t.Fatalf("EncodeAudioFrame() error = %v", err)
	}

	if encoded[4] != AudioProtocolVersionV2 {
		t.Fatalf(
			"audio version = %d, want %d",
			encoded[4],
			AudioProtocolVersionV2,
		)
	}

	if int(encoded[18]) != len(want.RoomID) {
		t.Fatalf(
			"RoomID length = %d, want %d",
			encoded[18],
			len(want.RoomID),
		)
	}

	got, err := DecodeAudioFrame(encoded)
	if err != nil {
		t.Fatalf("DecodeAudioFrame() error = %v", err)
	}

	if got.RoomID != want.RoomID {
		t.Errorf("RoomID = %q, want %q", got.RoomID, want.RoomID)
	}

	if got.Flags != want.Flags {
		t.Errorf("Flags = %v, want %v", got.Flags, want.Flags)
	}

	if got.Sequence != want.Sequence {
		t.Errorf("Sequence = %d, want %d", got.Sequence, want.Sequence)
	}

	if got.Timestamp != want.Timestamp {
		t.Errorf("Timestamp = %d, want %d", got.Timestamp, want.Timestamp)
	}

	if !bytes.Equal(got.Payload, want.Payload) {
		t.Errorf("Payload = %v, want %v", got.Payload, want.Payload)
	}
}

func TestEncodeAudioFrameRejectsInvalidRoomID(t *testing.T) {
	tests := []struct {
		name   string
		roomID string
	}{
		{
			name:   "leading whitespace",
			roomID: " room-001",
		},
		{
			name:   "trailing whitespace",
			roomID: "room-001 ",
		},
		{
			name:   "too long",
			roomID: strings.Repeat("a", MaxAudioRoomIDLength+1),
		},
		{
			name:   "invalid UTF-8",
			roomID: string([]byte{0xff, 0xfe}),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := EncodeAudioFrame(AudioFrame{
				RoomID:  tt.roomID,
				Payload: []byte{0x01},
			})

			if !errors.Is(err, ErrInvalidAudioRoomID) {
				t.Fatalf(
					"expected ErrInvalidAudioRoomID, got %v",
					err,
				)
			}
		})
	}
}

func TestDecodeAudioFrameV2RejectsInvalidRoomID(t *testing.T) {
	validPacket, err := EncodeAudioFrame(AudioFrame{
		RoomID:  "room-001",
		Payload: []byte{0x01, 0x02},
	})
	if err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		mutate func([]byte)
	}{
		{
			name: "empty RoomID",
			mutate: func(packet []byte) {
				packet[18] = 0
			},
		},
		{
			name: "RoomID too long",
			mutate: func(packet []byte) {
				packet[18] = MaxAudioRoomIDLength + 1
			},
		},
		{
			name: "invalid UTF-8 RoomID",
			mutate: func(packet []byte) {
				packet[19] = 0xff
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			packet := bytes.Clone(validPacket)
			tt.mutate(packet)

			_, err := DecodeAudioFrame(packet)

			if !errors.Is(err, ErrInvalidAudioRoomID) {
				t.Fatalf(
					"expected ErrInvalidAudioRoomID, got %v",
					err,
				)
			}
		})
	}
}

func TestDecodeAudioFrameV2PayloadReferencesOriginalBuffer(t *testing.T) {
	packet, err := EncodeAudioFrame(AudioFrame{
		RoomID:  "room-001",
		Payload: []byte{0x01, 0x02, 0x03},
	})
	if err != nil {
		t.Fatal(err)
	}

	frame, err := DecodeAudioFrame(packet)
	if err != nil {
		t.Fatal(err)
	}

	payloadOffset := AudioV2HeaderSize + len(frame.RoomID)

	packet[payloadOffset] = 0xff

	if frame.Payload[0] != 0xff {
		t.Fatal("expected payload to reference original buffer")
	}
}
