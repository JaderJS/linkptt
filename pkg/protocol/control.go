package protocol

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	MaxControlMessageSize    = 64 * 1024
	MAX_CONTROL_MESSAGE_SIZE = MaxControlMessageSize
)

type ControlMessageType string

const (
	ControlTypeRoomJoin              ControlMessageType = "room.join"
	ControlTypeRoomJoined            ControlMessageType = "room.joined"
	ControlTypeRoomLeave             ControlMessageType = "room.leave"
	ControlTypeRoomLeft              ControlMessageType = "room.left"
	ControlTypeRoomParticipantJoined ControlMessageType = "room.participant_joined"
	ControlTypeRoomParticipantLeft   ControlMessageType = "room.participant_left"
	ControlTypeRoomAccessList        ControlMessageType = "room.access.list"
	ControlTypeRoomAccessListed      ControlMessageType = "room.access.listed"

	ControlTypePTTRequest  ControlMessageType = "ptt.request"
	ControlTypePTTGranted  ControlMessageType = "ptt.granted"
	ControlTypePTTDenied   ControlMessageType = "ptt.denied"
	ControlTypePTTRenew    ControlMessageType = "ptt.renew"
	ControlTypePTTRenewed  ControlMessageType = "ptt.renewed"
	ControlTypePTTRelease  ControlMessageType = "ptt.release"
	ControlTypePTTReleased ControlMessageType = "ptt.released"
	ControlTypePTTExpired  ControlMessageType = "ptt.expired"

	ControlTypeError ControlMessageType = "error"
)

type ControlMessage struct {
	Version   uint8              `json:"version"`
	Type      ControlMessageType `json:"type"`
	RequestID string             `json:"request_id,omitempty"`
	Payload   json.RawMessage    `json:"payload,omitempty"`
}

type RoomJoinRequest struct {
	RoomID string `json:"room_id"`
}

type RoomJoinedParticipant struct {
	ParticipantID string `json:"participant_id"`
	DisplayName   string `json:"display_name"`
}

