package websocket

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	coderws "github.com/coder/websocket"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

const (
	sessionCleanupTimeout = 2 * time.Second
	roomEventBufferSize   = 64
)

type RecordingLifecycle interface {
	Start(
		ctx context.Context,
		command application.StartRecordingCommand,
	) error

	Finish(
		ctx context.Context,
		roomID string,
		participantID string,
		leaseID string,
		reason domain.RecordingEndReason,
	) error
}

type RoomEventSubscription interface {
	Events() <-chan application.Event
	Close()
}

type SubscribeRoomFunc func(
	roomID string,
	bufferSize int,
) (RoomEventSubscription, error)

type JoinRoomExecutor interface {
	Execute(
		ctx context.Context,
		command application.JoinRoomCommand,
	) (application.JoinRoomResult, error)
}

type LeaveRoomExecutor interface {
	Execute(
		ctx context.Context,
		command application.LeaveRoomCommand,
	) (application.LeaveRoomResult, error)
}

type RequestFloorExecutor interface {
	Execute(
		ctx context.Context,
		command application.RequestFloorCommand,
	) (application.RequestFloorResult, error)
}

type RenewFloorExecutor interface {
	Execute(
		ctx context.Context,
		command application.RenewFloorCommand,
	) (application.RenewFloorResult, error)
}

type ReleaseFloorExecutor interface {
	Execute(
		ctx context.Context,
		command application.ReleaseFloorCommand,
	) (application.ReleaseFloorResult, error)
}

type ParticipantIDGenerator interface {
	NewID() (string, error)
}

type ControlHandler struct {
	joinRoom     JoinRoomExecutor
	leaveRoom    LeaveRoomExecutor
	requestFloor RequestFloorExecutor
	renewFloor   RenewFloorExecutor
	releaseFloor ReleaseFloorExecutor

	ids           ParticipantIDGenerator
	publisher     application.EventPublisher
	subscribeRoom SubscribeRoomFunc

	audioHandler *AudioHandler
	recordings   RecordingLifecycle
}

type sessionState struct {
	mu sync.Mutex

	connection         *Connection
	rooms              map[string]*roomSessionState
	transmittingRoomID string

	identity application.Identity
	userID   string
}

type roomSessionState struct {
	roomID        string
	participantID string
	leaseID       string

	subscription RoomEventSubscription
	stopEvents   context.CancelFunc
	eventsDone   chan struct{}

	recordingFailureReported bool
}

func NewControlHandler(
	joinRoom JoinRoomExecutor,
	leaveRoom LeaveRoomExecutor,
	requestFloor RequestFloorExecutor,
	renewFloor RenewFloorExecutor,
	releaseFloor ReleaseFloorExecutor,
	ids ParticipantIDGenerator,
	publisher application.EventPublisher,
	subscribeRoom SubscribeRoomFunc,
	audioHandler *AudioHandler,
	recordingServices ...RecordingLifecycle,
) (*ControlHandler, error) {
	if joinRoom == nil ||
		leaveRoom == nil ||
		requestFloor == nil ||
		renewFloor == nil ||
		releaseFloor == nil ||
		ids == nil ||
		publisher == nil ||
		subscribeRoom == nil ||
		audioHandler == nil {
		return nil, application.ErrMissingDependency
	}

	if len(recordingServices) > 1 {
		return nil, errors.New(
			"websocket: multiple recording lifecycle services",
		)
	}

	var recordings RecordingLifecycle
	if len(recordingServices) == 1 {
		recordings = recordingServices[0]
	}

	return &ControlHandler{
		joinRoom:      joinRoom,
		leaveRoom:     leaveRoom,
		requestFloor:  requestFloor,
		renewFloor:    renewFloor,
		releaseFloor:  releaseFloor,
		ids:           ids,
		publisher:     publisher,
		subscribeRoom: subscribeRoom,
		audioHandler:  audioHandler,
		recordings:    recordings,
	}, nil
}

var _ SessionHandler = (*ControlHandler)(nil)

