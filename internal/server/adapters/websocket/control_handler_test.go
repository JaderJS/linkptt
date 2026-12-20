package websocket

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	coderws "github.com/coder/websocket"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/domain"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/eventbus"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/httpserver"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/identity"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/memory"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

type controlTestClock struct {
	now time.Time
}

func (c controlTestClock) Now() time.Time {
	return c.now
}

type controlTestIDGenerator struct {
	mu   sync.Mutex
	next uint64
}

func (g *controlTestIDGenerator) NewID() (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	g.next++

	return fmt.Sprintf("participant-test-%03d", g.next), nil
}

func newControlTestClient(
	t *testing.T,
	recordingServices ...RecordingLifecycle,
) (
	*coderws.Conn,
	*memory.RoomRepository,
	*eventbus.EventBus,
	*eventbus.Subscription,
	*httptest.Server,
) {
	return newControlTestClientWithIdentity(
		t,
		application.Identity{
			UserID:      "user-test-001",
			DisplayName: "Operador de Rádio",
		},
		recordingServices...,
	)
}

func newControlTestClientWithIdentity(
	t *testing.T,
	sessionIdentity application.Identity,
	recordingServices ...RecordingLifecycle,
) (
	*coderws.Conn,
	*memory.RoomRepository,
	*eventbus.EventBus,
	*eventbus.Subscription,
	*httptest.Server,
) {
	return newControlTestClientWithOptions(
		t,
		&sessionIdentity,
		nil,
		nil,
		recordingServices...,
	)
}

func newControlTestClientWithRouter(
	t *testing.T,
	routerBuilder func(http.Handler) (http.Handler, error),
	headers http.Header,
	recordingServices ...RecordingLifecycle,
) (
	*coderws.Conn,
	*memory.RoomRepository,
	*eventbus.EventBus,
	*eventbus.Subscription,
	*httptest.Server,
) {
	return newControlTestClientWithOptions(
		t,
		nil,
		routerBuilder,
		headers,
		recordingServices...,
	)
}

func newControlTestClientWithOptions(
	t *testing.T,
	sessionIdentity *application.Identity,
	routerBuilder func(http.Handler) (http.Handler, error),
	headers http.Header,
	recordingServices ...RecordingLifecycle,
) (
	*coderws.Conn,
	*memory.RoomRepository,
	*eventbus.EventBus,
	*eventbus.Subscription,
	*httptest.Server,
) {
	t.Helper()

	ctx := context.Background()

	repository := memory.NewRoomRepository()

	room, err := domain.NewRoom("room-test-001")
	if err != nil {
		t.Fatal(err)
	}

	if err := repository.Create(ctx, room); err != nil {
		t.Fatal(err)
	}

	clock := controlTestClock{
		now: time.Date(
			2026, 12, 3, 12, 0, 0, 0, time.UTC,
		),
	}

	joinRoom, err := application.NewJoinRoom(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	leaveRoom, err := application.NewLeaveRoom(repository, clock)
	if err != nil {
		t.Fatal(err)
	}

	bus := eventbus.NewEventBus()
	t.Cleanup(bus.Close)

	subscription, err := bus.Subscribe(8)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(subscription.Close)

	subscribeRoom := func(
		roomID string,
		bufferSize int,
	) (RoomEventSubscription, error) {
		return bus.SubscribeRoom(roomID, bufferSize)
	}

	floorIDs := identity.NewUUIDGenerator()

	const testFloorLeaseTTL = 30 * time.Second

	requestFloor, err := application.NewRequestFloor(
		repository,
		floorIDs,
		clock,
		testFloorLeaseTTL,
	)
	if err != nil {
		t.Fatal(err)
	}

	renewFloor, err := application.NewRenewFloor(
		repository,
		clock,
		testFloorLeaseTTL,
	)
	if err != nil {
		t.Fatal(err)
	}

	releaseFloor, err := application.NewReleaseFloor(
		repository,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	authorizeAudio, err := application.NewAuthorizeAudio(
		repository,
		clock,
	)
	if err != nil {
		t.Fatal(err)
	}

	audioHub := NewAudioHub()

	audioHandler, err := NewAudioHandler(
		authorizeAudio,
		audioHub,
	)
	if err != nil {
		t.Fatal(err)
	}

	controlHandler, err := NewControlHandler(
		joinRoom,
		leaveRoom,
		requestFloor,
		renewFloor,
		releaseFloor,
		&controlTestIDGenerator{},
		bus,
		subscribeRoom,
		audioHandler,
		recordingServices...,
	)
	if err != nil {
		t.Fatal(err)
	}

	testSessionHandler := SessionHandlerFunc(
		func(
			sessionCtx context.Context,
			connection *Connection,
		) error {
			// Os testes antigos fornecem uma identidade diretamente.
			// O teste autenticado recebe a identidade do middleware.
			if sessionIdentity != nil {
				sessionCtx = application.WithIdentity(
					sessionCtx,
					*sessionIdentity,
				)
			}

			return controlHandler.Serve(
				sessionCtx,
				connection,
			)
		},
	)

	gateway, err := NewGateway(
		ctx,
		testSessionHandler,
		GatewayOptions{},
	)
	if err != nil {
		t.Fatal(err)
	}

	var handler http.Handler = httpserver.NewRouterWithWebSocket(
		nil,
		gateway,
	)

	if routerBuilder != nil {
		handler, err = routerBuilder(gateway)
		if err != nil {
			t.Fatalf("build test HTTP router: %v", err)
		}
	}

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")

	dialCtx, cancel := context.WithTimeout(
		ctx,
		5*time.Second,
	)
	defer cancel()

	var dialOptions *coderws.DialOptions

	if headers != nil {
		dialOptions = &coderws.DialOptions{
			HTTPHeader: headers,
		}
	}

	client, _, err := coderws.Dial(
		dialCtx,
		wsURL+"/ws",
		dialOptions,
	)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}

	t.Cleanup(func() {
		_ = client.CloseNow()
	})

	return client, repository, bus, subscription, server
}

func sendTestControl[T any](
	t *testing.T,
	ctx context.Context,
	client *coderws.Conn,
	messageType protocol.ControlMessageType,
	requestID string,
	payload T,
) {
	t.Helper()

	message, err := protocol.NewControlMessage(
		messageType,
		requestID,
		payload,
	)
	if err != nil {
		t.Fatal(err)
	}

	encoded, err := protocol.EncodeControlMessage(message)
	if err != nil {
		t.Fatal(err)
	}

	if err := client.Write(
		ctx,
		coderws.MessageText,
		encoded,
	); err != nil {
		t.Fatal(err)
	}
}

func readTestControl(
	t *testing.T,
	ctx context.Context,
	client *coderws.Conn,
) protocol.ControlMessage {
	t.Helper()

	messageType, payload, err := client.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if messageType != coderws.MessageText {
		t.Fatalf("message type = %v, want text", messageType)
	}

	message, err := protocol.DecodeControlMessage(payload)
	if err != nil {
		t.Fatal(err)
	}

	return message
}

func TestControlHandlerJoinsAndLeavesRoom(t *testing.T) {
	client, repository, _, subscription, _ :=
		newControlTestClientWithIdentity(
			t,
			application.Identity{
				UserID:      "user-test-001",
				DisplayName: "Operador de Rádio",
			},
		)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomJoin,
		"request-join",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	joined := readTestControl(t, ctx, client)

	if joined.Type != protocol.ControlTypeRoomJoined {
		var payload protocol.ErrorPayload

		if err := joined.DecodePayload(&payload); err != nil {
			t.Fatalf(
				"response type = %s; could not decode error: %v",
				joined.Type,
				err,
			)
		}

		t.Fatalf(
			"join failed: code=%s message=%s",
			payload.Code,
			payload.Message,
		)
	}

	if joined.RequestID != "request-join" {
		t.Fatalf("unexpected request ID: %s", joined.RequestID)
	}

	var joinedPayload protocol.RoomJoined

	if err := joined.DecodePayload(&joinedPayload); err != nil {
		t.Fatal(err)
	}

	if joinedPayload.ParticipantID != "participant-test-001" {
		t.Fatalf("unexpected participant ID: %s", joinedPayload.ParticipantID)
	}

	if joinedPayload.RoomID != "room-test-001" {
		t.Fatalf("unexpected room ID: %s", joinedPayload.RoomID)
	}

	assertControlEvent(
		t,
		subscription.Events(),
		application.EventParticipantJoined,
	)

	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomLeave,
		"request-leave",
		protocol.RoomLeaveRequest{
			RoomID: "room-test-001",
		},
	)

	left := readTestControl(t, ctx, client)

	if left.Type != protocol.ControlTypeRoomLeft {
		t.Fatalf("response type = %s, want room.left", left.Type)
	}

	var leftPayload protocol.RoomLeft

	if err := left.DecodePayload(&leftPayload); err != nil {
		t.Fatal(err)
	}

	if leftPayload.RoomID != "room-test-001" {
		t.Fatalf("unexpected room ID: %s", leftPayload.RoomID)
	}

	assertControlEvent(
		t,
		subscription.Events(),
		application.EventParticipantLeft,
	)

	room, err := repository.FindByID(
		context.Background(),
		"room-test-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if participants := room.Participants(); len(participants) != 0 {
		t.Fatalf("participants = %d, want 0", len(participants))
	}

	if len(joinedPayload.Participants) != 1 {
		t.Fatalf(
			"participants = %d, want 1",
			len(joinedPayload.Participants),
		)
	}

	if got := joinedPayload.Participants[0].DisplayName; got != "Operador de Rádio" {
		t.Fatalf(
			"DisplayName = %q, want %q",
			got,
			"Operador de Rádio",
		)
	}

	if joinedPayload.Participants[0].ParticipantID !=
		joinedPayload.ParticipantID {
		t.Fatal("snapshot must include the joining participant")
	}

	if joinedPayload.Floor != nil {
		t.Fatal("expected empty floor in a new room")
	}
}

