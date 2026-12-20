package httpserver

import (
	"net/http"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
)

const (
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
	maxHeaderBytes    = 1 << 20
)

// NewRouterWithWebSocket preserva a inicialização pública sem autenticação.
func NewRouterWithWebSocket(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	recordingHandlers ...*RecordingHandler,
) http.Handler {
	return newRouterWithWebSocket(
		roomHandler,
		nil,
		nil,
		websocketHandler,
		nil,
		nil,
		nil,
		nil,
		recordingHandlers...,
	)
}

// NewAuthenticatedRouterWithWebSocket registra as rotas protegidas
// de salas, gravações e WebSocket.
func NewAuthenticatedRouterWithWebSocket(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	authentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	return newRouterWithWebSocket(
		roomHandler,
		nil,
		nil,
		websocketHandler,
		authentication,
		authentication,
		nil,
		nil,
		recordingHandlers...,
	), nil
}

// NewAuthenticatedRouterWithWebSocketAndOrganizations registra
// as rotas de organizações junto às demais rotas protegidas.
func NewAuthenticatedRouterWithWebSocketAndOrganizations(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	organizationHandler *OrganizationHandler,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	authentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	return newRouterWithWebSocket(
		roomHandler,
		organizationHandler,
		nil,
		websocketHandler,
		authentication,
		authentication,
		nil,
		nil,
		recordingHandlers...,
	), nil
}

// NewAuthenticatedRouterWithWebSocketAndOrganizationManagement
// registra as rotas de consulta e administração de organizações.
func NewAuthenticatedRouterWithWebSocketAndOrganizationManagement(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	organizationHandler *OrganizationHandler,
	managementHandler *OrganizationManagementHandler,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	authentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	return newRouterWithWebSocket(
		roomHandler,
		organizationHandler,
		managementHandler,
		websocketHandler,
		authentication,
		authentication,
		nil,
		nil,
		recordingHandlers...,
	), nil
}

func newRouterWithWebSocket(
	roomHandler *RoomHandler,
	organizationHandler *OrganizationHandler,
	organizationManagementHandler *OrganizationManagementHandler,
	websocketHandler http.Handler,
	apiAuthentication func(http.Handler) http.Handler,
	websocketAuthentication func(http.Handler) http.Handler,
	roomAdministratorIDs []string,
	accessTokenHandler *AccessTokenHandler,
	recordingHandlers ...*RecordingHandler,
) http.Handler {
	mux := http.NewServeMux()

	// Health check permanece público.
	mux.HandleFunc("GET /health", healthHandler)

	// Todas as rotas /api são registradas no submux protegido.
	apiMux := http.NewServeMux()

	if roomHandler != nil {
		if roomAdministratorIDs == nil {
			roomHandler.RegisterRoutes(apiMux)
		} else {
			roomMux := http.NewServeMux()
			roomHandler.RegisterRoutes(roomMux)

			adminOnly := RequireAdministrator(roomAdministratorIDs)
			protectedRoomRoutes := adminOnly(roomMux)

			apiMux.Handle(
				"/api/v1/rooms",
				protectedRoomRoutes,
			)

			apiMux.Handle(
				"/api/v1/rooms/",
				protectedRoomRoutes,
			)
		}
	}

	if organizationHandler != nil {
		organizationHandler.RegisterRoutes(apiMux)
	}

	if accessTokenHandler != nil {
		accessTokenHandler.RegisterRoutes(
			apiMux,
			roomAdministratorIDs,
		)
	}

	if organizationManagementHandler != nil {
		organizationManagementHandler.RegisterRoutes(apiMux)
	}

	for _, recordingHandler := range recordingHandlers {
		if recordingHandler != nil {
			recordingHandler.RegisterRoutes(apiMux)
		}
	}

	var apiHandler http.Handler = apiMux

	if apiAuthentication != nil {
		apiHandler = apiAuthentication(apiHandler)
	}

	mux.Handle("/api/", apiHandler)

	// WebSocket utiliza seu próprio middleware de autenticação.
	if websocketHandler != nil {
		if websocketAuthentication != nil {
			websocketHandler = websocketAuthentication(websocketHandler)
		}

		mux.Handle("GET /ws", websocketHandler)
	}

	return mux
}

