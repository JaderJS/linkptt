package httpserver

import (
	"net/http"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/authn"
)

type WebSocketTicketHandler struct {
	store *WebSocketTicketStore
}

func NewWebSocketTicketHandler(
	store *WebSocketTicketStore,
) (*WebSocketTicketHandler, error) {
	if store == nil {
		return nil, application.ErrMissingDependency
	}

	return &WebSocketTicketHandler{
		store: store,
	}, nil
}

type websocketTicketResponse struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expires_at"`
}

// POST /api/v1/websocket-tickets
func (h *WebSocketTicketHandler) ServeHTTP(
	w http.ResponseWriter,
	r *http.Request,
) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeAPIError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}

	principal, ok := authn.PrincipalFromContext(r.Context())
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	identity, ok := application.IdentityFromContext(r.Context())
	if !ok || identity.UserID != principal.Subject {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	parts := strings.Fields(r.Header.Get("Authorization"))

	if len(parts) != 2 ||
		!strings.EqualFold(parts[0], "Bearer") {
		writeAPIError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	ticket, expiresAt, err := h.store.Issue(
		parts[1],
		principal.ExpiresAt,
	)
	if err != nil {
		writeAPIError(
			w,
			http.StatusServiceUnavailable,
			"websocket_ticket_unavailable",
		)
		return
	}

	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")

	writeJSONResponse(
		w,
		http.StatusCreated,
		websocketTicketResponse{
			Ticket:    ticket,
			ExpiresAt: expiresAt.UTC(),
		},
	)
}
