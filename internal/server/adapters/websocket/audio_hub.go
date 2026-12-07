package websocket

import (
	"context"
	"strings"
	"sync"

	coderws "github.com/coder/websocket"
)

type AudioHub struct {
	mu    sync.RWMutex
	rooms map[string]map[string]*Connection
}

type AudioDeliveryFailure struct {
	ParticipantID string
	Connection    *Connection
	Err           error
}

type AudioBroadcastResult struct {
	Delivered      int
	Failures       []AudioDeliveryFailure
	RecordingError error
}

func NewAudioHub() *AudioHub {
	return &AudioHub{
		rooms: make(map[string]map[string]*Connection),
	}
}

// Register associates a participant connection with a room.
func (h *AudioHub) Register(
	roomID string,
	participantID string,
	connection *Connection,
) error {
	if h == nil {
		return ErrAudioHubUnavailable
	}

	roomID = strings.TrimSpace(roomID)
	participantID = strings.TrimSpace(participantID)

	if roomID == "" {
		return ErrAudioHubInvalidRoomID
	}

	if participantID == "" {
		return ErrAudioHubInvalidParticipantID
	}

	if connection == nil || connection.outbound == nil {
		return ErrAudioHubInvalidConnection
	}

	connection.mu.Lock()
	closed := connection.outboundClosed
	connection.mu.Unlock()

	if closed {
		return ErrConnectionUnavailable
	}

	h.mu.Lock()
	defer h.mu.Unlock()

	if h.rooms == nil {
		h.rooms = make(map[string]map[string]*Connection)
	}

	participants := h.rooms[roomID]

	if participants == nil {
		participants = make(map[string]*Connection)
		h.rooms[roomID] = participants
	}

	if _, exists := participants[participantID]; exists {
		return ErrAudioHubParticipantAlreadyRegistered
	}

	participants[participantID] = connection

	return nil
}

// Unregister removes a participant only if the registered
// connection is the same connection supplied by the caller.
//
// This prevents an old session from removing a newer session
// that happens to use the same participant ID.
func (h *AudioHub) Unregister(
	roomID string,
	participantID string,
	connection *Connection,
) bool {
	if h == nil || connection == nil {
		return false
	}

	return h.unregisterIfSame(
		strings.TrimSpace(roomID),
		strings.TrimSpace(participantID),
		connection,
	)
}

func (h *AudioHub) unregisterIfSame(
	roomID string,
	participantID string,
	connection *Connection,
) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	participants := h.rooms[roomID]
	if participants == nil {
		return false
	}

	current, exists := participants[participantID]
	if !exists || current != connection {
		return false
	}

	delete(participants, participantID)

	if len(participants) == 0 {
		delete(h.rooms, roomID)
	}

	return true
}

// Broadcast sends an already encoded binary audio packet to
// every participant in the room except the sender.
//
// The sender connection must match the registered connection.
// Packet validation and transmission authorization are handled
// by AudioHandler before calling this method.
func (h *AudioHub) Broadcast(
	ctx context.Context,
	roomID string,
	senderID string,
	sender *Connection,
	packet []byte,
) (AudioBroadcastResult, error) {
	if h == nil {
		return AudioBroadcastResult{}, ErrAudioHubUnavailable
	}

	if ctx == nil {
		return AudioBroadcastResult{}, ErrInvalidContext
	}

	roomID = strings.TrimSpace(roomID)
	senderID = strings.TrimSpace(senderID)

	if roomID == "" {
		return AudioBroadcastResult{}, ErrAudioHubInvalidRoomID
	}

	if senderID == "" {
		return AudioBroadcastResult{}, ErrAudioHubInvalidParticipantID
	}

	if sender == nil || sender.outbound == nil {
		return AudioBroadcastResult{}, ErrAudioHubInvalidConnection
	}

	if len(packet) == 0 {
		return AudioBroadcastResult{}, ErrAudioHubInvalidPacket
	}

	if err := ctx.Err(); err != nil {
		return AudioBroadcastResult{}, err
	}

	h.mu.RLock()

	participants := h.rooms[roomID]

	if participants == nil {
		h.mu.RUnlock()
		return AudioBroadcastResult{}, ErrAudioHubParticipantNotRegistered
	}

	registeredSender, exists := participants[senderID]

	if !exists || registeredSender != sender {
		h.mu.RUnlock()
		return AudioBroadcastResult{}, ErrAudioHubParticipantNotRegistered
	}

	type recipient struct {
		id         string
		connection *Connection
	}

	recipients := make([]recipient, 0, len(participants)-1)

	for participantID, connection := range participants {
		if participantID == senderID {
			continue
		}

		recipients = append(recipients, recipient{
			id:         participantID,
			connection: connection,
		})
	}

	h.mu.RUnlock()

	result := AudioBroadcastResult{
		Failures: make([]AudioDeliveryFailure, 0),
	}

	for _, recipient := range recipients {
		err := recipient.connection.Write(
			ctx,
			Message{
				Type:    coderws.MessageBinary,
				Payload: packet,
			},
		)

		if err != nil {
			if ctx.Err() != nil {
				return result, ctx.Err()
			}

			// Do not allow an unhealthy or slow recipient
			// to affect delivery to the remaining participants.
			h.unregisterIfSame(
				roomID,
				recipient.id,
				recipient.connection,
			)

			result.Failures = append(
				result.Failures,
				AudioDeliveryFailure{
					ParticipantID: recipient.id,
					Connection:    recipient.connection,
					Err:           err,
				},
			)

			continue
		}

		result.Delivered++
	}

	return result, nil
}

// MemberCount returns the number of registered participants
// in a room.
func (h *AudioHub) MemberCount(roomID string) int {
	if h == nil {
		return 0
	}

	roomID = strings.TrimSpace(roomID)

	h.mu.RLock()
	defer h.mu.RUnlock()

	return len(h.rooms[roomID])
}