func assertControlEvent(
	t *testing.T,
	events <-chan application.Event,
	expectedType application.EventType,
) {
	t.Helper()

	select {
	case event := <-events:
		if event.Type() != expectedType {
			t.Fatalf(
				"event type = %s, want %s",
				event.Type(),
				expectedType,
			)
		}

	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for application event")
	}
}

var _ = json.Valid
var _ = identity.NewUUIDGenerator

func dialControlTestClient(
	t *testing.T,
	server *httptest.Server,
) *coderws.Conn {
	t.Helper()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http")

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	client, _, err := coderws.Dial(ctx, wsURL+"/ws", nil)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}

	t.Cleanup(func() {
		_ = client.CloseNow()
	})

	return client
}

func TestControlHandlerBroadcastsRoomEventsToOtherParticipants(
	t *testing.T,
) {
	clientA, repository, _, _, server := newControlTestClient(t)
	clientB := dialControlTestClient(t, server)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	// Terminal B entra primeiro.
	sendTestControl(
		t,
		ctx,
		clientB,
		protocol.ControlTypeRoomJoin,
		"join-b",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	joinedB := readTestControl(t, ctx, clientB)

	if joinedB.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("terminal B expected room.joined, got %s", joinedB.Type)
	}

	var payloadB protocol.RoomJoined

	if err := joinedB.DecodePayload(&payloadB); err != nil {
		t.Fatal(err)
	}

	// Terminal A entra na mesma sala.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypeRoomJoin,
		"join-a",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	joinedA := readTestControl(t, ctx, clientA)

	if joinedA.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("terminal A expected room.joined, got %s", joinedA.Type)
	}

	var payloadA protocol.RoomJoined

	if err := joinedA.DecodePayload(&payloadA); err != nil {
		t.Fatal(err)
	}

	// B deve receber a notificação de entrada de A.
	participantJoined := readTestControl(t, ctx, clientB)

	if participantJoined.Type != protocol.ControlTypeRoomParticipantJoined {
		t.Fatalf(
			"message type = %s, want room.participant_joined",
			participantJoined.Type,
		)
	}

	var participantJoinedPayload protocol.RoomParticipantJoined

	if err := participantJoined.DecodePayload(&participantJoinedPayload); err != nil {
		t.Fatal(err)
	}

	if participantJoinedPayload.ParticipantID != payloadA.ParticipantID {
		t.Fatal("terminal B received an unexpected participant ID")
	}

	// A sai da sala.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypeRoomLeave,
		"leave-a",
		protocol.RoomLeaveRequest{
			RoomID: "room-test-001",
		},
	)

	leftA := readTestControl(t, ctx, clientA)

	if leftA.Type != protocol.ControlTypeRoomLeft {
		t.Fatalf("terminal A expected room.left, got %s", leftA.Type)
	}

	// B deve receber a notificação de saída de A.
	participantLeft := readTestControl(t, ctx, clientB)

	if participantLeft.Type != protocol.ControlTypeRoomParticipantLeft {
		t.Fatalf(
			"message type = %s, want room.participant_left",
			participantLeft.Type,
		)
	}

	var participantLeftPayload protocol.RoomParticipantLeft

	if err := participantLeft.DecodePayload(&participantLeftPayload); err != nil {
		t.Fatal(err)
	}

	if participantLeftPayload.ParticipantID != payloadA.ParticipantID {
		t.Fatal("terminal B received an unexpected leaving participant ID")
	}

	room, err := repository.FindByID(
		context.Background(),
		"room-test-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	participants := room.Participants()

	if len(participants) != 1 {
		t.Fatalf("participants = %d, want 1", len(participants))
	}

	if participants[0].ID != payloadB.ParticipantID {
		t.Fatal("terminal B should remain in the room")
	}
}

