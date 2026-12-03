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

type AudioHandler struct {
	authorize AudioAuthorizationExecutor
	hub       *AudioHub
}

func NewAudioHandler(
	authorize AudioAuthorizationExecutor,
	hub *AudioHub,
) (*AudioHandler, error) {
	if authorize == nil || hub == nil {
		return nil, application.ErrMissingDependency
	}

	return &AudioHandler{
		authorize: authorize,
		hub:       hub,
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

	// Validate the complete binary frame before authorization.
	// DecodeAudioFrame references the original packet buffer,
	// so the server does not need to decode or re-encode Opus.
	if _, err := protocol.DecodeAudioFrame(packet); err != nil {
		return AudioBroadcastResult{}, fmt.Errorf(
			"%w: %w",
			ErrInvalidAudioPacket,
			err,
		)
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
