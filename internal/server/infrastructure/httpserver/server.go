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

func NewRouterWithWebSocket(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	recordingHandlers ...*RecordingHandler,
) http.Handler {
	return newRouterWithWebSocket(
		roomHandler,
		nil,
		websocketHandler,
		nil,
		recordingHandlers...,
	)
}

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
		websocketHandler,
		authentication,
		recordingHandlers...,
	), nil
}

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
		websocketHandler,
		authentication,
		recordingHandlers...,
	), nil
}

func newRouterWithWebSocket(
	roomHandler *RoomHandler,
	organizationHandler *OrganizationHandler,
	websocketHandler http.Handler,
	authentication func(http.Handler) http.Handler,
	recordingHandlers ...*RecordingHandler,
) http.Handler {
	mux := http.NewServeMux()

	// Health check permanece público.
	mux.HandleFunc("GET /health", healthHandler)

	// Todas as rotas /api são registradas no submux.
	apiMux := http.NewServeMux()

	if roomHandler != nil {
		roomHandler.RegisterRoutes(apiMux)
	}

	if organizationHandler != nil {
		organizationHandler.RegisterRoutes(apiMux)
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
