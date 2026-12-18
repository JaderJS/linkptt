package httpserver

import (
	"net/http"
	"time"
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
	authentication func(http.Handler) http.Handler,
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

	if authentication != nil {
		apiHandler = authentication(apiHandler)
	}

	mux.Handle("/api/", apiHandler)

	// WebSocket também exige autenticação quando configurada.
	if websocketHandler != nil {
		if authentication != nil {
			websocketHandler = authentication(websocketHandler)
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
		administratorIDs,
		accessTokenHandler,
		recordingHandlers...,
	), nil
}
