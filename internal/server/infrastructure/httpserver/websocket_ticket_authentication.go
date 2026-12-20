package httpserver

import (
	"net/http"
	"strings"

	"github.com/JaderJS/linkptt/internal/server/application"
)

const websocketTicketSubprotocolPrefix = "linkptt-ticket."

// RequireWebSocketAuthenticationWithTickets preserva os métodos atuais
// de autenticação e acrescenta tickets temporários para navegadores.
func RequireWebSocketAuthenticationWithTickets(
	jwtVerifier AccessTokenVerifier,
	deviceAuthenticator AuthenticateAccessTokenExecutor,
	userAccessTokenLister ListAccessTokensExecutor,
	sessionRegistry *AccessTokenSessionRegistry,
	ticketStore *WebSocketTicketStore,
) (func(http.Handler) http.Handler, error) {
	if ticketStore == nil {
		return nil, application.ErrMissingDependency
	}

	legacyAuthentication, err := RequireWebSocketAuthentication(
		jwtVerifier,
		deviceAuthenticator,
		userAccessTokenLister,
		sessionRegistry,
	)
	if err != nil {
		return nil, err
	}

	return func(next http.Handler) http.Handler {
		legacyHandler := legacyAuthentication(next)

		return http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			ticket, present, malformed := extractWebSocketTicket(r)

			if !present {
				legacyHandler.ServeHTTP(w, r)
				return
			}

			if malformed {
				rejectWebSocketAuthentication(w)
				return
			}

			accessToken, ok := ticketStore.Consume(ticket)
			if !ok {
				rejectWebSocketAuthentication(w)
				return
			}

			// O JWT original volta a passar pela mesma autenticação
			// e pelas mesmas verificações de escopo e revogação.
			authenticateUserWebSocket(
				w,
				r,
				next,
				accessToken,
				jwtVerifier,
				userAccessTokenLister,
				sessionRegistry,
			)
		})
	}, nil
}

func extractWebSocketTicket(
	r *http.Request,
) (ticket string, present bool, malformed bool) {
	var tickets []string

	for _, headerValue := range r.Header.Values("Sec-WebSocket-Protocol") {
		for _, protocol := range strings.Split(headerValue, ",") {
			protocol = strings.TrimSpace(protocol)

			if !strings.HasPrefix(
				protocol,
				websocketTicketSubprotocolPrefix,
			) {
				continue
			}

			tickets = append(
				tickets,
				strings.TrimPrefix(
					protocol,
					websocketTicketSubprotocolPrefix,
				),
			)
		}
	}

	if len(tickets) == 0 {
		return "", false, false
	}

	if len(tickets) != 1 || tickets[0] == "" {
		return "", true, true
	}

	return tickets[0], true, false
}