func (h *ControlHandler) Serve(
	ctx context.Context,
	connection *Connection,
) error {
	if h == nil {
		return ErrMissingSessionHandler
	}

	if ctx == nil {
		return ErrInvalidContext
	}

	if connection == nil {
		return ErrConnectionUnavailable
	}

	sessionCtx, cancelSession := context.WithCancel(ctx)
	defer cancelSession()

	identity, ok := application.IdentityFromContext(ctx)
	if !ok {
		return application.ErrMissingIdentity
	}

	state := sessionState{
		connection: connection,
		rooms:      make(map[string]*roomSessionState),
		identity:   identity,
		userID:     identity.UserID,
	}
	defer h.cleanup(&state)

	for {
		message, err := connection.Read(sessionCtx)
		if err != nil {
			if sessionCtx.Err() != nil || errors.Is(err, io.EOF) {
				return nil
			}

			var closeErr coderws.CloseError
			if errors.As(err, &closeErr) {
				return nil
			}

			return err
		}

		if message.Type == coderws.MessageBinary {
			frame, err := protocol.DecodeAudioFrame(message.Payload)
			if err != nil {
				_ = connection.Close(
					coderws.StatusPolicyViolation,
					"invalid audio packet",
				)
				return err
			}

			roomID := frame.RoomID
			transmittingRoomID := state.activeTransmissionRoom()

			if roomID == "" {
				roomID = transmittingRoomID
			}

			if roomID == "" || roomID != transmittingRoomID {
				continue
			}

			if !state.identity.AllowsRoom(roomID) {
				// Um frame fora do escopo nunca pode ser retransmitido.
				continue
			}

			roomState := state.rooms[roomID]
			if roomState == nil || roomState.participantID == "" {
				continue
			}

			leaseID := state.activeLease(roomState)
			if leaseID == "" {
				continue
			}

			audioResult, audioErr := h.audioHandler.HandleAudio(
				sessionCtx,
				roomState.roomID,
				roomState.participantID,
				leaseID,
				connection,
				message.Payload,
			)

			if audioResult.RecordingError != nil &&
				!roomState.recordingFailureReported {
				log.Printf(
					"@LinkPTT: recording failed room=%s lease=%s: %v",
					roomState.roomID,
					leaseID,
					audioResult.RecordingError,
				)
				roomState.recordingFailureReported = true
			}

			err = audioErr

			if err != nil {
				switch {

				case errors.Is(err, ErrAudioNotAuthorized):
					h.finishRecording(
						sessionCtx,
						roomState.roomID,
						roomState.participantID,
						leaseID,
						domain.RecordingEndExpired,
					)

					state.clearActiveLease(roomState, leaseID)

					continue

				case errors.Is(err, ErrInvalidAudioPacket):
					_ = connection.Close(
						coderws.StatusPolicyViolation,
						"invalid audio packet",
					)
					return err

				default:
					return err
				}
			}

			continue
		}

		if message.Type != coderws.MessageText {
			if err := h.writeError(
				ctx,
				connection,
				"",
				"unsupported_message_type",
				"Unsupported WebSocket message type",
			); err != nil {
				return err
			}

			continue
		}

		controlMessage, err := protocol.DecodeControlMessage(
			message.Payload,
		)
		if err != nil {
			if err := h.writeError(
				ctx,
				connection,
				"",
				"invalid_control_message",
				"Invalid control message",
			); err != nil {
				return err
			}

			continue
		}

		switch controlMessage.Type {

		case protocol.ControlTypeRoomAccessList:
			err = h.handleRoomAccessList(
				ctx,
				connection,
				controlMessage,
				&state,
			)
		case protocol.ControlTypeRoomJoin:
			err = h.handleJoin(
				ctx,
				connection,
				controlMessage,
				&state,
				cancelSession,
			)

		case protocol.ControlTypeRoomLeave:
			err = h.handleLeave(
				ctx,
				connection,
				controlMessage,
				&state,
			)

		case protocol.ControlTypePTTRequest:
			err = h.handlePTTRequest(
				sessionCtx,
				connection,
				controlMessage,
				&state,
			)

		case protocol.ControlTypePTTRenew:
			err = h.handlePTTRenew(
				sessionCtx,
				connection,
				controlMessage,
				&state,
			)

		case protocol.ControlTypePTTRelease:
			err = h.handlePTTRelease(
				sessionCtx,
				connection,
				controlMessage,
				&state,
			)

		default:
			err = h.writeError(
				ctx,
				connection,
				controlMessage.RequestID,
				"unsupported_message_type",
				"Unsupported control message type",
			)
		}

		if err != nil {
			return err
		}
	}
}

func (h *ControlHandler) rollbackRoomJoin(
	state *sessionState,
	roomState *roomSessionState,
) {
	if state == nil || roomState == nil {
		return
	}

	h.audioHandler.Unregister(
		roomState.roomID,
		roomState.participantID,
		state.connection,
	)

	h.stopRoomEvents(roomState)

	delete(state.rooms, roomState.roomID)

	state.clearTransmissionRoom(roomState.roomID)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		sessionCleanupTimeout,
	)
	defer cancel()

	result, err := h.leaveRoom.Execute(
		ctx,
		application.LeaveRoomCommand{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
		},
	)
	if err == nil {
		_ = h.publishEvents(ctx, result.Events)
	}
}

