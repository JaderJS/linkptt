package application

import (
	"context"
	"testing"
	"time"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

func newOperationTestSession(
	t *testing.T,
	buildResponse func(
		protocol.ControlMessage,
	) (protocol.ControlMessage, error),
) *Session {
	t.Helper()

	transport := newFakeTransport()

	transport.onControlWrite = func(
		payload []byte,
	) error {
		request, err := protocol.DecodeControlMessage(payload)
		if err != nil {
			return err
		}

		response, err := buildResponse(request)
		if err != nil {
			return err
		}

		encoded, err := protocol.EncodeControlMessage(response)
		if err != nil {
			return err
		}

		return transport.push(ports.Message{
			Type:    ports.MessageControl,
			Payload: encoded,
		})
	}

	session, err := NewSession(transport)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_ = session.Close()
	})

	return session
}

func newOperationResponse(
	request protocol.ControlMessage,
	messageType protocol.ControlMessageType,
	payload any,
) (protocol.ControlMessage, error) {
	return protocol.NewControlMessage(
		messageType,
		request.RequestID,
		payload,
	)
}

func operationContext(t *testing.T) context.Context {
	t.Helper()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)

	t.Cleanup(cancel)

	return ctx
}

func TestSessionJoinRoom(t *testing.T) {
	session := newOperationTestSession(t, func(
		request protocol.ControlMessage,
	) (protocol.ControlMessage, error) {
		if request.Type != protocol.ControlTypeRoomJoin {
			t.Fatalf("request type = %s, want room.join", request.Type)
		}

		var payload protocol.RoomJoinRequest
		if err := request.DecodePayload(&payload); err != nil {
			return protocol.ControlMessage{}, err
		}

		if payload.RoomID != "room-test" {
			t.Fatalf("room ID = %s, want room-test", payload.RoomID)
		}

		return newOperationResponse(
			request,
			protocol.ControlTypeRoomJoined,
			protocol.RoomJoined{
				RoomID:        "room-test",
				ParticipantID: "participant-test",
			},
		)
	})

	joined, err := session.JoinRoom(operationContext(t), "room-test")
	if err != nil {
		t.Fatal(err)
	}

	if joined.ParticipantID != "participant-test" {
		t.Fatalf("unexpected participant ID: %s", joined.ParticipantID)
	}
}

func TestSessionLeaveRoom(t *testing.T) {
	session := newOperationTestSession(t, func(
		request protocol.ControlMessage,
	) (protocol.ControlMessage, error) {
		if request.Type != protocol.ControlTypeRoomLeave {
			t.Fatalf("request type = %s, want room.leave", request.Type)
		}

		return newOperationResponse(
			request,
			protocol.ControlTypeRoomLeft,
			protocol.RoomLeft{RoomID: "room-test"},
		)
	})

	left, err := session.LeaveRoom(operationContext(t), "room-test")
	if err != nil {
		t.Fatal(err)
	}

	if left.RoomID != "room-test" {
		t.Fatalf("room ID = %s, want room-test", left.RoomID)
	}
}

func TestSessionRequestFloor(t *testing.T) {
	tests := []struct {
		name         string
		responseType protocol.ControlMessageType
		payload      any
		wantGranted  bool
		wantDenied   bool
	}{
		{
			name:         "granted",
			responseType: protocol.ControlTypePTTGranted,
			payload: protocol.PTTGranted{
				RoomID:  "room-test",
				LeaseID: "lease-test",
			},
			wantGranted: true,
		},
		{
			name:         "denied",
			responseType: protocol.ControlTypePTTDenied,
			payload: protocol.PTTDenied{
				RoomID:  "room-test",
				Code:    "floor_busy",
				Message: "Transmission floor is occupied",
			},
			wantDenied: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := newOperationTestSession(t, func(
				request protocol.ControlMessage,
			) (protocol.ControlMessage, error) {
				if request.Type != protocol.ControlTypePTTRequest {
					t.Fatalf("request type = %s, want ptt.request", request.Type)
				}

				return newOperationResponse(
					request,
					tt.responseType,
					tt.payload,
				)
			})

			result, err := session.RequestFloor(
				operationContext(t),
				"room-test",
			)
			if err != nil {
				t.Fatal(err)
			}

			if (result.Granted != nil) != tt.wantGranted {
				t.Fatalf("unexpected granted result: %+v", result)
			}

			if (result.Denied != nil) != tt.wantDenied {
				t.Fatalf("unexpected denied result: %+v", result)
			}
		})
	}
}

