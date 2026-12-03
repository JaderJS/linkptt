package application

import "errors"

var (
	ErrMissingTransport = errors.New(
		"terminal: missing transport",
	)

	ErrInvalidContext = errors.New(
		"terminal: invalid context",
	)

	ErrSessionClosed = errors.New(
		"terminal: session closed",
	)

	ErrUnexpectedResponse = errors.New(
		"terminal: unexpected response",
	)

	ErrControlEventBufferFull = errors.New(
		"terminal: control event buffer full",
	)

	ErrInvalidAudioFrame = errors.New(
		"terminal: invalid audio frame",
	)
	ErrUnsupportedMessageType = errors.New(
		"terminal: unsupported transport message type",
	)
)

type RemoteError struct {
	Code      string
	Message   string
	Retryable bool
}

func (e *RemoteError) Error() string {
	return e.Code + ": " + e.Message
}