func (h *ControlHandler) handleRoomAccessList(
	ctx context.Context,
	connection *Connection,
	message protocol.ControlMessage,
	state *sessionState,
) error {
	var request protocol.RoomAccessListRequest

	if err := message.DecodePayload(&request); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"invalid_payload",
			"Invalid room access list request",
		)
	}

	if state == nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"internal_error",
			"Session state is unavailable",
		)
	}

	// Esta operação exige uma identidade cujo acesso
	// às salas esteja explicitamente delimitado.
	if !state.identity.RoomAccessRestricted {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"room_access_scope_unavailable",
			"Credential does not provide a restricted room list",
		)
	}

	roomIDs := append(
		[]string{},
		state.identity.AllowedRoomIDs...,
	)

	return h.writeControl(
		ctx,
		connection,
		protocol.ControlTypeRoomAccessListed,
		message.RequestID,
		protocol.RoomAccessListed{
			RoomIDs: roomIDs,
		},
	)
}

func (h *ControlHandler) handleJoin(
	ctx context.Context,
	connection *Connection,
	message protocol.ControlMessage,
	state *sessionState,
	cancelSession context.CancelFunc,
) error {
	var request protocol.RoomJoinRequest

	if err := message.DecodePayload(&request); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"invalid_payload",
			"Invalid room join payload",
		)
	}

	roomID := strings.TrimSpace(request.RoomID)

	if roomID == "" {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"invalid_room_id",
			"Room ID is required",
		)
	}

	if !state.identity.AllowsRoom(roomID) {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"room_access_denied",
			"Credential is not authorized for this room",
		)
	}

	if _, exists := state.rooms[roomID]; exists {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"already_joined",
			"Connection already belongs to this room",
		)
	}

	subscription, err := h.subscribeRoom(
		roomID,
		roomEventBufferSize,
	)
	if err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"event_subscription_failed",
			"Could not subscribe to room events",
		)
	}

	participantID, err := h.ids.NewID()
	if err != nil {
		subscription.Close()

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"internal_error",
			"Could not create participant identity",
		)
	}

	result, err := h.joinRoom.Execute(
		ctx,
		application.JoinRoomCommand{
			RoomID:        roomID,
			ParticipantID: participantID,
			UserID:        state.userID,
			DisplayName:   state.identity.DisplayName,
		},
	)
	if err != nil {
		subscription.Close()

		code, description := mapApplicationError(err)

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			code,
			description,
		)
	}

	roomState := &roomSessionState{
		roomID:        roomID,
		participantID: result.Participant.ID,
		subscription:  subscription,
	}

	state.rooms[roomID] = roomState

	if err := h.audioHandler.Register(
		roomState.roomID,
		roomState.participantID,
		state.connection,
	); err != nil {
		h.rollbackRoomJoin(state, roomState)

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"audio_registration_failed",
			"Could not register audio participant",
		)
	}

	if err := h.publishEvents(ctx, result.Events); err != nil {
		h.rollbackRoomJoin(state, roomState)

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"event_publish_failed",
			"Could not publish room event",
		)
	}

	if err := h.writeControl(
		ctx,
		connection,
		protocol.ControlTypeRoomJoined,
		message.RequestID,
		func() protocol.RoomJoined {
			participants := make(
				[]protocol.RoomJoinedParticipant,
				0,
				len(result.Snapshot.Participants),
			)

			for _, participant := range result.Snapshot.Participants {
				participants = append(
					participants,
					protocol.RoomJoinedParticipant{
						ParticipantID: participant.ID,
						DisplayName:   participant.DisplayName,
					},
				)
			}

			var floor *protocol.RoomJoinedFloor

			if result.Snapshot.Floor != nil {
				floor = &protocol.RoomJoinedFloor{
					ParticipantID: result.Snapshot.Floor.ParticipantID,
					LeaseID:       result.Snapshot.Floor.ID,
					ExpiresAt:     result.Snapshot.Floor.ExpiresAt,
				}
			}

			return protocol.RoomJoined{
				RoomID:        roomID,
				ParticipantID: result.Participant.ID,
				Participants:  participants,
				Floor:         floor,
			}
		}(),
	); err != nil {
		return err
	}

	h.startRoomEventForwarder(
		ctx,
		cancelSession,
		connection,
		roomState,
		state,
	)

	return nil
}

