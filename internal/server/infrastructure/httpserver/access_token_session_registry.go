package httpserver

import (
	"context"
	"errors"
	"strings"
	"sync"
)

var errInvalidAccessTokenSessionRegistration = errors.New(
	"invalid access token session registration",
)

// AccessTokenSessionRegistry mantém o registro das conexões WebSocket
// associadas a cada token de acesso.
type AccessTokenSessionRegistry struct {
	mu sync.Mutex

	nextID   uint64
	sessions map[string]map[uint64]context.CancelFunc
}

func NewAccessTokenSessionRegistry() *AccessTokenSessionRegistry {
	return &AccessTokenSessionRegistry{
		sessions: make(
			map[string]map[uint64]context.CancelFunc,
		),
	}
}

// Register associa uma sessão a um ou mais tokens.
//
// Retorna uma função que deve ser chamada quando a sessão terminar,
// removendo os vínculos do registro.
func (r *AccessTokenSessionRegistry) Register(
	accessTokenIDs []string,
	cancel context.CancelFunc,
) (func(), error) {
	if r == nil || cancel == nil {
		return nil, errInvalidAccessTokenSessionRegistration
	}

	tokenIDs := make([]string, 0, len(accessTokenIDs))
	seen := make(map[string]struct{}, len(accessTokenIDs))

	for _, tokenID := range accessTokenIDs {
		tokenID = strings.TrimSpace(tokenID)

		if tokenID == "" {
			return nil, errInvalidAccessTokenSessionRegistration
		}

		if _, exists := seen[tokenID]; exists {
			continue
		}

		seen[tokenID] = struct{}{}
		tokenIDs = append(tokenIDs, tokenID)
	}

	// Uma conexão JWT sem tokens ativos não possui autorização
	// para salas e, portanto, não precisa ser registrada.
	if len(tokenIDs) == 0 {
		return func() {}, nil
	}

	r.mu.Lock()

	if r.sessions == nil {
		r.sessions = make(
			map[string]map[uint64]context.CancelFunc,
		)
	}

	r.nextID++
	registrationID := r.nextID

	for _, tokenID := range tokenIDs {
		sessions := r.sessions[tokenID]

		if sessions == nil {
			sessions = make(
				map[uint64]context.CancelFunc,
			)
			r.sessions[tokenID] = sessions
		}

		sessions[registrationID] = cancel
	}

	r.mu.Unlock()

	var once sync.Once

	unregister := func() {
		once.Do(func() {
			r.mu.Lock()
			defer r.mu.Unlock()

			for _, tokenID := range tokenIDs {
				sessions := r.sessions[tokenID]

				delete(sessions, registrationID)

				if len(sessions) == 0 {
					delete(r.sessions, tokenID)
				}
			}
		})
	}

	return unregister, nil
}

// CancelSessions cancela todas as conexões associadas ao token informado.
func (r *AccessTokenSessionRegistry) CancelSessions(tokenID string) {
	if r == nil {
		return
	}

	tokenID = strings.TrimSpace(tokenID)
	if tokenID == "" {
		return
	}

	r.mu.Lock()

	sessions := r.sessions[tokenID]

	cancellations := make(
		[]context.CancelFunc,
		0,
		len(sessions),
	)

	for _, cancel := range sessions {
		cancellations = append(cancellations, cancel)
	}

	r.mu.Unlock()

	// Executamos os cancelamentos fora do mutex para não manter
	// o registro bloqueado enquanto as sessões são encerradas.
	for _, cancel := range cancellations {
		cancel()
	}
}