func TestSessionRenewFloor(t *testing.T) {
	tests := []struct {
		name         string
		responseType protocol.ControlMessageType
		payload      any
		wantRenewed  bool
		wantExpired  bool
	}{
		{
			name:         "renewed",
			responseType: protocol.ControlTypePTTRenewed,
			payload: protocol.PTTRenewed{
				RoomID:  "room-test",
				LeaseID: "lease-test",
			},
			wantRenewed: true,
		},
		{
			name:         "expired",
			responseType: protocol.ControlTypePTTExpired,
			payload: protocol.PTTExpired{
				RoomID:  "room-test",
				LeaseID: "lease-test",
			},
			wantExpired: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := newOperationTestSession(t, func(
				request protocol.ControlMessage,
			) (protocol.ControlMessage, error) {
				if request.Type != protocol.ControlTypePTTRenew {
					t.Fatalf("request type = %s, want ptt.renew", request.Type)
				}

				var payload protocol.PTTRenewRequest
				if err := request.DecodePayload(&payload); err != nil {
					return protocol.ControlMessage{}, err
				}

				if payload.LeaseID != "lease-test" {
					t.Fatalf("lease ID = %s, want lease-test", payload.LeaseID)
				}

				return newOperationResponse(
					request,
					tt.responseType,
					tt.payload,
				)
			})

			result, err := session.RenewFloor(
				operationContext(t),
				"room-test",
				"lease-test",
			)
			if err != nil {
				t.Fatal(err)
			}

			if (result.Renewed != nil) != tt.wantRenewed {
				t.Fatalf("unexpected renewed result: %+v", result)
			}

			if (result.Expired != nil) != tt.wantExpired {
				t.Fatalf("unexpected expired result: %+v", result)
			}
		})
	}
}

func TestSessionReleaseFloor(t *testing.T) {
	tests := []struct {
		name         string
		responseType protocol.ControlMessageType
		payload      any
		wantReleased bool
		wantExpired  bool
	}{
		{
			name:         "released",
			responseType: protocol.ControlTypePTTReleased,
			payload: protocol.PTTReleased{
				RoomID:  "room-test",
				LeaseID: "lease-test",
			},
			wantReleased: true,
		},
		{
			name:         "expired",
			responseType: protocol.ControlTypePTTExpired,
			payload: protocol.PTTExpired{
				RoomID:  "room-test",
				LeaseID: "lease-test",
			},
			wantExpired: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := newOperationTestSession(t, func(
				request protocol.ControlMessage,
			) (protocol.ControlMessage, error) {
				if request.Type != protocol.ControlTypePTTRelease {
					t.Fatalf("request type = %s, want ptt.release", request.Type)
				}

				return newOperationResponse(
					request,
					tt.responseType,
					tt.payload,
				)
			})

			result, err := session.ReleaseFloor(
				operationContext(t),
				"room-test",
				"lease-test",
			)
			if err != nil {
				t.Fatal(err)
			}

			if (result.Released != nil) != tt.wantReleased {
				t.Fatalf("unexpected released result: %+v", result)
			}

			if (result.Expired != nil) != tt.wantExpired {
				t.Fatalf("unexpected expired result: %+v", result)
			}
		})
	}
}

func TestSessionListAuthorizedRooms(t *testing.T) {
	expected := []string{
		"room-a",
		"room-b",
	}

	session := newOperationTestSession(t, func(
		request protocol.ControlMessage,
	) (protocol.ControlMessage, error) {
		if request.Type != protocol.ControlTypeRoomAccessList {
			t.Fatalf(
				"request type = %s, want %s",
				request.Type,
				protocol.ControlTypeRoomAccessList,
			)
		}

		return newOperationResponse(
			request,
			protocol.ControlTypeRoomAccessListed,
			protocol.RoomAccessListed{
				RoomIDs: expected,
			},
		)
	})

	roomIDs, err := session.ListAuthorizedRooms(
		operationContext(t),
	)
	if err != nil {
		t.Fatal(err)
	}

	if len(roomIDs) != len(expected) {
		t.Fatalf(
			"room IDs = %v, want %v",
			roomIDs,
			expected,
		)
	}

	for i := range expected {
		if roomIDs[i] != expected[i] {
			t.Fatalf(
				"room IDs = %v, want %v",
				roomIDs,
				expected,
			)
		}
	}

	// A aplicação deve devolver uma cópia independente.
	roomIDs[0] = "modified"

	if expected[0] != "room-a" {
		t.Fatal("returned room IDs must not modify the original payload")
	}
}