func TestControlHandlerPTTLifecycle(t *testing.T) {
	clientA, _, _, _, server := newControlTestClient(t)
	clientB := dialControlTestClient(t, server)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	// Os dois participantes entram na sala.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypeRoomJoin,
		"join-a",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	joinedA := readTestControl(t, ctx, clientA)
	if joinedA.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joinedA.Type)
	}

	sendTestControl(
		t,
		ctx,
		clientB,
		protocol.ControlTypeRoomJoin,
		"join-b",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	joinedB := readTestControl(t, ctx, clientB)
	if joinedB.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joinedB.Type)
	}

	// A notificação da entrada de B pode estar na fila de A.
	event := readTestControl(t, ctx, clientA)
	if event.Type != protocol.ControlTypeRoomParticipantJoined {
		t.Fatalf(
			"expected room.participant_joined, got %s",
			event.Type,
		)
	}

	// A solicita o direito de transmissão.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypePTTRequest,
		"ptt-request-a",
		protocol.PTTRequest{RoomID: "room-test-001"},
	)

	grantedA := readTestControl(t, ctx, clientA)
	if grantedA.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", grantedA.Type)
	}

	var grantedPayload protocol.PTTGranted
	if err := grantedA.DecodePayload(&grantedPayload); err != nil {
		t.Fatal(err)
	}

	if grantedPayload.LeaseID == "" {
		t.Fatal("expected a lease ID")
	}

	// B recebe a concessão de A.
	grantedB := readTestControl(t, ctx, clientB)
	if grantedB.Type != protocol.ControlTypePTTGranted {
		t.Fatalf(
			"terminal B expected ptt.granted, got %s",
			grantedB.Type,
		)
	}

	// B tenta transmitir enquanto A possui o direito.
	sendTestControl(
		t,
		ctx,
		clientB,
		protocol.ControlTypePTTRequest,
		"ptt-request-b",
		protocol.PTTRequest{RoomID: "room-test-001"},
	)

	deniedB := readTestControl(t, ctx, clientB)
	if deniedB.Type != protocol.ControlTypePTTDenied {
		t.Fatalf("expected ptt.denied, got %s", deniedB.Type)
	}

	var deniedPayload protocol.PTTDenied
	if err := deniedB.DecodePayload(&deniedPayload); err != nil {
		t.Fatal(err)
	}

	if deniedPayload.Code != application.FloorDenialCodeBusy {
		t.Fatalf("unexpected denial code: %s", deniedPayload.Code)
	}

	// A renova a sua concessão.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypePTTRenew,
		"ptt-renew-a",
		protocol.PTTRenewRequest{
			RoomID:  "room-test-001",
			LeaseID: grantedPayload.LeaseID,
		},
	)

	renewedA := readTestControl(t, ctx, clientA)
	if renewedA.Type != protocol.ControlTypePTTRenewed {
		t.Fatalf("expected ptt.renewed, got %s", renewedA.Type)
	}

	// B recebe a notificação da renovação.
	renewedB := readTestControl(t, ctx, clientB)
	if renewedB.Type != protocol.ControlTypePTTRenewed {
		t.Fatalf("expected ptt.renewed, got %s", renewedB.Type)
	}

	// A libera a concessão.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypePTTRelease,
		"ptt-release-a",
		protocol.PTTReleaseRequest{
			RoomID:  "room-test-001",
			LeaseID: grantedPayload.LeaseID,
		},
	)

	releasedA := readTestControl(t, ctx, clientA)
	if releasedA.Type != protocol.ControlTypePTTReleased {
		t.Fatalf("expected ptt.released, got %s", releasedA.Type)
	}

	var releasedPayload protocol.PTTReleased
	if err := releasedA.DecodePayload(&releasedPayload); err != nil {
		t.Fatal(err)
	}

	if releasedPayload.LeaseID != grantedPayload.LeaseID {
		t.Fatal("released lease ID does not match granted lease")
	}

	// B recebe a liberação.
	releasedB := readTestControl(t, ctx, clientB)
	if releasedB.Type != protocol.ControlTypePTTReleased {
		t.Fatalf("expected ptt.released, got %s", releasedB.Type)
	}

	var releasedBroadcast protocol.PTTReleased
	if err := releasedB.DecodePayload(&releasedBroadcast); err != nil {
		t.Fatal(err)
	}

	if releasedBroadcast.LeaseID != grantedPayload.LeaseID {
		t.Fatal("broadcast lease ID does not match granted lease")
	}
}

