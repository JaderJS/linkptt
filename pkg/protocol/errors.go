package protocol

import "errors"

var (
	ErrInvalidAudioFrame          = errors.New("Invalid audio frame")
	ErrInvalidControlMessage      = errors.New("Invalid control message")
	ErrUnsupportedProtocolVersion = errors.New("Unsupported protocol version")
	ErrInvalidAudioFlags          = errors.New("Invalid audio flags")
	ErrInvalidAudioPayloadLength  = errors.New("Invalid audio payload length")
	ErrMissingControlPayload      = errors.New("missing control payload")
	ErrControlMessageTooLarge     = errors.New("Control message too large")
	ErrInvalidAudioRoomID         = errors.New("Invalid audio RoomID")
)