type RoomJoinedFloor struct {
	ParticipantID string    `json:"participant_id"`
	LeaseID       string    `json:"lease_id"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type RoomJoined struct {
	RoomID        string                  `json:"room_id"`
	ParticipantID string                  `json:"participant_id"`
	Participants  []RoomJoinedParticipant `json:"participants"`
	Floor         *RoomJoinedFloor        `json:"floor"`
}

type RoomAccessListRequest struct{}

type RoomAccessListed struct {
	RoomIDs []string `json:"room_ids"`
}

type RoomLeaveRequest struct {
	RoomID string `json:"room_id"`
}

type RoomLeft struct {
	RoomID string `json:"room_id"`
}

type RoomParticipantJoined struct {
	RoomID        string `json:"room_id"`
	ParticipantID string `json:"participant_id"`
	DisplayName   string `json:"display_name"`
}

type RoomParticipantLeft struct {
	RoomID        string `json:"room_id"`
	ParticipantID string `json:"participant_id"`
	DisplayName   string `json:"display_name"`
}

type RoomAccessListResponse struct {
	RoomIDs []string `json:"room_ids"`
}

type PTTRequest struct {
	RoomID string `json:"room_id"`
}

type PTTRenewRequest struct {
	RoomID  string `json:"room_id"`
	LeaseID string `json:"lease_id"`
}

type PTTGranted struct {
	RoomID        string    `json:"room_id"`
	ParticipantID string    `json:"participant_id"`
	LeaseID       string    `json:"lease_id"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type PTTRenewed struct {
	RoomID        string    `json:"room_id"`
	ParticipantID string    `json:"participant_id"`
	LeaseID       string    `json:"lease_id"`
	ExpiresAt     time.Time `json:"expires_at"`
}

type PTTDenied struct {
	RoomID  string `json:"room_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type PTTReleaseRequest struct {
	RoomID  string `json:"room_id"`
	LeaseID string `json:"lease_id"`
}

type PTTReleased struct {
	RoomID        string `json:"room_id"`
	ParticipantID string `json:"participant_id"`
	LeaseID       string `json:"lease_id"`
}

type PTTExpired struct {
	RoomID        string `json:"room_id"`
	ParticipantID string `json:"participant_id"`
	LeaseID       string `json:"lease_id"`
}

type ErrorPayload struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
}

func NewControlMessage[T any](
	messageType ControlMessageType,
	requestID string,
	payload T,
) (ControlMessage, error) {
	if strings.TrimSpace(string(messageType)) == "" {
		return ControlMessage{}, fmt.Errorf(
			"%w: message type is required",
			ErrInvalidControlMessage,
		)
	}

	encodedPayload, err := json.Marshal(payload)
	if err != nil {
		return ControlMessage{}, fmt.Errorf(
			"%w: encode payload: %v",
			ErrInvalidControlMessage,
			err,
		)
	}

	if len(encodedPayload) > MaxControlMessageSize {
		return ControlMessage{}, ErrControlMessageTooLarge
	}

	return ControlMessage{
		Version:   CurrentProtocolVersion,
		Type:      messageType,
		RequestID: requestID,
		Payload:   encodedPayload,
	}, nil
}

// DecodePayload decodes the message payload into the provided destination.
func (m ControlMessage) DecodePayload(destination any) error {
	if len(m.Payload) == 0 {
		return ErrMissingControlPayload
	}

	if destination == nil {
		return fmt.Errorf(
			"%w: destination cannot be nil",
			ErrInvalidControlMessage,
		)
	}

	if err := json.Unmarshal(m.Payload, destination); err != nil {
		return fmt.Errorf(
			"%w: decode payload: %v",
			ErrInvalidControlMessage,
			err,
		)
	}

	return nil
}

// EncodeControlMessage serializes a control message into JSON.
func EncodeControlMessage(message ControlMessage) ([]byte, error) {
	if message.Version != CurrentProtocolVersion {
		return nil, fmt.Errorf(
			"%w: got %d, expected %d",
			ErrUnsupportedProtocolVersion,
			message.Version,
			CurrentProtocolVersion,
		)
	}

	if strings.TrimSpace(string(message.Type)) == "" {
		return nil, fmt.Errorf(
			"%w: message type is required",
			ErrInvalidControlMessage,
		)
	}

	if len(message.Payload) > 0 && !json.Valid(message.Payload) {
		return nil, fmt.Errorf(
			"%w: invalid JSON payload",
			ErrInvalidControlMessage,
		)
	}

	encoded, err := json.Marshal(message)
	if err != nil {
		return nil, fmt.Errorf(
			"%w: encode message: %v",
			ErrInvalidControlMessage,
			err,
		)
	}

	if len(encoded) > MaxControlMessageSize {
		return nil, ErrControlMessageTooLarge
	}

	return encoded, nil
}

// DecodeControlMessage deserializes and validates a JSON control message.
func DecodeControlMessage(data []byte) (ControlMessage, error) {
	if len(data) == 0 {
		return ControlMessage{}, ErrInvalidControlMessage
	}

	if len(data) > MaxControlMessageSize {
		return ControlMessage{}, ErrControlMessageTooLarge
	}

	var message ControlMessage

	if err := json.Unmarshal(data, &message); err != nil {
		return ControlMessage{}, fmt.Errorf(
			"%w: decode message: %v",
			ErrInvalidControlMessage,
			err,
		)
	}

	if message.Version != CurrentProtocolVersion {
		return ControlMessage{}, fmt.Errorf(
			"%w: got %d, expected %d",
			ErrUnsupportedProtocolVersion,
			message.Version,
			CurrentProtocolVersion,
		)
	}

	if strings.TrimSpace(string(message.Type)) == "" {
		return ControlMessage{}, fmt.Errorf(
			"%w: message type is required",
			ErrInvalidControlMessage,
		)
	}

	return message, nil
}