func TestControlHandlerRelaysAudioBetweenWebSocketClients(
	t *testing.T,
) {
	clientA, _, _, _, server := newControlTestClient(t)
	clientB := dialControlTestClient(t, server)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	// Terminal A entra na sala.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypeRoomJoin,
		"join-a",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	joinedA := readTestControl(t, ctx, clientA)
	if joinedA.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joinedA.Type)
	}

	// Terminal B entra na mesma sala.
	sendTestControl(
		t,
		ctx,
		clientB,
		protocol.ControlTypeRoomJoin,
		"join-b",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	joinedB := readTestControl(t, ctx, clientB)
	if joinedB.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joinedB.Type)
	}

	// A recebe o evento de entrada de B.
	participantJoined := readTestControl(t, ctx, clientA)
	if participantJoined.Type != protocol.ControlTypeRoomParticipantJoined {
		t.Fatalf(
			"expected room.participant_joined, got %s",
			participantJoined.Type,
		)
	}

	// Terminal A solicita o direito de transmitir.
	sendTestControl(
		t,
		ctx,
		clientA,
		protocol.ControlTypePTTRequest,
		"ptt-request-a",
		protocol.PTTRequest{
			RoomID: "room-test-001",
		},
	)

	grantedA := readTestControl(t, ctx, clientA)
	if grantedA.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", grantedA.Type)
	}

	// Terminal B recebe a notificação de concessão.
	grantedB := readTestControl(t, ctx, clientB)
	if grantedB.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("terminal B expected ptt.granted, got %s", grantedB.Type)
	}

	// Cria um frame de áudio de teste.
	// Neste momento estamos testando o transporte, não o codec Opus.
	packet, err := protocol.EncodeAudioFrame(
		protocol.AudioFrame{
			Sequence:  1,
			Timestamp: 960,
			Payload:   []byte{0x01, 0x02, 0x03, 0x04},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// A envia o frame como mensagem binária.
	if err := clientA.Write(
		ctx,
		coderws.MessageBinary,
		packet,
	); err != nil {
		t.Fatalf("sending audio frame: %v", err)
	}

	// B deve receber exatamente o mesmo frame.
	messageType, receivedPacket, err := clientB.Read(ctx)
	if err != nil {
		t.Fatalf("receiving audio frame: %v", err)
	}

	if messageType != coderws.MessageBinary {
		t.Fatalf(
			"message type = %v, want binary",
			messageType,
		)
	}

	if !bytes.Equal(receivedPacket, packet) {
		t.Fatalf("received audio packet differs from original")
	}
}

func TestControlHandlerSupportsMultipleRoomsOnSameConnection(t *testing.T) {
	client, repository, _, _, _ := newControlTestClient(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	// Cria uma segunda sala.
	roomB, err := domain.NewRoom("room-test-002")
	if err != nil {
		t.Fatal(err)
	}

	if err := repository.Create(ctx, roomB); err != nil {
		t.Fatal(err)
	}

	// Entra na primeira sala.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomJoin,
		"join-a",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	joinedA := readTestControl(t, ctx, client)

	if joinedA.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined for room A, got %s", joinedA.Type)
	}

	var participantA protocol.RoomJoined

	if err := joinedA.DecodePayload(&participantA); err != nil {
		t.Fatal(err)
	}

	// Sem sair da primeira sala, entra na segunda.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomJoin,
		"join-b",
		protocol.RoomJoinRequest{RoomID: "room-test-002"},
	)

	joinedB := readTestControl(t, ctx, client)

	if joinedB.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined for room B, got %s", joinedB.Type)
	}

	var participantB protocol.RoomJoined

	if err := joinedB.DecodePayload(&participantB); err != nil {
		t.Fatal(err)
	}

	if participantA.ParticipantID == participantB.ParticipantID {
		t.Fatal("each room must have an independent participant ID")
	}

	// Solicita PTT na segunda sala.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRequest,
		"ptt-b",
		protocol.PTTRequest{RoomID: "room-test-002"},
	)

	granted := readTestControl(t, ctx, client)

	if granted.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", granted.Type)
	}

	var lease protocol.PTTGranted

	if err := granted.DecodePayload(&lease); err != nil {
		t.Fatal(err)
	}

	if lease.RoomID != "room-test-002" {
		t.Fatalf("lease room = %s, want room-test-002", lease.RoomID)
	}

	// Tenta solicitar PTT na primeira sala enquanto
	// já transmite na segunda.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRequest,
		"ptt-a",
		protocol.PTTRequest{RoomID: "room-test-001"},
	)

	conflict := readTestControl(t, ctx, client)

	if conflict.Type != protocol.ControlTypeError {
		t.Fatalf("expected error for simultaneous PTT, got %s", conflict.Type)
	}

	var conflictPayload protocol.ErrorPayload

	if err := conflict.DecodePayload(&conflictPayload); err != nil {
		t.Fatal(err)
	}

	if conflictPayload.Code != "ptt_room_conflict" {
		t.Fatalf("unexpected error code: %s", conflictPayload.Code)
	}

	// Libera o PTT da segunda sala.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRelease,
		"release-b",
		protocol.PTTReleaseRequest{
			RoomID:  "room-test-002",
			LeaseID: lease.LeaseID,
		},
	)

	released := readTestControl(t, ctx, client)

	if released.Type != protocol.ControlTypePTTReleased {
		t.Fatalf("expected ptt.released, got %s", released.Type)
	}

	// Sai somente da primeira sala.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomLeave,
		"leave-a",
		protocol.RoomLeaveRequest{RoomID: "room-test-001"},
	)

	left := readTestControl(t, ctx, client)

	if left.Type != protocol.ControlTypeRoomLeft {
		t.Fatalf("expected room.left, got %s", left.Type)
	}

	// Confirma que a primeira sala ficou vazia.
	persistedA, err := repository.FindByID(ctx, "room-test-001")
	if err != nil {
		t.Fatal(err)
	}

	if participants := persistedA.Participants(); len(participants) != 0 {
		t.Fatalf("room A participants = %d, want 0", len(participants))
	}

	// Confirma que continua na segunda sala.
	persistedB, err := repository.FindByID(ctx, "room-test-002")
	if err != nil {
		t.Fatal(err)
	}

	participantsB := persistedB.Participants()

	if len(participantsB) != 1 {
		t.Fatalf("room B participants = %d, want 1", len(participantsB))
	}

	if participantsB[0].ID != participantB.ParticipantID {
		t.Fatal("participant in room B does not match the original participant")
	}

	// Confirma que ainda consegue solicitar PTT na segunda sala.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRequest,
		"ptt-b-again",
		protocol.PTTRequest{RoomID: "room-test-002"},
	)

	grantedAgain := readTestControl(t, ctx, client)

	if grantedAgain.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted after leaving room A, got %s", grantedAgain.Type)
	}
}

