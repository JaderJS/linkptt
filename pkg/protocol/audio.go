package protocol

import (
	"encoding/binary"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	// AudioHeaderSize é o tamanho do cabeçalho legado V1.
	AudioHeaderSize = 18

	// AudioV2HeaderSize inclui o campo de tamanho do RoomID.
	AudioV2HeaderSize = 19

	MaxAudioPayloadSize = 1<<16 - 1

	// Limite em bytes, não em caracteres.
	MaxAudioRoomIDLength = 128

	// Maior pacote possível no formato V2.
	MaxAudioMessageSize = AudioV2HeaderSize +
		MaxAudioRoomIDLength +
		MaxAudioPayloadSize

	AudioProtocolVersionV1 uint8 = 1
	AudioProtocolVersionV2 uint8 = 2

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
	RoomID    string
	Flags     AudioFlags
	Sequence  uint32
	Timestamp uint32
	Payload   []byte
}

// EncodeAudioFrame serializa um frame de áudio.
//
// RoomID vazio: formato V1, para compatibilidade.
// RoomID preenchido: formato V2, com identificação da sala.
func EncodeAudioFrame(frame AudioFrame) ([]byte, error) {
	if err := validateAudioFrame(frame); err != nil {
		return nil, err
	}

	if frame.RoomID == "" {
		return encodeAudioFrameV1(frame), nil
	}

	return encodeAudioFrameV2(frame), nil
}

func validateAudioFrame(frame AudioFrame) error {
	payloadLength := len(frame.Payload)

	if payloadLength == 0 || payloadLength > MaxAudioPayloadSize {
		return ErrInvalidAudioPayloadLength
	}

	if frame.Flags & ^supportedAudioFlags != 0 {
		return ErrInvalidAudioFlags
	}

	if frame.RoomID != "" {
		return validateAudioRoomID(frame.RoomID)
	}

	return nil
}

func validateAudioRoomID(roomID string) error {
	if roomID == "" ||
		strings.TrimSpace(roomID) != roomID ||
		len(roomID) > MaxAudioRoomIDLength ||
		!utf8.ValidString(roomID) {
		return ErrInvalidAudioRoomID
	}

	return nil
}

func encodeAudioFrameV1(frame AudioFrame) []byte {
	packet := make([]byte, AudioHeaderSize+len(frame.Payload))

	writeAudioHeader(
		packet,
		AudioProtocolVersionV1,
		frame,
	)

	copy(packet[AudioHeaderSize:], frame.Payload)

	return packet
}

func encodeAudioFrameV2(frame AudioFrame) []byte {
	roomIDLength := len(frame.RoomID)

	payloadOffset := AudioV2HeaderSize + roomIDLength

	packet := make([]byte, payloadOffset+len(frame.Payload))

	writeAudioHeader(
		packet,
		AudioProtocolVersionV2,
		frame,
	)

	packet[18] = byte(roomIDLength)

	copy(
		packet[AudioV2HeaderSize:payloadOffset],
		frame.RoomID,
	)

	copy(
		packet[payloadOffset:],
		frame.Payload,
	)

	return packet
}

func writeAudioHeader(
	packet []byte,
	version uint8,
	frame AudioFrame,
) {
	copy(packet[0:4], audioMagic[:])

	packet[4] = version
	packet[5] = audioPacketTypeOpus

	binary.BigEndian.PutUint16(
		packet[6:8],
		uint16(frame.Flags),
	)

	binary.BigEndian.PutUint32(
		packet[8:12],
		frame.Sequence,
	)

	binary.BigEndian.PutUint32(
		packet[12:16],
		frame.Timestamp,
	)

	binary.BigEndian.PutUint16(
		packet[16:18],
		uint16(len(frame.Payload)),
	)
}

