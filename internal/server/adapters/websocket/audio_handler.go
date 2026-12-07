package websocket

import (
	"context"
	"errors"
	"fmt"
	"strings"

	coderws "github.com/coder/websocket"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

type AudioAuthorizationExecutor interface {
	Execute(
		ctx context.Context,
		command application.AuthorizeAudioCommand,
	) (application.AuthorizeAudioResult, error)
}

type AudioRecordingWriter interface {
	WriteFrame(
		ctx context.Context,
		roomID string,
		participantID string,
		leaseID string,
		frame protocol.AudioFrame,
	) error
}

type AudioHandler struct {
	authorize  AudioAuthorizationExecutor
	hub        *AudioHub
	recordings AudioRecordingWriter
}

func NewAudioHandler(
	authorize AudioAuthorizationExecutor,
	hub *AudioHub,
	recordingWriters ...AudioRecordingWriter,
) (*AudioHandler, error) {
	if authorize == nil || hub == nil {
		return nil, application.ErrMissingDependency
	}

	if len(recordingWriters) > 1 {
		return nil, fmt.Errorf(
			"websocket: only one recording writer is supported",
		)
	}

	var recordings AudioRecordingWriter

	if len(recordingWriters) == 1 {
		recordings = recordingWriters[0]
	}

	return &AudioHandler{
		authorize:  authorize,
		hub:        hub,
		recordings: recordings,
	}, nil
}

func (h *AudioHandler) Register(
	roomID string,
	participantID string,
	connection *Connection,
) error {
	if h == nil || h.hub == nil {
		return ErrAudioHubUnavailable
	}

	return h.hub.Register(
		roomID,
		participantID,
		connection,
	)
}

func (h *AudioHandler) Unregister(
	roomID string,
	participantID string,
	connection *Connection,
) bool {
	if h == nil || h.hub == nil {
		return false
	}

	return h.hub.Unregister(
		roomID,
		participantID,
		connection,
	)
}

// HandleAudio validates and authorizes a binary audio packet
// before forwarding the original packet to the room participants.
func (h *AudioHandler) HandleAudio(
	ctx context.Context,
	roomID string,
	participantID string,
	leaseID string,
	connection *Connection,
	packet []byte,
) (AudioBroadcastResult, error) {
	if h == nil || h.authorize == nil || h.hub == nil {
		return AudioBroadcastResult{}, ErrAudioHubUnavailable
	}

	if ctx == nil {
		return AudioBroadcastResult{}, ErrInvalidContext
	}

	if err := ctx.Err(); err != nil {
		return AudioBroadcastResult{}, err
	}

	roomID = strings.TrimSpace(roomID)
	participantID = strings.TrimSpace(participantID)
	leaseID = strings.TrimSpace(leaseID)

	if roomID == "" ||
		participantID == "" ||
		leaseID == "" ||
		connection == nil {
		return AudioBroadcastResult{}, ErrAudioHubInvalidConnection
	}

	frame, err := protocol.DecodeAudioFrame(packet)
	if err != nil {
		return AudioBroadcastResult{}, fmt.Errorf(
			"%w: %w",
			ErrInvalidAudioPacket,
			err,
		)
	}

	if frame.RoomID != "" && frame.RoomID != roomID {
		return AudioBroadcastResult{}, ErrAudioRoomMismatch
	}

	authorization, err := h.authorize.Execute(
		ctx,
		application.AuthorizeAudioCommand{
			RoomID:        roomID,
			ParticipantID: participantID,
			LeaseID:       leaseID,
		},
	)
	if err != nil {
		return AudioBroadcastResult{}, err
	}

	if !authorization.Authorized {
		return AudioBroadcastResult{}, ErrAudioNotAuthorized
	}

	var recordingErr error

	if h.recordings != nil {
		recordingErr = h.recordings.WriteFrame(
			ctx,
			roomID,
			participantID,
			leaseID,
			frame,
		)
	}

	result, err := h.hub.Broadcast(
		ctx,
		roomID,
		participantID,
		connection,
		packet,
	)
	if err != nil {
		return result, err
	}
	result.RecordingError = recordingErr

	// Disconnect recipients whose outbound queues are full.
	// AudioHub has already removed these connections from its registry.
	for _, failure := range result.Failures {
		if errors.Is(failure.Err, ErrOutboundQueueFull) &&
			failure.Connection != nil {
			_ = failure.Connection.Close(
				coderws.StatusPolicyViolation,
				"audio receiver too slow",
			)
		}
	}

	return result, nil
}