func TestControlHandlerRoutesV2AudioByRoomID(t *testing.T) {
	sender, repository, _, _, server := newControlTestClient(t)

	receiverA := dialControlTestClient(t, server)
	receiverB := dialControlTestClient(t, server)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		10*time.Second,
	)
	defer cancel()

	// Cria a segunda sala.
	roomB, err := domain.NewRoom("room-test-002")
	if err != nil {
		t.Fatal(err)
	}

	if err := repository.Create(ctx, roomB); err != nil {
		t.Fatal(err)
	}

	// O terminal transmissor entra nas duas salas.
	sendTestControl(t, ctx, sender,
		protocol.ControlTypeRoomJoin, "sender-join-a",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	if got := readTestControl(t, ctx, sender); got.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined A, got %s", got.Type)
	}

	sendTestControl(t, ctx, sender,
		protocol.ControlTypeRoomJoin, "sender-join-b",
		protocol.RoomJoinRequest{RoomID: "room-test-002"},
	)

	if got := readTestControl(t, ctx, sender); got.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined B, got %s", got.Type)
	}

	// Um receptor entra na Sala A.
	sendTestControl(t, ctx, receiverA,
		protocol.ControlTypeRoomJoin, "receiver-a-join",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	if got := readTestControl(t, ctx, receiverA); got.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected receiver A room.joined, got %s", got.Type)
	}

	// O transmissor recebe o evento da entrada do receptor A.
	eventA := readTestControl(t, ctx, sender)
	if eventA.Type != protocol.ControlTypeRoomParticipantJoined {
		t.Fatalf("expected participant_joined A, got %s", eventA.Type)
	}

	// Outro receptor entra na Sala B.
	sendTestControl(t, ctx, receiverB,
		protocol.ControlTypeRoomJoin, "receiver-b-join",
		protocol.RoomJoinRequest{RoomID: "room-test-002"},
	)

	if got := readTestControl(t, ctx, receiverB); got.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected receiver B room.joined, got %s", got.Type)
	}

	// O transmissor recebe o evento da entrada do receptor B.
	eventB := readTestControl(t, ctx, sender)
	if eventB.Type != protocol.ControlTypeRoomParticipantJoined {
		t.Fatalf("expected participant_joined B, got %s", eventB.Type)
	}

	// O transmissor solicita PTT somente na Sala B.
	sendTestControl(t, ctx, sender,
		protocol.ControlTypePTTRequest, "ptt-room-b",
		protocol.PTTRequest{RoomID: "room-test-002"},
	)

	granted := readTestControl(t, ctx, sender)
	if granted.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", granted.Type)
	}

	// O receptor B recebe o evento de concessão.
	receiverGrant := readTestControl(t, ctx, receiverB)
	if receiverGrant.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected receiver B ptt.granted, got %s", receiverGrant.Type)
	}

	// Primeiro enviamos um pacote com RoomID incorreto.
	wrongPacket, err := protocol.EncodeAudioFrame(protocol.AudioFrame{
		RoomID:    "room-test-001",
		Sequence:  1,
		Timestamp: 960,
		Payload:   []byte{0xaa, 0xbb},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := sender.Write(ctx, coderws.MessageBinary, wrongPacket); err != nil {
		t.Fatal(err)
	}

	// Agora enviamos o pacote corretamente identificado como Sala B.
	correctPacket, err := protocol.EncodeAudioFrame(protocol.AudioFrame{
		RoomID:    "room-test-002",
		Sequence:  1,
		Timestamp: 960,
		Payload:   []byte{0x01, 0x02, 0x03, 0x04},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := sender.Write(ctx, coderws.MessageBinary, correctPacket); err != nil {
		t.Fatal(err)
	}

	// B deve receber exclusivamente o pacote correto.
	messageType, receivedPacket, err := receiverB.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if messageType != coderws.MessageBinary {
		t.Fatalf("message type = %v, want binary", messageType)
	}

	if !bytes.Equal(receivedPacket, correctPacket) {
		t.Fatal("receiver B received an unexpected audio packet")
	}

	// A não deve receber áudio da Sala B nem o pacote adulterado.
	quietCtx, quietCancel := context.WithTimeout(ctx, 150*time.Millisecond)
	defer quietCancel()

	_, _, err = receiverA.Read(quietCtx)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("receiver A unexpectedly received data: %v", err)
	}
}

type recordingFinishCall struct {
	RoomID        string
	ParticipantID string
	LeaseID       string
	Reason        domain.RecordingEndReason
}

type recordingLifecycleSpy struct {
	mu       sync.Mutex
	starts   []application.StartRecordingCommand
	finishes []recordingFinishCall
	finished chan struct{}
}

func newRecordingLifecycleSpy() *recordingLifecycleSpy {
	return &recordingLifecycleSpy{
		finished: make(chan struct{}, 8),
	}
}

func (s *recordingLifecycleSpy) Start(
	ctx context.Context,
	command application.StartRecordingCommand,
) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.starts = append(s.starts, command)
	return nil
}

func (s *recordingLifecycleSpy) Finish(
	ctx context.Context,
	roomID string,
	participantID string,
	leaseID string,
	reason domain.RecordingEndReason,
) error {
	s.mu.Lock()
	s.finishes = append(s.finishes, recordingFinishCall{
		RoomID:        roomID,
		ParticipantID: participantID,
		LeaseID:       leaseID,
		Reason:        reason,
	})
	s.mu.Unlock()

	select {
	case s.finished <- struct{}{}:
	default:
	}

	return nil
}

func (s *recordingLifecycleSpy) snapshot() (
	[]application.StartRecordingCommand,
	[]recordingFinishCall,
) {
	s.mu.Lock()
	defer s.mu.Unlock()

	starts := append([]application.StartRecordingCommand(nil), s.starts...)
	finishes := append([]recordingFinishCall(nil), s.finishes...)

	return starts, finishes
}

func TestControlHandlerRecordingLifecycle(t *testing.T) {
	recorder := newRecordingLifecycleSpy()

	client, _, _, _, _ := newControlTestClient(t, recorder)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomJoin,
		"join",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	joined := readTestControl(t, ctx, client)
	if joined.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joined.Type)
	}

	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRequest,
		"ptt-request",
		protocol.PTTRequest{
			RoomID: "room-test-001",
		},
	)

	granted := readTestControl(t, ctx, client)
	if granted.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", granted.Type)
	}

	var lease protocol.PTTGranted
	if err := granted.DecodePayload(&lease); err != nil {
		t.Fatal(err)
	}

	starts, finishes := recorder.snapshot()

	if len(starts) != 1 {
		t.Fatalf("recording starts = %d, want 1", len(starts))
	}

	if starts[0].RoomID != "room-test-001" ||
		starts[0].ParticipantID == "" ||
		starts[0].LeaseID != lease.LeaseID {
		t.Fatalf("unexpected recording start command: %+v", starts[0])
	}

	if starts[0].UserID != "user-test-001" {
		t.Fatalf(
			"recording UserID = %q, want user-test-001",
			starts[0].UserID,
		)
	}

	if starts[0].StartedAt.IsZero() {
		t.Fatal("recording start time must not be zero")
	}

	if len(finishes) != 0 {
		t.Fatalf("recording finishes = %d, want 0", len(finishes))
	}

	// A renewal must not start another recording.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRenew,
		"ptt-renew",
		protocol.PTTRenewRequest{
			RoomID:  "room-test-001",
			LeaseID: lease.LeaseID,
		},
	)

	renewed := readTestControl(t, ctx, client)
	if renewed.Type != protocol.ControlTypePTTRenewed {
		t.Fatalf("expected ptt.renewed, got %s", renewed.Type)
	}

	starts, _ = recorder.snapshot()
	if len(starts) != 1 {
		t.Fatalf("recording starts after renewal = %d, want 1", len(starts))
	}

	// Release must finish the same recording.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRelease,
		"ptt-release",
		protocol.PTTReleaseRequest{
			RoomID:  "room-test-001",
			LeaseID: lease.LeaseID,
		},
	)

	released := readTestControl(t, ctx, client)
	if released.Type != protocol.ControlTypePTTReleased {
		t.Fatalf("expected ptt.released, got %s", released.Type)
	}

	_, finishes = recorder.snapshot()

	if len(finishes) != 1 {
		t.Fatalf("recording finishes = %d, want 1", len(finishes))
	}

	finish := finishes[0]

	if finish.RoomID != "room-test-001" ||
		finish.LeaseID != lease.LeaseID {
		t.Fatalf("unexpected recording finish: %+v", finish)
	}

	if finish.Reason != domain.RecordingEndReleased {
		t.Fatalf(
			"finish reason = %s, want %s",
			finish.Reason,
			domain.RecordingEndReleased,
		)
	}
}
func TestControlHandlerFinishesRecordingWhenLeavingRoom(t *testing.T) {
	recorder := newRecordingLifecycleSpy()

	client, _, _, _, _ := newControlTestClient(t, recorder)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	sendTestControl(t, ctx, client,
		protocol.ControlTypeRoomJoin,
		"join",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	joined := readTestControl(t, ctx, client)
	if joined.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joined.Type)
	}

	sendTestControl(t, ctx, client,
		protocol.ControlTypePTTRequest,
		"ptt-request",
		protocol.PTTRequest{RoomID: "room-test-001"},
	)

	granted := readTestControl(t, ctx, client)
	if granted.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", granted.Type)
	}

	sendTestControl(t, ctx, client,
		protocol.ControlTypeRoomLeave,
		"leave",
		protocol.RoomLeaveRequest{RoomID: "room-test-001"},
	)

	left := readTestControl(t, ctx, client)
	if left.Type != protocol.ControlTypeRoomLeft {
		t.Fatalf("expected room.left, got %s", left.Type)
	}

	_, finishes := recorder.snapshot()

	if len(finishes) != 1 {
		t.Fatalf("recording finishes = %d, want 1", len(finishes))
	}

	if finishes[0].Reason != domain.RecordingEndParticipantLeft {
		t.Fatalf(
			"finish reason = %s, want %s",
			finishes[0].Reason,
			domain.RecordingEndParticipantLeft,
		)
	}
}

