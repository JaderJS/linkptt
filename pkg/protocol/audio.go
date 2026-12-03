package protocol

import (
	"encoding/binary"
	"fmt"
)

const (
	AudioHeaderSize = 18

	MaxAudioPayloadSize = 1<<16 - 1

	audioPacketTypeOpus uint8 = 1
)

var audioMagic = [4]byte{
	'L', 'P', 'T', 'T',
}

type AudioFlags uint16

const (
	AudioFlagTalkspurtStart AudioFlags = 1 << iota
	AudioFlagTalkspurtEnd
)

const supportedAudioFlags = AudioFlagTalkspurtStart | AudioFlagTalkspurtEnd

type AudioFrame struct {
	Flags     AudioFlags
	Sequence  uint32
	Timestamp uint32
	Payload   []byte
}

// EncodeAudioFrame serializes an AudioFrame into the LinkPTT binary format.
func EncodeAudioFrame(frame AudioFrame) ([]byte, error) {
	payloadLength := len(frame.Payload)

	if payloadLength == 0 || payloadLength > MaxAudioPayloadSize {
		return nil, ErrInvalidAudioPayloadLength
	}

	if frame.Flags & ^supportedAudioFlags != 0 {
		return nil, ErrInvalidAudioFlags
	}

	packet := make([]byte, AudioHeaderSize+payloadLength)

	// Magic: bytes 0-3.
	copy(packet[0:4], audioMagic[:])

	// Protocol version: byte 4.
	packet[4] = CurrentProtocolVersion

	// Packet type: byte 5.
	packet[5] = audioPacketTypeOpus

	// Flags: bytes 6-7.
	binary.BigEndian.PutUint16(
		packet[6:8],
		uint16(frame.Flags),
	)

	// Sequence: bytes 8-11.
	binary.BigEndian.PutUint32(
		packet[8:12],
		frame.Sequence,
	)

	// Timestamp: bytes 12-15.
	binary.BigEndian.PutUint32(
		packet[12:16],
		frame.Timestamp,
	)

	// Payload length: bytes 16-17.
	binary.BigEndian.PutUint16(
		packet[16:18],
		uint16(payloadLength),
	)

	// Opus payload: bytes 18 onwards.
	copy(packet[AudioHeaderSize:], frame.Payload)

	return packet, nil
}

// DecodeAudioFrame parses a binary packet into an AudioFrame.
//
// Payload references the original packet buffer. The caller must not
// modify or reuse that buffer while the decoded payload is still needed.
func DecodeAudioFrame(packet []byte) (AudioFrame, error) {
	if len(packet) < AudioHeaderSize {
		return AudioFrame{}, fmt.Errorf(
			"%w: header is incomplete",
			ErrInvalidAudioFrame,
		)
	}

	// Validate magic.
	if packet[0] != audioMagic[0] ||
		packet[1] != audioMagic[1] ||
		packet[2] != audioMagic[2] ||
		packet[3] != audioMagic[3] {
		return AudioFrame{}, fmt.Errorf(
			"%w: invalid magic",
			ErrInvalidAudioFrame,
		)
	}

	// Validate protocol version.
	if packet[4] != CurrentProtocolVersion {
		return AudioFrame{}, fmt.Errorf(
			"%w: got %d, expected %d",
			ErrUnsupportedProtocolVersion,
			packet[4],
			CurrentProtocolVersion,
		)
	}

	// Validate packet type.
	if packet[5] != audioPacketTypeOpus {
		return AudioFrame{}, fmt.Errorf(
			"%w: unsupported packet type %d",
			ErrInvalidAudioFrame,
			packet[5],
		)
	}

	// Read and validate flags.
	flags := AudioFlags(
		binary.BigEndian.Uint16(packet[6:8]),
	)

	if flags & ^supportedAudioFlags != 0 {
		return AudioFrame{}, ErrInvalidAudioFlags
	}

	// Read sequence and timestamp.
	sequence := binary.BigEndian.Uint32(packet[8:12])
	timestamp := binary.BigEndian.Uint32(packet[12:16])

	// Read payload length.
	payloadLength := int(
		binary.BigEndian.Uint16(packet[16:18]),
	)

	if payloadLength == 0 || payloadLength > MaxAudioPayloadSize {
		return AudioFrame{}, ErrInvalidAudioPayloadLength
	}

	expectedLength := AudioHeaderSize + payloadLength

	if len(packet) != expectedLength {
		return AudioFrame{}, fmt.Errorf(
			"%w: expected %d bytes, received %d",
			ErrInvalidAudioFrame,
			expectedLength,
			len(packet),
		)
	}

	return AudioFrame{
		Flags:     flags,
		Sequence:  sequence,
		Timestamp: timestamp,
		Payload:   packet[AudioHeaderSize:],
	}, nil
}