func (h *ControlHandler) handleLeave(
	ctx context.Context,
	connection *Connection,
	message protocol.ControlMessage,
	state *sessionState,
) error {
	var request protocol.RoomLeaveRequest

	if err := message.DecodePayload(&request); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"invalid_payload",
			"Invalid room leave payload",
		)
	}

	roomID := strings.TrimSpace(request.RoomID)

	roomState := state.rooms[roomID]

	if roomState == nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"not_joined",
			"Connection does not belong to this room",
		)
	}

	result, err := h.leaveRoom.Execute(
		ctx,
		application.LeaveRoomCommand{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
		},
	)
	if err != nil {
		code, description := mapApplicationError(err)

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			code,
			description,
		)
	}

	leaseID := state.activeLease(roomState)

	h.finishRecording(
		ctx,
		roomState.roomID,
		roomState.participantID,
		leaseID,
		domain.RecordingEndParticipantLeft,
	)

	state.clearActiveLease(roomState, leaseID)
	state.clearTransmissionRoom(roomID)

	h.audioHandler.Unregister(
		roomState.roomID,
		roomState.participantID,
		state.connection,
	)

	h.stopRoomEvents(roomState)

	delete(state.rooms, roomID)

	if err := h.publishEvents(ctx, result.Events); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"event_publish_failed",
			"Could not publish room event",
		)
	}

	return h.writeControl(
		ctx,
		connection,
		protocol.ControlTypeRoomLeft,
		message.RequestID,
		protocol.RoomLeft{
			RoomID: roomID,
		},
	)
}

func (h *ControlHandler) handlePTTRequest(
	ctx context.Context,
	connection *Connection,
	message protocol.ControlMessage,
	state *sessionState,
) error {
	var request protocol.PTTRequest

	if err := message.DecodePayload(&request); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"invalid_payload",
			"Invalid PTT request payload",
		)
	}

	roomState, err := h.validateRoomSession(
		ctx,
		connection,
		message.RequestID,
		request.RoomID,
		state,
	)
	if err != nil {
		return err
	}

	// Uma conexão só pode transmitir em uma sala por vez.
	transmittingRoomID := state.activeTransmissionRoom()

	if transmittingRoomID != "" &&
		transmittingRoomID != roomState.roomID {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"ptt_room_conflict",
			"Connection already has an active PTT lease in another room",
		)
	}

	result, err := h.requestFloor.Execute(
		ctx,
		application.RequestFloorCommand{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
		},
	)
	if err != nil {
		code, description := mapApplicationError(err)

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			code,
			description,
		)
	}

	if result.Denied {
		return h.writeControl(
			ctx,
			connection,
			protocol.ControlTypePTTDenied,
			message.RequestID,
			protocol.PTTDenied{
				RoomID:  roomState.roomID,
				Code:    result.DenialCode,
				Message: floorDenialMessage(result.DenialCode),
			},
		)
	}

	if !result.Authorized || result.Lease == nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"internal_error",
			"Invalid floor authorization result",
		)
	}

	// Um novo pedido pode conceder o floor enquanto substitui
	// um lease anterior que já expirou.
	if expiredLease, ok := expiredFloorLease(result.Events); ok {
		h.finishRecording(
			ctx,
			roomState.roomID,
			expiredLease.ParticipantID,
			expiredLease.ID,
			domain.RecordingEndExpired,
		)

		state.clearActiveLease(roomState, expiredLease.ID)
	}

	// Só cria uma gravação quando existe uma nova concessão.
	// Uma requisição repetida para o lease atual não cria outra.
	if result.NewlyGranted && h.recordings != nil {
		err := h.recordings.Start(
			ctx,
			application.StartRecordingCommand{
				RoomID:        roomState.roomID,
				ParticipantID: roomState.participantID,
				UserID:        state.userID,
				LeaseID:       result.Lease.ID,
				StartedAt:     result.Lease.GrantedAt,
			},
		)
		if err != nil {
			h.publishExpiredFloorEvents(ctx, result.Events)

			h.rollbackFloorGrant(
				ctx,
				state,
				roomState,
				result.Lease.ID,
			)

			return h.writeError(
				ctx,
				connection,
				message.RequestID,
				"recording_start_failed",
				"Could not initialize transmission recording",
			)
		}
	}

	state.activateLease(roomState, result.Lease.ID)

	if err := h.publishEvents(ctx, result.Events); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"event_publish_failed",
			"Could not publish floor event",
		)
	}

	return h.writeControl(
		ctx,
		connection,
		protocol.ControlTypePTTGranted,
		message.RequestID,
		protocol.PTTGranted{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
			LeaseID:       result.Lease.ID,
			ExpiresAt:     result.Lease.ExpiresAt,
		},
	)
}