func TestControlHandlerFinishesRecordingOnDisconnect(t *testing.T) {
	recorder := newRecordingLifecycleSpy()

	client, _, _, _, _ := newControlTestClient(t, recorder)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	sendTestControl(t, ctx, client,
		protocol.ControlTypeRoomJoin,
		"join",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	joined := readTestControl(t, ctx, client)
	if joined.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joined.Type)
	}

	sendTestControl(t, ctx, client,
		protocol.ControlTypePTTRequest,
		"ptt-request",
		protocol.PTTRequest{RoomID: "room-test-001"},
	)

	granted := readTestControl(t, ctx, client)
	if granted.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", granted.Type)
	}

	if err := client.CloseNow(); err != nil {
		t.Fatalf("closing client: %v", err)
	}

	select {
	case <-recorder.finished:
	case <-time.After(2 * time.Second):
		t.Fatal("recording was not finalized after disconnect")
	}

	_, finishes := recorder.snapshot()

	if len(finishes) != 1 {
		t.Fatalf("recording finishes = %d, want 1", len(finishes))
	}

	if finishes[0].Reason != domain.RecordingEndDisconnected {
		t.Fatalf(
			"finish reason = %s, want %s",
			finishes[0].Reason,
			domain.RecordingEndDisconnected,
		)
	}
}

func TestControlHandlerRoomJoinedIncludesExistingFloor(t *testing.T) {
	clientA, _, _, _, server := newControlTestClient(t)
	clientB := dialControlTestClient(t, server)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	// A entra na sala.
	sendTestControl(
		t, ctx, clientA,
		protocol.ControlTypeRoomJoin,
		"join-a",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	joinedA := readTestControl(t, ctx, clientA)
	if joinedA.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joinedA.Type)
	}

	var payloadA protocol.RoomJoined
	if err := joinedA.DecodePayload(&payloadA); err != nil {
		t.Fatal(err)
	}

	// A conquista o direito de fala.
	sendTestControl(
		t, ctx, clientA,
		protocol.ControlTypePTTRequest,
		"ptt-a",
		protocol.PTTRequest{RoomID: "room-test-001"},
	)

	granted := readTestControl(t, ctx, clientA)
	if granted.Type != protocol.ControlTypePTTGranted {
		t.Fatalf("expected ptt.granted, got %s", granted.Type)
	}

	var lease protocol.PTTGranted
	if err := granted.DecodePayload(&lease); err != nil {
		t.Fatal(err)
	}

	// B entra enquanto A ainda possui o direito de fala.
	sendTestControl(
		t, ctx, clientB,
		protocol.ControlTypeRoomJoin,
		"join-b",
		protocol.RoomJoinRequest{RoomID: "room-test-001"},
	)

	joinedB := readTestControl(t, ctx, clientB)
	if joinedB.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf("expected room.joined, got %s", joinedB.Type)
	}

	var payloadB protocol.RoomJoined
	if err := joinedB.DecodePayload(&payloadB); err != nil {
		t.Fatal(err)
	}

	if len(payloadB.Participants) != 2 {
		t.Fatalf(
			"participants = %d, want 2",
			len(payloadB.Participants),
		)
	}

	if payloadB.Floor == nil {
		t.Fatal("expected active floor in room snapshot")
	}

	if payloadB.Floor.ParticipantID != payloadA.ParticipantID {
		t.Fatalf(
			"floor owner = %s, want %s",
			payloadB.Floor.ParticipantID,
			payloadA.ParticipantID,
		)
	}

	if payloadB.Floor.LeaseID != lease.LeaseID {
		t.Fatalf(
			"floor lease = %s, want %s",
			payloadB.Floor.LeaseID,
			lease.LeaseID,
		)
	}

	if !payloadB.Floor.ExpiresAt.Equal(lease.ExpiresAt) {
		t.Fatal("snapshot floor expiration does not match granted lease")
	}
}

