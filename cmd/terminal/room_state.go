package main

import (
	"errors"
	"sort"
	"strings"

	"github.com/JaderJS/linkptt/internal/terminal/application"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

var (
	errTerminalRoomAlreadyJoined = errors.New(
		"terminal already joined this room",
	)

	errTerminalRoomNotJoined = errors.New(
		"terminal is not joined to this room",
	)

	errTerminalRoomHasActivePTT = errors.New(
		"cannot remove a room with active PTT",
	)

	errTerminalPTTRoomConflict = errors.New(
		"terminal already has an active PTT in another room",
	)

	errInvalidTerminalRoom = errors.New(
		"invalid terminal room",
	)
)

// terminalRoomState mantém o estado local de uma sala.
type terminalRoomState struct {
	roomID        string
	participantID string

	leaseID     string
	leaseKeeper *application.FloorLeaseKeeper

	sequence         uint32
	audioTimestamp   uint32
	suppressedFrames uint64
}

// terminalRoomRegistry gerencia as salas de uma conexão terminal.
type terminalRoomRegistry struct {
	rooms map[string]*terminalRoomState

	activeRoomID       string
	transmittingRoomID string
}

func newTerminalRoomRegistry() *terminalRoomRegistry {
	return &terminalRoomRegistry{
		rooms: make(map[string]*terminalRoomState),
	}
}

// EnsureDesiredRooms registra as salas autorizadas pela credencial
// como salas desejadas, ainda sem participação ativa no servidor.
func (r *terminalRoomRegistry) EnsureDesiredRooms(
	roomIDs []string,
) error {
	if r == nil {
		return errInvalidTerminalRoom
	}

	if r.rooms == nil {
		r.rooms = make(map[string]*terminalRoomState)
	}

	normalized := make([]string, 0, len(roomIDs))
	seen := make(map[string]struct{}, len(roomIDs))

	// Primeiro validamos toda a lista para evitar alterações parciais.
	for _, roomID := range roomIDs {
		if roomID == "" || strings.TrimSpace(roomID) != roomID {
			return errInvalidTerminalRoom
		}

		if _, exists := seen[roomID]; exists {
			continue
		}

		seen[roomID] = struct{}{}
		normalized = append(normalized, roomID)
	}

	// A ordenação garante uma seleção inicial determinística.
	sort.Strings(normalized)

	for _, roomID := range normalized {
		if _, exists := r.rooms[roomID]; exists {
			continue
		}

		r.rooms[roomID] = &terminalRoomState{
			roomID: roomID,
		}

		// Na inicialização, seleciona a primeira sala.
		if r.activeRoomID == "" {
			r.activeRoomID = roomID
		}
	}

	return nil
}

// Add registra uma sala após a confirmação do servidor.
func (r *terminalRoomRegistry) Add(
	joined protocol.RoomJoined,
) (*terminalRoomState, error) {
	if r == nil ||
		strings.TrimSpace(joined.RoomID) != joined.RoomID ||
		joined.RoomID == "" ||
		strings.TrimSpace(joined.ParticipantID) != joined.ParticipantID ||
		joined.ParticipantID == "" {
		return nil, errInvalidTerminalRoom
	}

	if _, exists := r.rooms[joined.RoomID]; exists {
		return nil, errTerminalRoomAlreadyJoined
	}

	room := &terminalRoomState{
		roomID:        joined.RoomID,
		participantID: joined.ParticipantID,
	}

	r.rooms[room.roomID] = room

	// A sala recém-ingressada passa a ser a selecionada.
	r.activeRoomID = room.roomID

	return room, nil
}

// Get retorna uma sala pelo identificador.
func (r *terminalRoomRegistry) Get(
	roomID string,
) (*terminalRoomState, bool) {
	if r == nil {
		return nil, false
	}

	room, exists := r.rooms[roomID]
	return room, exists
}

// Active retorna a sala atualmente selecionada.
func (r *terminalRoomRegistry) Active() (*terminalRoomState, error) {
	if r == nil || r.activeRoomID == "" {
		return nil, errTerminalRoomNotJoined
	}

	room, exists := r.rooms[r.activeRoomID]
	if !exists {
		return nil, errTerminalRoomNotJoined
	}

	return room, nil
}

// Select seleciona uma sala já ingressada.
func (r *terminalRoomRegistry) Select(roomID string) error {
	if r == nil {
		return errTerminalRoomNotJoined
	}

	if _, exists := r.rooms[roomID]; !exists {
		return errTerminalRoomNotJoined
	}

	r.activeRoomID = roomID

	return nil
}

// SetTransmitting registra a sala que possui o PTT ativo.
func (r *terminalRoomRegistry) SetTransmitting(roomID string) error {
	if r == nil {
		return errTerminalRoomNotJoined
	}

	if _, exists := r.rooms[roomID]; !exists {
		return errTerminalRoomNotJoined
	}

	if r.transmittingRoomID != "" &&
		r.transmittingRoomID != roomID {
		return errTerminalPTTRoomConflict
	}

	r.transmittingRoomID = roomID

	return nil
}

// ClearTransmitting limpa o estado de transmissão da sala informada.
func (r *terminalRoomRegistry) ClearTransmitting(roomID string) {
	if r == nil {
		return
	}

	if r.transmittingRoomID == roomID {
		r.transmittingRoomID = ""
	}
}

// Transmitting retorna a sala que possui o PTT ativo.
func (r *terminalRoomRegistry) Transmitting() (*terminalRoomState, bool) {
	if r == nil || r.transmittingRoomID == "" {
		return nil, false
	}

	room, exists := r.rooms[r.transmittingRoomID]
	return room, exists
}

// Remove remove uma sala após a confirmação de saída do servidor.
func (r *terminalRoomRegistry) Remove(
	roomID string,
) error {
	if r == nil {
		return errTerminalRoomNotJoined
	}

	if _, exists := r.rooms[roomID]; !exists {
		return errTerminalRoomNotJoined
	}

	if r.transmittingRoomID == roomID {
		return errTerminalRoomHasActivePTT
	}

	delete(r.rooms, roomID)

	if r.activeRoomID == roomID {
		r.activeRoomID = ""

		// Seleção determinística de outra sala disponível.
		roomIDs := make([]string, 0, len(r.rooms))

		for id := range r.rooms {
			roomIDs = append(roomIDs, id)
		}

		sort.Strings(roomIDs)

		if len(roomIDs) > 0 {
			r.activeRoomID = roomIDs[0]
		}
	}

	return nil
}

// List retorna todas as salas em ordem determinística.
func (r *terminalRoomRegistry) List() []*terminalRoomState {
	if r == nil {
		return nil
	}

	roomIDs := make([]string, 0, len(r.rooms))

	for roomID := range r.rooms {
		roomIDs = append(roomIDs, roomID)
	}

	sort.Strings(roomIDs)

	result := make([]*terminalRoomState, 0, len(roomIDs))

	for _, roomID := range roomIDs {
		result = append(result, r.rooms[roomID])
	}

	return result
}

// UpdateParticipant atualiza a identidade da participação
// após a reconexão.
//
// A sala precisa continuar registrada como desejada.
func (r *terminalRoomRegistry) UpdateParticipant(
	joined protocol.RoomJoined,
) error {
	if r == nil ||
		strings.TrimSpace(joined.RoomID) != joined.RoomID ||
		joined.RoomID == "" ||
		strings.TrimSpace(joined.ParticipantID) != joined.ParticipantID ||
		joined.ParticipantID == "" {
		return errInvalidTerminalRoom
	}

	room, exists := r.rooms[joined.RoomID]
	if !exists {
		return errTerminalRoomNotJoined
	}

	room.participantID = joined.ParticipantID
	room.leaseID = ""
	room.leaseKeeper = nil

	// Novo participante: inicia uma nova sequência de áudio.
	room.sequence = 0
	room.audioTimestamp = 0
	room.suppressedFrames = 0

	return nil
}

// ResetConnection invalida os dados pertencentes à conexão anterior,
// preservando a lista de salas desejadas e a sala selecionada.
func (r *terminalRoomRegistry) ResetConnection() {
	if r == nil {
		return
	}

	for _, room := range r.rooms {
		if room.leaseKeeper != nil {
			room.leaseKeeper.Stop()
		}

		room.participantID = ""
		room.leaseID = ""
		room.leaseKeeper = nil

		room.sequence = 0
		room.audioTimestamp = 0
		room.suppressedFrames = 0
	}

	r.transmittingRoomID = ""
}