func (h *ControlHandler) handlePTTRelease(
	ctx context.Context,
	connection *Connection,
	message protocol.ControlMessage,
	state *sessionState,
) error {
	var request protocol.PTTReleaseRequest

	if err := message.DecodePayload(&request); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"invalid_payload",
			"Invalid PTT release payload",
		)
	}

	roomState, err := h.validateRoomSession(
		ctx,
		connection,
		message.RequestID,
		request.RoomID,
		state,
	)
	if err != nil {
		return err
	}

	result, err := h.releaseFloor.Execute(
		ctx,
		application.ReleaseFloorCommand{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
			LeaseID:       strings.TrimSpace(request.LeaseID),
		},
	)
	if err != nil {
		code, description := mapApplicationError(err)

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			code,
			description,
		)
	}

	if result.Expired {
		lease, exists := expiredFloorLease(result.Events)
		if !exists {
			return h.writeError(
				ctx,
				connection,
				message.RequestID,
				"internal_error",
				"Expired floor lease was not returned",
			)
		}

		h.finishRecording(
			ctx,
			roomState.roomID,
			lease.ParticipantID,
			lease.ID,
			domain.RecordingEndExpired,
		)

		state.clearActiveLease(roomState, lease.ID)

		if err := h.publishEvents(ctx, result.Events); err != nil {
			return h.writeError(
				ctx,
				connection,
				message.RequestID,
				"event_publish_failed",
				"Could not publish floor event",
			)
		}

		return h.writeControl(
			ctx,
			connection,
			protocol.ControlTypePTTExpired,
			message.RequestID,
			protocol.PTTExpired{
				RoomID:        roomState.roomID,
				ParticipantID: lease.ParticipantID,
				LeaseID:       lease.ID,
			},
		)
	}

	if !result.Released || result.Lease == nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"internal_error",
			"Invalid floor release result",
		)
	}

	h.finishRecording(
		ctx,
		roomState.roomID,
		roomState.participantID,
		result.Lease.ID,
		domain.RecordingEndReleased,
	)

	state.clearActiveLease(roomState, result.Lease.ID)

	if err := h.publishEvents(ctx, result.Events); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"event_publish_failed",
			"Could not publish floor event",
		)
	}

	return h.writeControl(
		ctx,
		connection,
		protocol.ControlTypePTTReleased,
		message.RequestID,
		protocol.PTTReleased{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
			LeaseID:       result.Lease.ID,
		},
	)
}

func expiredFloorLease(
	events []application.Event,
) (domain.FloorLease, bool) {
	for _, event := range events {
		if expired, ok := event.(application.FloorExpired); ok {
			return expired.Lease, true
		}
	}

	return domain.FloorLease{}, false
}

func (h *ControlHandler) handlePTTRenew(
	ctx context.Context,
	connection *Connection,
	message protocol.ControlMessage,
	state *sessionState,
) error {
	var request protocol.PTTRenewRequest

	if err := message.DecodePayload(&request); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"invalid_payload",
			"Invalid PTT renewal payload",
		)
	}

	roomState, err := h.validateRoomSession(
		ctx,
		connection,
		message.RequestID,
		request.RoomID,
		state,
	)
	if err != nil {
		return err
	}

	result, err := h.renewFloor.Execute(
		ctx,
		application.RenewFloorCommand{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
			LeaseID:       strings.TrimSpace(request.LeaseID),
		},
	)
	if err != nil {
		code, description := mapApplicationError(err)

		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			code,
			description,
		)
	}

	if result.Expired {
		lease, exists := expiredFloorLease(result.Events)
		if !exists {
			return h.writeError(
				ctx,
				connection,
				message.RequestID,
				"internal_error",
				"Expired floor lease was not returned",
			)
		}
		h.finishRecording(
			ctx,
			roomState.roomID,
			lease.ParticipantID,
			lease.ID,
			domain.RecordingEndExpired,
		)

		state.clearActiveLease(roomState, lease.ID)

		if err := h.publishEvents(ctx, result.Events); err != nil {
			return h.writeError(
				ctx,
				connection,
				message.RequestID,
				"event_publish_failed",
				"Could not publish floor event",
			)
		}

		return h.writeControl(
			ctx,
			connection,
			protocol.ControlTypePTTExpired,
			message.RequestID,
			protocol.PTTExpired{
				RoomID:        roomState.roomID,
				ParticipantID: lease.ParticipantID,
				LeaseID:       lease.ID,
			},
		)
	}

	if !result.Renewed || result.Lease == nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"internal_error",
			"Invalid floor renewal result",
		)
	}

	state.activateLease(roomState, result.Lease.ID)

	if err := h.publishEvents(ctx, result.Events); err != nil {
		return h.writeError(
			ctx,
			connection,
			message.RequestID,
			"event_publish_failed",
			"Could not publish floor event",
		)
	}

	return h.writeControl(
		ctx,
		connection,
		protocol.ControlTypePTTRenewed,
		message.RequestID,
		protocol.PTTRenewed{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
			LeaseID:       result.Lease.ID,
			ExpiresAt:     result.Lease.ExpiresAt,
		},
	)
}