func TestControlHandlerRejectsJoinOutsideCredentialScope(
	t *testing.T,
) {
	client, repository, _, _, _ := newControlTestClientWithIdentity(
		t,
		application.Identity{
			UserID: "terminal-user-001",
			AccessTokenIDs: []string{
				"access-token-001",
			},
			AllowedRoomIDs: []string{
				"another-room",
			},
			RoomAccessRestricted: true,
		},
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomJoin,
		"request-denied",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	response := readTestControl(t, ctx, client)

	if response.Type != protocol.ControlTypeError {
		t.Fatalf(
			"response type = %s, want error",
			response.Type,
		)
	}

	var payload protocol.ErrorPayload

	if err := response.DecodePayload(&payload); err != nil {
		t.Fatal(err)
	}

	if payload.Code != "room_access_denied" {
		t.Fatalf(
			"error code = %q, want room_access_denied",
			payload.Code,
		)
	}

	room, err := repository.FindByID(
		context.Background(),
		"room-test-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if participants := room.Participants(); len(participants) != 0 {
		t.Fatalf(
			"participants = %d, want 0",
			len(participants),
		)
	}
}

type revocationIntegrationVerifier struct{}

func (revocationIntegrationVerifier) Verify(
	_ context.Context,
	rawToken string,
) (*authn.Principal, error) {
	if rawToken != "admin-jwt" {
		return nil, errors.New("invalid test JWT")
	}

	return &authn.Principal{
		Subject: "admin-001",
	}, nil
}

type revocationIntegrationDeviceAuthenticator struct{}

func (revocationIntegrationDeviceAuthenticator) Execute(
	_ context.Context,
	command application.AuthenticateAccessTokenCommand,
) (application.AuthenticateAccessTokenResult, error) {
	if command.Token != "lptt_integration-secret" {
		return application.AuthenticateAccessTokenResult{},
			application.ErrInvalidAccessTokenCredential
	}

	return application.AuthenticateAccessTokenResult{
		TokenID: "device-token-001",
		UserID:  "terminal-user-001",
		RoomIDs: []string{"room-test-001"},
	}, nil
}

type revocationIntegrationTokenCreator struct{}

func (revocationIntegrationTokenCreator) Execute(
	context.Context,
	application.CreateAccessTokenCommand,
) (application.CreateAccessTokenResult, error) {
	return application.CreateAccessTokenResult{}, nil
}

type revocationIntegrationTokenLister struct{}

func (revocationIntegrationTokenLister) Execute(
	_ context.Context,
	command application.ListAccessTokensCommand,
) (application.ListAccessTokensResult, error) {
	return application.ListAccessTokensResult{
		UserID: command.UserID,
		Tokens: []application.AccessTokenListItem{},
	}, nil
}

type revocationIntegrationTokenRevoker struct{}

func (revocationIntegrationTokenRevoker) Execute(
	_ context.Context,
	command application.RevokeAccessTokenCommand,
) (application.RevokeAccessTokenResult, error) {
	if command.TokenID != "device-token-001" {
		return application.RevokeAccessTokenResult{},
			application.ErrAccessTokenNotFound
	}

	return application.RevokeAccessTokenResult{
		TokenID: command.TokenID,
	}, nil
}

func TestAccessTokenRevocationClosesWebSocketAndCleansRoom(
	t *testing.T,
) {
	registry := httpserver.NewAccessTokenSessionRegistry()

	tokenLister := revocationIntegrationTokenLister{}

	routerBuilder := func(
		gateway http.Handler,
	) (http.Handler, error) {
		accessTokenHandler, err := httpserver.NewAccessTokenHandler(
			revocationIntegrationTokenCreator{},
			tokenLister,
			revocationIntegrationTokenRevoker{},
			registry,
		)
		if err != nil {
			return nil, err
		}

		return httpserver.NewAuthenticatedRouterWithWebSocketAndOrganizationManagementAndAccessTokenAuthentication(
			nil,
			gateway,
			revocationIntegrationVerifier{},
			revocationIntegrationDeviceAuthenticator{},
			tokenLister,
			registry,
			nil,
			nil,
			accessTokenHandler,
			[]string{"admin-001"},
		)
	}

	wsHeaders := make(http.Header)
	wsHeaders.Set(
		"Authorization",
		"Bearer lptt_integration-secret",
	)

	recorder := newRecordingLifecycleSpy()

	client, repository, _, _, server := newControlTestClientWithRouter(
		t,
		routerBuilder,
		wsHeaders,
		recorder,
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	// 1. O terminal entra na sala.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomJoin,
		"integration-join",
		protocol.RoomJoinRequest{
			RoomID: "room-test-001",
		},
	)

	joined := readTestControl(t, ctx, client)

	if joined.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf(
			"expected room.joined, got %s",
			joined.Type,
		)
	}

	var joinedPayload protocol.RoomJoined

	if err := joined.DecodePayload(&joinedPayload); err != nil {
		t.Fatal(err)
	}

	// 2. O terminal solicita o floor.
	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypePTTRequest,
		"integration-ptt",
		protocol.PTTRequest{
			RoomID: "room-test-001",
		},
	)

	granted := readTestControl(t, ctx, client)

	if granted.Type != protocol.ControlTypePTTGranted {
		t.Fatalf(
			"expected ptt.granted, got %s",
			granted.Type,
		)
	}

	var grantedPayload protocol.PTTGranted

	if err := granted.DecodePayload(&grantedPayload); err != nil {
		t.Fatal(err)
	}

	// 3. Confirma que o participante realmente existe antes da revogação.
	room, err := repository.FindByID(
		ctx,
		"room-test-001",
	)
	if err != nil {
		t.Fatal(err)
	}

	if room == nil {
		t.Fatal("test room not found")
	}

	if len(room.Participants()) != 1 {
		t.Fatalf(
			"participants before revoke = %d, want 1",
			len(room.Participants()),
		)
	}

	// 4. O administrador revoga o token pela API HTTP.
	revokeRequest, err := http.NewRequestWithContext(
		ctx,
		http.MethodDelete,
		server.URL+"/api/v1/access-tokens/device-token-001",
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}

	revokeRequest.Header.Set(
		"Authorization",
		"Bearer admin-jwt",
	)

	revokeResponse, err := http.DefaultClient.Do(revokeRequest)
	if err != nil {
		t.Fatalf("revoke HTTP request: %v", err)
	}
	defer revokeResponse.Body.Close()

	if revokeResponse.StatusCode != http.StatusNoContent {
		t.Fatalf(
			"revoke status = %d, want %d",
			revokeResponse.StatusCode,
			http.StatusNoContent,
		)
	}

	// 5. O WebSocket deve ser encerrado pelo servidor.
	_, _, readErr := client.Read(ctx)

	if readErr == nil {
		t.Fatal("WebSocket remained open after token revocation")
	}

	var closeErr coderws.CloseError

	if errors.As(readErr, &closeErr) {
		// Quando o fechamento é feito pelo protocolo WebSocket,
		// verificamos também o código de encerramento.
		if closeErr.Code != coderws.StatusNormalClosure {
			t.Errorf(
				"WebSocket close code = %v, want normal closure",
				closeErr.Code,
			)
		}
	} else if !errors.Is(readErr, io.EOF) {
		// Também aceitamos o encerramento do transporte TCP.
		t.Fatalf(
			"expected WebSocket close or EOF after revocation, got %v",
			readErr,
		)
	}

	// 6. Aguarda o cleanup do ControlHandler.
	deadline := time.Now().Add(2 * time.Second)

	for {
		room, err = repository.FindByID(
			context.Background(),
			"room-test-001",
		)
		if err != nil {
			t.Fatal(err)
		}

		if room == nil {
			t.Fatal("room disappeared during session cleanup")
		}

		if len(room.Participants()) == 0 {
			break
		}

		if time.Now().After(deadline) {
			t.Fatalf(
				"participant was not removed; remaining=%v",
				room.Participants(),
			)
		}

		time.Sleep(10 * time.Millisecond)
	}

	// O participante também deve ter liberado o floor.
	fixedTime := time.Date(
		2026, 12, 3, 12, 0, 0, 0, time.UTC,
	)

	if _, active := room.CurrentFloor(fixedTime); active {
		t.Fatal("floor remained active after session revocation")
	}

	// 7. A gravação deve ser finalizada como desconexão.
	select {
	case <-recorder.finished:
	case <-ctx.Done():
		t.Fatal("recording was not finalized after token revocation")
	}

	_, finishes := recorder.snapshot()

	if len(finishes) != 1 {
		t.Fatalf(
			"recording finishes = %d, want 1",
			len(finishes),
		)
	}

	if finishes[0].Reason != domain.RecordingEndDisconnected {
		t.Fatalf(
			"recording finish reason = %s, want %s",
			finishes[0].Reason,
			domain.RecordingEndDisconnected,
		)
	}

	if finishes[0].ParticipantID != joinedPayload.ParticipantID {
		t.Fatal("recording was finalized for an unexpected participant")
	}

	if finishes[0].LeaseID != grantedPayload.LeaseID {
		t.Fatal("recording was finalized for an unexpected lease")
	}
}

