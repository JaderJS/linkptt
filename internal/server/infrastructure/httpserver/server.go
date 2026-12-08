package httpserver

import (
	"net/http"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	idleTimeout       = 60 * time.Second
	maxHeaderBytes    = 1 << 20 // 1 MiB
)

func NewRouterWithWebSocket(
	roomHandler *RoomHandler,
	websocketHandler http.Handler,
	recordingHandlers ...*RecordingHandler,
) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", healthHandler)

	if roomHandler != nil {
		roomHandler.RegisterRoutes(mux)
	}

	for _, recordingHandler := range recordingHandlers {
		if recordingHandler != nil {
			recordingHandler.RegisterRoutes(mux)
		}
	}

	if websocketHandler != nil {
		mux.Handle("GET /ws", websocketHandler)
	}

	return mux
}

func NewRouter(roomHandler *RoomHandler) http.Handler {
	return NewRouterWithWebSocket(roomHandler, nil)
}

// NewHandler creates the HTTP request handler.
func NewHandler() http.Handler {
	return NewRouter(nil)
}

// NewServer creates the HTTP server.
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