func floorDenialMessage(code string) string {
	switch code {
	case application.FloorDenialCodeBusy:
		return "Transmission floor is occupied"

	default:
		return "Transmission request denied"
	}
}

func (h *ControlHandler) validateRoomSession(
	ctx context.Context,
	connection *Connection,
	requestID string,
	requestedRoomID string,
	state *sessionState,
) (*roomSessionState, error) {
	requestedRoomID = strings.TrimSpace(requestedRoomID)

	if state == nil {
		return nil, h.writeError(
			ctx,
			connection,
			requestID,
			"not_joined",
			"Connection is not joined to the requested room",
		)
	}

	if !state.identity.AllowsRoom(requestedRoomID) {
		return nil, h.writeError(
			ctx,
			connection,
			requestID,
			"room_access_denied",
			"Credential is not authorized for this room",
		)
	}

	roomState := state.rooms[requestedRoomID]

	if roomState == nil {
		return nil, h.writeError(
			ctx,
			connection,
			requestID,
			"not_joined",
			"Connection is not joined to the requested room",
		)
	}

	return roomState, nil
}

func (h *ControlHandler) cleanup(state *sessionState) {
	if state == nil {
		return
	}

	for roomID, roomState := range state.rooms {
		h.audioHandler.Unregister(
			roomState.roomID,
			roomState.participantID,
			state.connection,
		)

		h.stopRoomEvents(roomState)

		ctx, cancel := context.WithTimeout(
			context.Background(),
			sessionCleanupTimeout,
		)

		leaseID := state.activeLease(roomState)

		h.finishRecording(
			ctx,
			roomState.roomID,
			roomState.participantID,
			leaseID,
			domain.RecordingEndDisconnected,
		)

		state.clearActiveLease(roomState, leaseID)
		state.clearTransmissionRoom(roomID)

		result, err := h.leaveRoom.Execute(
			ctx,
			application.LeaveRoomCommand{
				RoomID:        roomState.roomID,
				ParticipantID: roomState.participantID,
			},
		)

		if err == nil && len(result.Events) > 0 {
			_ = h.publisher.Publish(ctx, result.Events...)
		}

		cancel()

		delete(state.rooms, roomID)
	}

	state.clearTransmissionRoom("")
}

func (h *ControlHandler) publishEvents(
	ctx context.Context,
	events []application.Event,
) error {
	if len(events) == 0 {
		return nil
	}

	publishCtx, cancel := context.WithTimeout(
		context.WithoutCancel(ctx),
		sessionCleanupTimeout,
	)
	defer cancel()

	return h.publisher.Publish(publishCtx, events...)
}

func (h *ControlHandler) writeControl(
	ctx context.Context,
	connection *Connection,
	messageType protocol.ControlMessageType,
	requestID string,
	payload any,
) error {
	message, err := protocol.NewControlMessage(
		messageType,
		requestID,
		payload,
	)
	if err != nil {
		return err
	}

	encoded, err := protocol.EncodeControlMessage(message)
	if err != nil {
		return err
	}

	return connection.Write(ctx, Message{
		Type:    coderws.MessageText,
		Payload: encoded,
	})
}

func (h *ControlHandler) writeError(
	ctx context.Context,
	connection *Connection,
	requestID string,
	code string,
	description string,
) error {
	return h.writeControl(
		ctx,
		connection,
		protocol.ControlTypeError,
		requestID,
		protocol.ErrorPayload{
			Code:      code,
			Message:   description,
			Retryable: false,
		},
	)
}