func TestControlHandlerReturnsCredentialRoomList(t *testing.T) {
	sessionIdentity := application.Identity{
		UserID: "user-test-001",
		AllowedRoomIDs: []string{
			"room-test-001",
			"room-test-002",
		},
		RoomAccessRestricted: true,
	}

	client, repository, _, _, _ :=
		newControlTestClientWithIdentity(
			t,
			sessionIdentity,
		)

	// Cria também a segunda sala para que ambas existam
	// no repositório utilizado pelo teste.
	secondRoom, err := domain.NewRoom("room-test-002")
	if err != nil {
		t.Fatal(err)
	}

	if err := repository.Create(
		context.Background(),
		secondRoom,
	); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomAccessList,
		"request-room-list",
		protocol.RoomAccessListRequest{},
	)

	response := readTestControl(t, ctx, client)

	if response.Type != protocol.ControlTypeRoomAccessListed {
		t.Fatalf(
			"response type = %s, want %s",
			response.Type,
			protocol.ControlTypeRoomAccessListed,
		)
	}

	if response.RequestID != "request-room-list" {
		t.Fatalf(
			"RequestID = %q, want %q",
			response.RequestID,
			"request-room-list",
		)
	}

	var payload protocol.RoomAccessListed

	if err := response.DecodePayload(&payload); err != nil {
		t.Fatal(err)
	}

	expected := []string{
		"room-test-001",
		"room-test-002",
	}

	if len(payload.RoomIDs) != len(expected) {
		t.Fatalf(
			"RoomIDs = %v, want %v",
			payload.RoomIDs,
			expected,
		)
	}

	for i := range expected {
		if payload.RoomIDs[i] != expected[i] {
			t.Fatalf(
				"RoomIDs = %v, want %v",
				payload.RoomIDs,
				expected,
			)
		}
	}
}

func TestControlHandlerRejectsRoomListWithoutRestrictedIdentity(
	t *testing.T,
) {
	client, _, _, _, _ := newControlTestClient(t)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	sendTestControl(
		t,
		ctx,
		client,
		protocol.ControlTypeRoomAccessList,
		"request-room-list",
		protocol.RoomAccessListRequest{},
	)

	response := readTestControl(t, ctx, client)

	if response.Type != protocol.ControlTypeError {
		t.Fatalf(
			"response type = %s, want %s",
			response.Type,
			protocol.ControlTypeError,
		)
	}

	var payload protocol.ErrorPayload

	if err := response.DecodePayload(&payload); err != nil {
		t.Fatal(err)
	}

	if payload.Code != "room_access_scope_unavailable" {
		t.Fatalf(
			"error code = %q, want room_access_scope_unavailable",
			payload.Code,
		)
	}
}
