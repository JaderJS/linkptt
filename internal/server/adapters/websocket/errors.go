package websocket

import "errors"

var (
	ErrInvalidContext         = errors.New("websocket: invalid context")
	ErrMissingSessionHandler  = errors.New("websocket: missing session handler")
	ErrInvalidMessageLimit    = errors.New("websocket: invalid message limit")
	ErrInvalidOriginPattern   = errors.New("websocket: invalid origin pattern")
	ErrConnectionUnavailable  = errors.New("websocket: connection unavailable")
	ErrUnsupportedMessageType = errors.New("websocket: unsupported message type")
	ErrOutboundQueueFull      = errors.New("websocket: outbound queue is full")

	ErrAudioHubUnavailable = errors.New(
		"websocket: audio hub unavailable",
	)
	ErrAudioHubInvalidRoomID = errors.New(
		"websocket: audio hub requires a room ID",
	)

	ErrAudioHubInvalidParticipantID = errors.New(
		"websocket: audio hub requires a participant ID",
	)

	ErrAudioHubInvalidConnection = errors.New(
		"websocket: invalid audio connection",
	)

	ErrAudioHubParticipantAlreadyRegistered = errors.New(
		"websocket: participant already registered in audio hub",
	)

	ErrAudioHubParticipantNotRegistered = errors.New(
		"websocket: participant not registered in audio hub",
	)

	ErrAudioHubInvalidPacket = errors.New(
		"websocket: invalid audio packet",
	)

	ErrAudioNotAuthorized = errors.New(
		"websocket: audio transmission not authorized",
	)

	ErrInvalidAudioPacket = errors.New(
		"websocket: invalid audio packet",
	)

	ErrAudioHandlerUnavailable = errors.New(
		"websocket: audio handler unavailable",
	)
	ErrAudioRoomMismatch = errors.New(
		"websocket: audio packet room does not match routing room",
	)
	ErrMissingIdentity = errors.New("missing identity")
)