func mapApplicationError(err error) (string, string) {
	switch {
	case errors.Is(err, application.ErrRoomNotFound):
		return "room_not_found", "Room does not exist"

	case errors.Is(err, application.ErrInvalidCommand),
		errors.Is(err, domain.ErrInvalidRoomID),
		errors.Is(err, domain.ErrInvalidParticipantID):
		return "invalid_request", "Invalid room request"

	case errors.Is(err, domain.ErrParticipantAlreadyJoined):
		return "already_joined", "Participant is already in the room"

	case errors.Is(err, domain.ErrParticipantNotFound):
		return "not_joined", "Participant is not in the room"

	case errors.Is(err, domain.ErrRoomClosed):
		return "room_closed", "Room is closed"

	case errors.Is(err, domain.ErrFloorNotActive):
		return "floor_not_active", "No active transmission lease"

	case errors.Is(err, domain.ErrFloorNotOwned):
		return "floor_not_owned", "Transmission lease does not belong to participant"

	case errors.Is(err, domain.ErrFloorLeaseExpired):
		return "floor_expired", "Transmission lease has expired"

	case errors.Is(err, domain.ErrFloorBusy):
		return "floor_busy", "Transmission floor is occupied"

	default:
		return "internal_error", "Internal server error"
	}
}

func (h *ControlHandler) startRoomEventForwarder(
	ctx context.Context,
	cancelSession context.CancelFunc,
	connection *Connection,
	roomState *roomSessionState,
	state *sessionState,
) {
	eventCtx, stopEvents := context.WithCancel(ctx)

	roomState.stopEvents = stopEvents
	roomState.eventsDone = make(chan struct{})

	subscription := roomState.subscription
	roomID := roomState.roomID
	participantID := roomState.participantID
	done := roomState.eventsDone

	go func() {
		defer close(done)

		for {
			select {
			case <-eventCtx.Done():
				return

			case event, ok := <-subscription.Events():
				if !ok {
					cancelSession()
					return
				}
				if event == nil || event.RoomID() != roomID {
					continue
				}

				// Trata a expiração inclusive quando o evento pertence
				// ao próprio participante desta conexão.
				if expired, ok := event.(application.FloorExpired); ok {
					if expired.Lease.ParticipantID == participantID {
						cleared := state.clearActiveLease(
							roomState,
							expired.Lease.ID,
						)

						if cleared {
							h.finishRecording(
								eventCtx,
								roomID,
								participantID,
								expired.Lease.ID,
								domain.RecordingEndExpired,
							)
						}
					}
				}

				// Mantém o comportamento anterior: não retransmite
				// ao participante os próprios eventos.
				if eventParticipantID(event) == participantID {
					continue
				}

				if err := h.writeApplicationEvent(
					eventCtx,
					connection,
					event,
				); err != nil {
					cancelSession()
					return
				}
			}
		}
	}()
}

func (h *ControlHandler) stopRoomEvents(
	roomState *roomSessionState,
) {
	if roomState == nil {
		return
	}

	if roomState.stopEvents != nil {
		roomState.stopEvents()
	}

	if roomState.subscription != nil {
		roomState.subscription.Close()
	}

	if roomState.eventsDone != nil {
		<-roomState.eventsDone
	}

	roomState.stopEvents = nil
	roomState.eventsDone = nil
	roomState.subscription = nil
}

func eventParticipantID(event application.Event) string {
	switch value := event.(type) {
	case application.ParticipantJoined:
		return value.Participant.ID

	case application.ParticipantLeft:
		return value.Participant.ID

	case application.FloorGranted:
		return value.Lease.ParticipantID

	case application.FloorRenewed:
		return value.Lease.ParticipantID

	case application.FloorReleased:
		return value.Lease.ParticipantID

	case application.FloorExpired:
		return value.Lease.ParticipantID

	default:
		return ""
	}
}

func (h *ControlHandler) writeApplicationEvent(
	ctx context.Context,
	connection *Connection,
	event application.Event,
) error {
	var (
		messageType protocol.ControlMessageType
		payload     any
	)

	switch value := event.(type) {
	case application.ParticipantJoined:
		messageType = protocol.ControlTypeRoomParticipantJoined
		payload = protocol.RoomParticipantJoined{
			RoomID:        value.RoomID(),
			ParticipantID: value.Participant.ID,
			DisplayName:   value.Participant.DisplayName,
		}

	case application.ParticipantLeft:
		messageType = protocol.ControlTypeRoomParticipantLeft
		payload = protocol.RoomParticipantLeft{
			RoomID:        value.RoomID(),
			ParticipantID: value.Participant.ID,
			DisplayName:   value.Participant.DisplayName,
		}

	case application.FloorGranted:
		messageType = protocol.ControlTypePTTGranted
		payload = protocol.PTTGranted{
			RoomID:        value.RoomID(),
			ParticipantID: value.Lease.ParticipantID,
			LeaseID:       value.Lease.ID,
			ExpiresAt:     value.Lease.ExpiresAt,
		}

	case application.FloorRenewed:
		messageType = protocol.ControlTypePTTRenewed
		payload = protocol.PTTRenewed{
			RoomID:        value.RoomID(),
			ParticipantID: value.Lease.ParticipantID,
			LeaseID:       value.Lease.ID,
			ExpiresAt:     value.Lease.ExpiresAt,
		}

	case application.FloorReleased:
		messageType = protocol.ControlTypePTTReleased
		payload = protocol.PTTReleased{
			RoomID:        value.RoomID(),
			ParticipantID: value.Lease.ParticipantID,
			LeaseID:       value.Lease.ID,
		}

	case application.FloorExpired:
		messageType = protocol.ControlTypePTTExpired
		payload = protocol.PTTExpired{
			RoomID:        value.RoomID(),
			ParticipantID: value.Lease.ParticipantID,
			LeaseID:       value.Lease.ID,
		}

	default:
		// Eventos que não fazem parte do fluxo WebSocket
		// não precisam ser encaminhados.
		return nil
	}

	return h.writeControl(
		ctx,
		connection,
		messageType,
		"",
		payload,
	)
}

