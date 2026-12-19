package application

import (
	"context"
	"fmt"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

// FloorRequestResult representa o resultado de uma solicitação PTT.
// Apenas Granted ou Denied estará preenchido.
type FloorRequestResult struct {
	Granted *protocol.PTTGranted
	Denied  *protocol.PTTDenied
}

// FloorRenewalResult representa o resultado de uma renovação.
// Apenas Renewed ou Expired estará preenchido.
type FloorRenewalResult struct {
	Renewed *protocol.PTTRenewed
	Expired *protocol.PTTExpired
}

// FloorReleaseResult representa o resultado de uma liberação.
// Apenas Released ou Expired estará preenchido.
type FloorReleaseResult struct {
	Released *protocol.PTTReleased
	Expired  *protocol.PTTExpired
}

func (s *Session) JoinRoom(
	ctx context.Context,
	roomID string,
) (protocol.RoomJoined, error) {
	response, err := s.Request(
		ctx,
		protocol.ControlTypeRoomJoin,
		protocol.RoomJoinRequest{
			RoomID: roomID,
		},
		protocol.ControlTypeRoomJoined,
	)
	if err != nil {
		return protocol.RoomJoined{}, err
	}

	return decodeResponse[protocol.RoomJoined](response)
}

func (s *Session) LeaveRoom(
	ctx context.Context,
	roomID string,
) (protocol.RoomLeft, error) {
	response, err := s.Request(
		ctx,
		protocol.ControlTypeRoomLeave,
		protocol.RoomLeaveRequest{
			RoomID: roomID,
		},
		protocol.ControlTypeRoomLeft,
	)
	if err != nil {
		return protocol.RoomLeft{}, err
	}

	return decodeResponse[protocol.RoomLeft](response)
}

func (s *Session) RequestFloor(
	ctx context.Context,
	roomID string,
) (FloorRequestResult, error) {
	response, err := s.Request(
		ctx,
		protocol.ControlTypePTTRequest,
		protocol.PTTRequest{
			RoomID: roomID,
		},
		protocol.ControlTypePTTGranted,
		protocol.ControlTypePTTDenied,
	)
	if err != nil {
		return FloorRequestResult{}, err
	}

	switch response.Type {
	case protocol.ControlTypePTTGranted:
		payload, err := decodeResponse[protocol.PTTGranted](response)
		if err != nil {
			return FloorRequestResult{}, err
		}

		return FloorRequestResult{
			Granted: &payload,
		}, nil

	case protocol.ControlTypePTTDenied:
		payload, err := decodeResponse[protocol.PTTDenied](response)
		if err != nil {
			return FloorRequestResult{}, err
		}

		return FloorRequestResult{
			Denied: &payload,
		}, nil

	default:
		return FloorRequestResult{}, ErrUnexpectedResponse
	}
}

func (s *Session) RenewFloor(
	ctx context.Context,
	roomID string,
	leaseID string,
) (FloorRenewalResult, error) {
	response, err := s.Request(
		ctx,
		protocol.ControlTypePTTRenew,
		protocol.PTTRenewRequest{
			RoomID:  roomID,
			LeaseID: leaseID,
		},
		protocol.ControlTypePTTRenewed,
		protocol.ControlTypePTTExpired,
	)
	if err != nil {
		return FloorRenewalResult{}, err
	}

	switch response.Type {
	case protocol.ControlTypePTTRenewed:
		payload, err := decodeResponse[protocol.PTTRenewed](response)
		if err != nil {
			return FloorRenewalResult{}, err
		}

		return FloorRenewalResult{
			Renewed: &payload,
		}, nil

	case protocol.ControlTypePTTExpired:
		payload, err := decodeResponse[protocol.PTTExpired](response)
		if err != nil {
			return FloorRenewalResult{}, err
		}

		return FloorRenewalResult{
			Expired: &payload,
		}, nil

	default:
		return FloorRenewalResult{}, ErrUnexpectedResponse
	}
}

func (s *Session) ReleaseFloor(
	ctx context.Context,
	roomID string,
	leaseID string,
) (FloorReleaseResult, error) {
	response, err := s.Request(
		ctx,
		protocol.ControlTypePTTRelease,
		protocol.PTTReleaseRequest{
			RoomID:  roomID,
			LeaseID: leaseID,
		},
		protocol.ControlTypePTTReleased,
		protocol.ControlTypePTTExpired,
	)
	if err != nil {
		return FloorReleaseResult{}, err
	}

	switch response.Type {
	case protocol.ControlTypePTTReleased:
		payload, err := decodeResponse[protocol.PTTReleased](response)
		if err != nil {
			return FloorReleaseResult{}, err
		}

		return FloorReleaseResult{
			Released: &payload,
		}, nil

	case protocol.ControlTypePTTExpired:
		payload, err := decodeResponse[protocol.PTTExpired](response)
		if err != nil {
			return FloorReleaseResult{}, err
		}

		return FloorReleaseResult{
			Expired: &payload,
		}, nil

	default:
		return FloorReleaseResult{}, ErrUnexpectedResponse
	}
}

func decodeResponse[T any](
	message protocol.ControlMessage,
) (T, error) {
	var payload T

	if err := message.DecodePayload(&payload); err != nil {
		return payload, fmt.Errorf(
			"decode %s response: %w",
			message.Type,
			err,
		)
	}

	return payload, nil
}

func (s *Session) ListAuthorizedRooms(
	ctx context.Context,
) ([]string, error) {
	response, err := s.Request(
		ctx,
		protocol.ControlTypeRoomAccessList,
		protocol.RoomAccessListRequest{},
		protocol.ControlTypeRoomAccessListed,
	)
	if err != nil {
		return nil, err
	}

	payload, err := decodeResponse[protocol.RoomAccessListResponse](
		response,
	)
	if err != nil {
		return nil, err
	}

	return append([]string(nil), payload.RoomIDs...), nil
}
