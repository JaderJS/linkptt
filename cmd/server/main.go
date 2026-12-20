package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	wsadapter "github.com/JaderJS/linkptt/internal/server/adapters/websocket"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/httpserver"
)

func main() {
	if err := run(); err != nil {
		log.Fatalf("@Linkptt/server: %v", err)
	}
}

func run() error {
	deps, err := newServerDependencies()
	if err != nil {
		return fmt.Errorf("initialize dependencies: %w", err)
	}
	defer deps.pool.Close()
	defer deps.eventBus.Close()

	log.Printf(
		"@Linkptt/server: dependency graph initialized (repository=%T, id_generator=%T, clock=%T)",
		deps.rooms,
		deps.ids,
		deps.clock,
	)

	addr := strings.TrimSpace(os.Getenv("LINKPTT_SERVER_ADDR"))

	if addr == "" {
		addr = "127.0.0.1:8080"
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}

	roomHandler, err := httpserver.NewRoomHandler(
		deps.createRoom,
		deps.archiveRoom,
		deps.rooms,
		deps.clock,
		deps.eventBus,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize room HTTP handler: %w",
			err,
		)
	}

	roomMembershipHandler, err := httpserver.NewRoomMembershipHandler(
		deps.joinRoomWithPassword,
		deps.listMyRoomMemberships,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize room membership HTTP handler: %w",
			err,
		)
	}

	roomPasswordHandler, err := httpserver.NewRoomPasswordHandler(
		deps.setRoomPassword,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize room password HTTP handler: %w",
			err,
		)
	}

	recordingHandler, err := httpserver.NewRecordingHandler(
		deps.listRoomRecordings,
		deps.getRecording,
		deps.openRecordingAudio,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize recording HTTP handler: %w",
			err,
		)
	}

	organizationHandler, err := httpserver.NewOrganizationHandler(
		deps.createOrganization,
		deps.listMyOrganizations,
		deps.getOrganization,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize organization HTTP handler: %w",
			err,
		)
	}

	organizationManagementHandler := httpserver.NewOrganizationManagementHandler(
		deps.addOrganizationMember,
		deps.changeOrganizationMemberRole,
		deps.setOrganizationMemberStatus,
		deps.removeOrganizationMember,
		deps.transferOrganizationOwnership,
		deps.suspendOrganization,
		deps.reactivateOrganization,
	)

	sessionRegistry := httpserver.NewAccessTokenSessionRegistry()

	websocketTicketStore := httpserver.NewWebSocketTicketStore()

	accessTokenHandler, err := httpserver.NewAccessTokenHandler(
		deps.createAccessToken,
		deps.listAccessTokens,
		deps.revokeAccessToken,
		sessionRegistry,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize access token HTTP handler: %w",
			err,
		)
	}

	subscribeRoom := func(
		roomID string,
		bufferSize int,
	) (wsadapter.RoomEventSubscription, error) {
		return deps.eventBus.SubscribeRoom(roomID, bufferSize)
	}

	audioHub := wsadapter.NewAudioHub()

	audioHandler, err := wsadapter.NewAudioHandler(
		deps.authorizeAudio,
		audioHub,
		deps.recordings,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize websocket audio handler: %w",
			err,
		)
	}

	controlHandler, err := wsadapter.NewControlHandler(
		deps.joinRoom,
		deps.leaveRoom,
		deps.requestFloor,
		deps.renewFloor,
		deps.releaseFloor,
		deps.ids,
		deps.eventBus,
		subscribeRoom,
		audioHandler,
		deps.recordings,
	)

	if err != nil {
		return fmt.Errorf(
			"initialize websocket control handler: %w",
			err,
		)
	}

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	originPatterns, err := parseWebSocketOriginPatterns(
		os.Getenv("LINKPTT_WS_ORIGIN_PATTERNS"),
	)
	if err != nil {
		return fmt.Errorf("parse WebSocket origin patterns: %w", err)
	}

	websocketGateway, err := wsadapter.NewGateway(
		ctx,
		controlHandler,
		wsadapter.GatewayOptions{
			OriginPatterns: originPatterns,
		},
	)
	if err != nil {
		return fmt.Errorf(
			"initialize websocket gateway: %w",
			err,
		)
	}

	accessTokenVerifier, err := newAccessTokenVerifier()
	if err != nil {
		return fmt.Errorf(
			"initialize access token verifier: %w",
			err,
		)
	}

	administratorIDs := parseAdministratorUserIDs(
		os.Getenv("LINKPTT_ADMIN_USER_IDS"),
	)

	if len(administratorIDs) == 0 {
		log.Printf(
			"WARNING: LINKPTT_ADMIN_USER_IDS is empty; room administration will be denied",
		)
	}

	handler, err := httpserver.NewAuthenticatedRouterWithWebSocketTicketsAndRoomMembershipsAndRoomPasswords(
		roomHandler,
		websocketGateway,
		accessTokenVerifier,
		deps.authenticateAccessToken,
		deps.listAccessTokens,
		sessionRegistry,
		websocketTicketStore,
		organizationHandler,
		organizationManagementHandler,
		accessTokenHandler,
		administratorIDs,
		deps.roomMemberships,
		roomMembershipHandler,
		roomPasswordHandler,
		recordingHandler,
	)
	if err != nil {
		return fmt.Errorf(
			"initialize authenticated HTTP router: %w",
			err,
		)
	}

	server := httpserver.NewServer(addr, handler)

	serverErrors := make(chan error, 1)

	go func() {
		err := server.Serve(listener)

		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrors <- err
		}
	}()

	log.Printf("@Linkptt/server: HTTP server listening on %s", addr)

	select {
	case err := <-serverErrors:
		return fmt.Errorf("HTTP server failed: %w", err)

	case <-ctx.Done():
		log.Println("@Linkptt/server: shutdown signal received")

		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("HTTP server shutdown failed: %w", err)
		}

		log.Println("@Linkptt/server: HTTP server stopped")

		return nil
	}
}