// DecodeAudioFrame interpreta pacotes V1 e V2.
//
// Em V1, RoomID permanece vazio.
// Em V2, RoomID é preenchido.
//
// Payload referencia o buffer original recebido. O chamador não deve
// modificar ou reutilizar esse buffer enquanto o payload estiver em uso.
func DecodeAudioFrame(packet []byte) (AudioFrame, error) {
	if len(packet) < AudioHeaderSize {
		return AudioFrame{}, fmt.Errorf(
			"%w: header is incomplete",
			ErrInvalidAudioFrame,
		)
	}

	if packet[0] != audioMagic[0] ||
		packet[1] != audioMagic[1] ||
		packet[2] != audioMagic[2] ||
		packet[3] != audioMagic[3] {
		return AudioFrame{}, fmt.Errorf(
			"%w: invalid magic",
			ErrInvalidAudioFrame,
		)
	}

	switch packet[4] {
	case AudioProtocolVersionV1:
		return decodeAudioFrameV1(packet)

	case AudioProtocolVersionV2:
		return decodeAudioFrameV2(packet)

	default:
		return AudioFrame{}, fmt.Errorf(
			"%w: unsupported audio version %d",
			ErrUnsupportedProtocolVersion,
			packet[4],
		)
	}
}

func decodeAudioHeader(
	packet []byte,
) (
	flags AudioFlags,
	sequence uint32,
	timestamp uint32,
	payloadLength int,
	err error,
) {
	if packet[5] != audioPacketTypeOpus {
		err = fmt.Errorf(
			"%w: unsupported packet type %d",
			ErrInvalidAudioFrame,
			packet[5],
		)

		return
	}

	flags = AudioFlags(
		binary.BigEndian.Uint16(packet[6:8]),
	)

	if flags & ^supportedAudioFlags != 0 {
		err = ErrInvalidAudioFlags
		return
	}

	sequence = binary.BigEndian.Uint32(packet[8:12])
	timestamp = binary.BigEndian.Uint32(packet[12:16])

	payloadLength = int(
		binary.BigEndian.Uint16(packet[16:18]),
	)

	if payloadLength == 0 || payloadLength > MaxAudioPayloadSize {
		err = ErrInvalidAudioPayloadLength
		return
	}

	return
}

func decodeAudioFrameV1(
	packet []byte,
) (AudioFrame, error) {
	flags, sequence, timestamp, payloadLength, err :=
		decodeAudioHeader(packet)

	if err != nil {
		return AudioFrame{}, err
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

func decodeAudioFrameV2(
	packet []byte,
) (AudioFrame, error) {
	if len(packet) < AudioV2HeaderSize {
		return AudioFrame{}, fmt.Errorf(
			"%w: V2 header is incomplete",
			ErrInvalidAudioFrame,
		)
	}

	flags, sequence, timestamp, payloadLength, err :=
		decodeAudioHeader(packet)

	if err != nil {
		return AudioFrame{}, err
	}

	roomIDLength := int(packet[18])

	if roomIDLength == 0 ||
		roomIDLength > MaxAudioRoomIDLength {
		return AudioFrame{}, ErrInvalidAudioRoomID
	}

	payloadOffset := AudioV2HeaderSize + roomIDLength

	if len(packet) < payloadOffset {
		return AudioFrame{}, fmt.Errorf(
			"%w: RoomID is incomplete",
			ErrInvalidAudioFrame,
		)
	}

	roomID := string(packet[AudioV2HeaderSize:payloadOffset])

	if err := validateAudioRoomID(roomID); err != nil {
		return AudioFrame{}, err
	}

	expectedLength := payloadOffset + payloadLength

	if len(packet) != expectedLength {
		return AudioFrame{}, fmt.Errorf(
			"%w: expected %d bytes, received %d",
			ErrInvalidAudioFrame,
			expectedLength,
			len(packet),
		)
	}

	return AudioFrame{
		RoomID:    roomID,
		Flags:     flags,
		Sequence:  sequence,
		Timestamp: timestamp,
		Payload:   packet[payloadOffset:],
	}, nil
}
