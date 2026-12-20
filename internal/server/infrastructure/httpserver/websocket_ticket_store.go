package httpserver

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
)

const (
	websocketTicketTTL        = 120 * time.Second
	websocketTicketMaxEntries = 10_000
	websocketTicketBytes      = 32
)

var (
	errInvalidWebSocketTicket  = errors.New("invalid websocket ticket")
	errWebSocketTicketCapacity = errors.New("websocket ticket capacity reached")
)

type websocketTicketRecord struct {
	accessToken string
	expiresAt   time.Time
}

// WebSocketTicketStore mantém tickets de uso único em memória.
// O JWT original nunca é enviado ao navegador.
type WebSocketTicketStore struct {
	mu sync.Mutex

	tickets map[[32]byte]websocketTicketRecord

	ttl        time.Duration
	maxEntries int
	now        func() time.Time
	random     io.Reader
}

func NewWebSocketTicketStore() *WebSocketTicketStore {
	return &WebSocketTicketStore{
		tickets:    make(map[[32]byte]websocketTicketRecord),
		ttl:        websocketTicketTTL,
		maxEntries: websocketTicketMaxEntries,
		now:        time.Now,
		random:     rand.Reader,
	}
}

// Issue cria um ticket vinculado ao access token validado pelo middleware.
// A validade do ticket nunca ultrapassa a expiração do JWT original.
func (s *WebSocketTicketStore) Issue(
	accessToken string,
	tokenExpiresAt time.Time,
) (string, time.Time, error) {
	if s == nil {
		return "", time.Time{}, errInvalidWebSocketTicket
	}

	accessToken = strings.TrimSpace(accessToken)

	if accessToken == "" || len(accessToken) > 16*1024 {
		return "", time.Time{}, errInvalidWebSocketTicket
	}

	now := time.Now
	if s.now != nil {
		now = s.now
	}

	currentTime := now().UTC()

	if tokenExpiresAt.IsZero() || !tokenExpiresAt.After(currentTime) {
		return "", time.Time{}, errInvalidWebSocketTicket
	}

	ttl := s.ttl
	if ttl <= 0 {
		ttl = websocketTicketTTL
	}

	expiresAt := currentTime.Add(ttl)
	if tokenExpiresAt.Before(expiresAt) {
		expiresAt = tokenExpiresAt.UTC()
	}

	randomSource := s.random
	if randomSource == nil {
		randomSource = rand.Reader
	}

	secret := make([]byte, websocketTicketBytes)

	if _, err := io.ReadFull(randomSource, secret); err != nil {
		return "", time.Time{}, err
	}

	ticket := base64.RawURLEncoding.EncodeToString(secret)
	key := sha256.Sum256(secret)

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.tickets == nil {
		s.tickets = make(map[[32]byte]websocketTicketRecord)
	}

	s.removeExpiredLocked(currentTime)

	maxEntries := s.maxEntries
	if maxEntries <= 0 {
		maxEntries = websocketTicketMaxEntries
	}

	if len(s.tickets) >= maxEntries {
		return "", time.Time{}, errWebSocketTicketCapacity
	}

	s.tickets[key] = websocketTicketRecord{
		accessToken: accessToken,
		expiresAt:   expiresAt,
	}

	return ticket, expiresAt, nil
}

// Consume remove o ticket do armazenamento, mesmo quando ele já expirou.
// Dessa forma, um ticket válido também não pode ser reutilizado.
func (s *WebSocketTicketStore) Consume(
	ticket string,
) (string, bool) {
	if s == nil || ticket == "" {
		return "", false
	}

	secret, err := base64.RawURLEncoding.DecodeString(ticket)
	if err != nil ||
		len(secret) != websocketTicketBytes ||
		base64.RawURLEncoding.EncodeToString(secret) != ticket {
		return "", false
	}

	key := sha256.Sum256(secret)

	now := time.Now
	if s.now != nil {
		now = s.now
	}

	currentTime := now().UTC()

	s.mu.Lock()
	record, exists := s.tickets[key]

	if exists {
		delete(s.tickets, key)
	}

	s.mu.Unlock()

	if !exists || !currentTime.Before(record.expiresAt) {
		return "", false
	}

	return record.accessToken, true
}

func (s *WebSocketTicketStore) removeExpiredLocked(now time.Time) {
	for key, record := range s.tickets {
		if !now.Before(record.expiresAt) {
			delete(s.tickets, key)
		}
	}
}
