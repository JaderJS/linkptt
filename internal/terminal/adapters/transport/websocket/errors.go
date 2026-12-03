package websocket

import "errors"

var (
	ErrInvalidContext = errors.New(
		"terminal websocket: invalid context",
	)

	ErrInvalidEndpoint = errors.New(
		"terminal websocket: invalid endpoint",
	)

	ErrDialFailed = errors.New(
		"terminal websocket: dial failed",
	)

	ErrClientUnavailable = errors.New(
		"terminal websocket: client unavailable",
	)

	ErrUnsupportedMessageType = errors.New(
		"terminal websocket: unsupported message type",
	)

	ErrInvalidControlMessage = errors.New(
		"terminal websocket: invalid control message",
	)

	ErrInvalidAudioPacket = errors.New(
		"terminal websocket: invalid audio packet",
	)
)