func (h *ControlHandler) finishRecording(
	ctx context.Context,
	roomID string,
	participantID string,
	leaseID string,
	reason domain.RecordingEndReason,
) {
	if h == nil || h.recordings == nil || leaseID == "" {
		return
	}

	baseCtx := context.Background()
	if ctx != nil {
		baseCtx = context.WithoutCancel(ctx)
	}

	finishCtx, cancel := context.WithTimeout(
		baseCtx,
		sessionCleanupTimeout,
	)
	defer cancel()

	if err := h.recordings.Finish(
		finishCtx,
		roomID,
		participantID,
		leaseID,
		reason,
	); err != nil {
		log.Printf(
			"@LinkPTT: failed to finish recording room=%s lease=%s: %v",
			roomID,
			leaseID,
			err,
		)
	}
}

func (h *ControlHandler) rollbackFloorGrant(
	ctx context.Context,
	state *sessionState,
	roomState *roomSessionState,
	leaseID string,
) {
	if h == nil || roomState == nil || leaseID == "" {
		return
	}

	baseCtx := context.Background()
	if ctx != nil {
		baseCtx = context.WithoutCancel(ctx)
	}

	rollbackCtx, cancel := context.WithTimeout(
		baseCtx,
		sessionCleanupTimeout,
	)
	defer cancel()

	result, err := h.releaseFloor.Execute(
		rollbackCtx,
		application.ReleaseFloorCommand{
			RoomID:        roomState.roomID,
			ParticipantID: roomState.participantID,
			LeaseID:       leaseID,
		},
	)
	if err != nil {
		log.Printf(
			"@LinkPTT: failed to rollback floor grant room=%s lease=%s: %v",
			roomState.roomID,
			leaseID,
			err,
		)
	} else if err := h.publishEvents(rollbackCtx, result.Events); err != nil {
		log.Printf(
			"@LinkPTT: failed to publish floor rollback room=%s lease=%s: %v",
			roomState.roomID,
			leaseID,
			err,
		)
	}

	if state != nil {
		state.clearActiveLease(roomState, leaseID)
	}
}

func (h *ControlHandler) publishExpiredFloorEvents(
	ctx context.Context,
	events []application.Event,
) {
	expiredEvents := make([]application.Event, 0, 1)

	for _, event := range events {
		if _, ok := event.(application.FloorExpired); ok {
			expiredEvents = append(expiredEvents, event)
		}
	}

	if err := h.publishEvents(ctx, expiredEvents); err != nil {
		log.Printf(
			"@LinkPTT: failed to publish expired floor events: %v",
			err,
		)
	}
}

func (s *sessionState) activeTransmissionRoom() string {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.transmittingRoomID
}

func (s *sessionState) clearTransmissionRoom(roomID string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if roomID == "" || s.transmittingRoomID == roomID {
		s.transmittingRoomID = ""
	}
}

func (s *sessionState) activeLease(
	roomState *roomSessionState,
) string {
	if s == nil || roomState == nil {
		return ""
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return roomState.leaseID
}

func (s *sessionState) clearActiveLease(
	roomState *roomSessionState,
	expectedLeaseID string,
) bool {
	if s == nil || roomState == nil || expectedLeaseID == "" {
		return false
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if roomState.leaseID != expectedLeaseID {
		return false
	}

	roomState.leaseID = ""

	if s.transmittingRoomID == roomState.roomID {
		s.transmittingRoomID = ""
	}

	return true
}

func (s *sessionState) activateLease(
	roomState *roomSessionState,
	leaseID string,
) {
	if s == nil || roomState == nil || leaseID == "" {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	roomState.leaseID = leaseID
	s.transmittingRoomID = roomState.roomID
}