func NewRouter(roomHandler *RoomHandler) http.Handler {
	return NewRouterWithWebSocket(roomHandler, nil)
}

func NewHandler() http.Handler {
	return NewRouter(nil)
}

func NewServer(addr string, handler http.Handler) *http.Server {
	if handler == nil {
		handler = NewHandler()
	}

	return &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

func NewAuthenticatedRouterWithWebSocketAndOrganizationManagementAndRoomAdministrators(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	organizationHandler *OrganizationHandler,
	managementHandler *OrganizationManagementHandler,
	administratorIDs []string,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	authentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	if administratorIDs == nil {
		administratorIDs = []string{}
	}

	return newRouterWithWebSocket(
		roomHandler,
		organizationHandler,
		managementHandler,
		websocketHandler,
		authentication,
		authentication,
		administratorIDs,
		nil,
		recordingHandlers...,
	), nil
}

func NewAuthenticatedRouterWithWebSocketAndOrganizationManagementAndAccessTokens(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	organizationHandler *OrganizationHandler,
	managementHandler *OrganizationManagementHandler,
	accessTokenHandler *AccessTokenHandler,
	administratorIDs []string,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	authentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	if administratorIDs == nil {
		administratorIDs = []string{}
	}

	return newRouterWithWebSocket(
		roomHandler,
		organizationHandler,
		managementHandler,
		websocketHandler,
		authentication,
		authentication,
		administratorIDs,
		accessTokenHandler,
		recordingHandlers...,
	), nil
}

// NewAuthenticatedRouterWithWebSocketAndOrganizationManagementAndAccessTokenAuthentication
// mantém JWT nas APIs HTTP e aceita JWT ou tokens lptt_ no WebSocket.
func NewAuthenticatedRouterWithWebSocketAndOrganizationManagementAndAccessTokenAuthentication(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	deviceAuthenticator AuthenticateAccessTokenExecutor,
	userAccessTokenLister ListAccessTokensExecutor,
	sessionRegistry *AccessTokenSessionRegistry,
	organizationHandler *OrganizationHandler,
	managementHandler *OrganizationManagementHandler,
	accessTokenHandler *AccessTokenHandler,
	administratorIDs []string,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	apiAuthentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	websocketAuthentication, err := RequireWebSocketAuthentication(
		verifier,
		deviceAuthenticator,
		userAccessTokenLister,
		sessionRegistry,
	)
	if err != nil {
		return nil, err
	}

	if administratorIDs == nil {
		administratorIDs = []string{}
	}

	return newRouterWithWebSocket(
		roomHandler,
		organizationHandler,
		managementHandler,
		websocketHandler,
		apiAuthentication,
		websocketAuthentication,
		administratorIDs,
		accessTokenHandler,
		recordingHandlers...,
	), nil
}

func NewAuthenticatedRouterWithWebSocketTicketsAndRoomMemberships(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	deviceAuthenticator AuthenticateAccessTokenExecutor,
	userAccessTokenLister ListAccessTokensExecutor,
	sessionRegistry *AccessTokenSessionRegistry,
	ticketStore *WebSocketTicketStore,
	organizationHandler *OrganizationHandler,
	managementHandler *OrganizationManagementHandler,
	accessTokenHandler *AccessTokenHandler,
	administratorIDs []string,
	roomMembershipLister ActiveRoomMembershipLister,
	roomMembershipHandler *RoomMembershipHandler,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	if roomMembershipHandler == nil {
		return nil, application.ErrMissingDependency
	}

	baseRouter, err := NewAuthenticatedRouterWithWebSocketTickets(
		roomHandler,
		websocketHandler,
		verifier,
		deviceAuthenticator,
		userAccessTokenLister,
		sessionRegistry,
		ticketStore,
		organizationHandler,
		managementHandler,
		accessTokenHandler,
		administratorIDs,
		roomMembershipLister,
		recordingHandlers...,
	)
	if err != nil {
		return nil, err
	}

	apiAuthentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()

	roomMembershipHandler.registerRoutes(
		mux,
		apiAuthentication,
	)

	// As demais rotas continuam no roteador existente.
	mux.Handle("/", baseRouter)

	return mux, nil
}

// NewAuthenticatedRouterWithWebSocketTickets registra o roteador
// autenticado com suporte a tickets temporários para WebSocket.
func NewAuthenticatedRouterWithWebSocketTickets(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	deviceAuthenticator AuthenticateAccessTokenExecutor,
	userAccessTokenLister ListAccessTokensExecutor,
	sessionRegistry *AccessTokenSessionRegistry,
	ticketStore *WebSocketTicketStore,
	organizationHandler *OrganizationHandler,
	managementHandler *OrganizationManagementHandler,
	accessTokenHandler *AccessTokenHandler,
	administratorIDs []string,
	roomMembershipLister ActiveRoomMembershipLister,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	apiAuthentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	websocketAuthentication, err := RequireWebSocketAuthenticationWithTickets(
		verifier,
		deviceAuthenticator,
		userAccessTokenLister,
		sessionRegistry,
		ticketStore,
		roomMembershipLister,
	)
	if err != nil {
		return nil, err
	}

	ticketHandler, err := NewWebSocketTicketHandler(ticketStore)
	if err != nil {
		return nil, err
	}

	if administratorIDs == nil {
		administratorIDs = []string{}
	}

	baseRouter := newRouterWithWebSocket(
		roomHandler,
		organizationHandler,
		managementHandler,
		websocketHandler,
		apiAuthentication,
		websocketAuthentication,
		administratorIDs,
		accessTokenHandler,
		recordingHandlers...,
	)

	mux := http.NewServeMux()

	// A rota específica é registrada antes do roteador geral.
	mux.Handle(
		"POST /api/v1/websocket-tickets",
		apiAuthentication(ticketHandler),
	)

	mux.Handle("/", baseRouter)

	return mux, nil
}

func NewAuthenticatedRouterWithWebSocketTicketsAndRoomMembershipsAndRoomPasswords(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	verifier AccessTokenVerifier,
	deviceAuthenticator AuthenticateAccessTokenExecutor,
	userAccessTokenLister ListAccessTokensExecutor,
	sessionRegistry *AccessTokenSessionRegistry,
	ticketStore *WebSocketTicketStore,
	organizationHandler *OrganizationHandler,
	managementHandler *OrganizationManagementHandler,
	accessTokenHandler *AccessTokenHandler,
	administratorIDs []string,
	roomMembershipLister ActiveRoomMembershipLister,
	roomMembershipHandler *RoomMembershipHandler,
	roomPasswordHandler *RoomPasswordHandler,
	recordingHandlers ...*RecordingHandler,
) (http.Handler, error) {
	if roomPasswordHandler == nil {
		return nil, application.ErrMissingDependency
	}

	baseRouter, err := NewAuthenticatedRouterWithWebSocketTicketsAndRoomMemberships(
		roomHandler,
		websocketHandler,
		verifier,
		deviceAuthenticator,
		userAccessTokenLister,
		sessionRegistry,
		ticketStore,
		organizationHandler,
		managementHandler,
		accessTokenHandler,
		administratorIDs,
		roomMembershipLister,
		roomMembershipHandler,
		recordingHandlers...,
	)
	if err != nil {
		return nil, err
	}

	apiAuthentication, err := RequireAuthentication(verifier)
	if err != nil {
		return nil, err
	}

	administratorAuthorization := RequireAdministrator(administratorIDs)

	mux := http.NewServeMux()

	roomPasswordHandler.registerRoutes(
		mux,
		apiAuthentication,
		administratorAuthorization,
	)

	mux.Handle("/", baseRouter)

	return mux, nil
}
