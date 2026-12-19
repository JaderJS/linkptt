package main

import (
	"errors"
	"testing"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

func TestTerminalRoomRegistryAddAndSelect(t *testing.T) {
	registry := newTerminalRoomRegistry()

	roomA, err := registry.Add(protocol.RoomJoined{
		RoomID:        "room-a",
		ParticipantID: "participant-a",
	})
	if err != nil {
		t.Fatal(err)
	}

	if roomA.roomID != "room-a" {
		t.Fatalf("room ID = %s, want room-a", roomA.roomID)
	}

	if roomA.participantID != "participant-a" {
		t.Fatal("unexpected participant ID")
	}

	_, err = registry.Add(protocol.RoomJoined{
		RoomID:        "room-b",
		ParticipantID: "participant-b",
	})
	if err != nil {
		t.Fatal(err)
	}

	active, err := registry.Active()
	if err != nil {
		t.Fatal(err)
	}

	if active.roomID != "room-b" {
		t.Fatalf("active room = %s, want room-b", active.roomID)
	}

	if err := registry.Select("room-a"); err != nil {
		t.Fatal(err)
	}

	active, err = registry.Active()
	if err != nil {
		t.Fatal(err)
	}

	if active.roomID != "room-a" {
		t.Fatalf("active room = %s, want room-a", active.roomID)
	}
}

func TestTerminalRoomRegistryRejectsDuplicateRoom(t *testing.T) {
	registry := newTerminalRoomRegistry()

	joined := protocol.RoomJoined{
		RoomID:        "room-a",
		ParticipantID: "participant-a",
	}

	if _, err := registry.Add(joined); err != nil {
		t.Fatal(err)
	}

	_, err := registry.Add(joined)

	if !errors.Is(err, errTerminalRoomAlreadyJoined) {
		t.Fatalf(
			"got %v, want errTerminalRoomAlreadyJoined",
			err,
		)
	}
}

func TestTerminalRoomRegistryEnforcesSingleTransmitter(t *testing.T) {
	registry := newTerminalRoomRegistry()

	for _, roomID := range []string{"room-a", "room-b"} {
		_, err := registry.Add(protocol.RoomJoined{
			RoomID:        roomID,
			ParticipantID: "participant-" + roomID,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := registry.SetTransmitting("room-a"); err != nil {
		t.Fatal(err)
	}

	err := registry.SetTransmitting("room-b")

	if !errors.Is(err, errTerminalPTTRoomConflict) {
		t.Fatalf(
			"got %v, want errTerminalPTTRoomConflict",
			err,
		)
	}

	room, exists := registry.Transmitting()
	if !exists || room.roomID != "room-a" {
		t.Fatal("room-a should remain the transmitting room")
	}

	registry.ClearTransmitting("room-a")

	if _, exists := registry.Transmitting(); exists {
		t.Fatal("expected no transmitting room")
	}
}

func TestTerminalRoomRegistryRemovePreservesOtherRooms(t *testing.T) {
	registry := newTerminalRoomRegistry()

	for _, roomID := range []string{"room-a", "room-b"} {
		_, err := registry.Add(protocol.RoomJoined{
			RoomID:        roomID,
			ParticipantID: "participant-" + roomID,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := registry.Select("room-a"); err != nil {
		t.Fatal(err)
	}

	if err := registry.Remove("room-a"); err != nil {
		t.Fatal(err)
	}

	active, err := registry.Active()
	if err != nil {
		t.Fatal(err)
	}

	if active.roomID != "room-b" {
		t.Fatalf("active room = %s, want room-b", active.roomID)
	}

	if len(registry.List()) != 1 {
		t.Fatal("expected only one remaining room")
	}
}

func TestTerminalRoomRegistryCannotRemoveTransmittingRoom(t *testing.T) {
	registry := newTerminalRoomRegistry()

	_, err := registry.Add(protocol.RoomJoined{
		RoomID:        "room-a",
		ParticipantID: "participant-a",
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := registry.SetTransmitting("room-a"); err != nil {
		t.Fatal(err)
	}

	err = registry.Remove("room-a")

	if !errors.Is(err, errTerminalRoomHasActivePTT) {
		t.Fatalf(
			"got %v, want errTerminalRoomHasActivePTT",
			err,
		)
	}
}

func TestTerminalRoomRegistryResetAndRestoreConnection(t *testing.T) {
	registry := newTerminalRoomRegistry()

	for _, roomID := range []string{"room-a", "room-b"} {
		_, err := registry.Add(protocol.RoomJoined{
			RoomID:        roomID,
			ParticipantID: "old-" + roomID,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := registry.Select("room-a"); err != nil {
		t.Fatal(err)
	}

	roomA, _ := registry.Get("room-a")
	roomA.leaseID = "old-lease"
	roomA.sequence = 100
	roomA.audioTimestamp = 96000
	roomA.suppressedFrames = 10

	if err := registry.SetTransmitting("room-a"); err != nil {
		t.Fatal(err)
	}

	registry.ResetConnection()

	if len(registry.List()) != 2 {
		t.Fatal("desired rooms should survive connection reset")
	}

	if _, transmitting := registry.Transmitting(); transmitting {
		t.Fatal("transmitting state should be cleared")
	}

	if roomA.participantID != "" ||
		roomA.leaseID != "" ||
		roomA.leaseKeeper != nil {
		t.Fatal("old participant and lease state should be cleared")
	}

	if roomA.sequence != 0 ||
		roomA.audioTimestamp != 0 ||
		roomA.suppressedFrames != 0 {
		t.Fatal("audio position should be reset for the new participant")
	}

	active, err := registry.Active()
	if err != nil {
		t.Fatal(err)
	}

	if active.roomID != "room-a" {
		t.Fatalf(
			"active room = %s, want room-a",
			active.roomID,
		)
	}

	// Simula o reingresso com uma nova identidade.
	if err := registry.UpdateParticipant(protocol.RoomJoined{
		RoomID:        "room-a",
		ParticipantID: "new-participant-a",
	}); err != nil {
		t.Fatal(err)
	}

	if err := registry.UpdateParticipant(protocol.RoomJoined{
		RoomID:        "room-b",
		ParticipantID: "new-participant-b",
	}); err != nil {
		t.Fatal(err)
	}

	if roomA.participantID != "new-participant-a" {
		t.Fatalf(
			"participant ID = %s, want new-participant-a",
			roomA.participantID,
		)
	}

	active, err = registry.Active()
	if err != nil {
		t.Fatal(err)
	}

	if active.roomID != "room-a" {
		t.Fatal("restoring participants should preserve active room")
	}
}

func TestTerminalRoomRegistryEnsureDesiredRooms(t *testing.T) {
	registry := newTerminalRoomRegistry()

	err := registry.EnsureDesiredRooms([]string{
		"room-b",
		"room-a",
		"room-a",
	})
	if err != nil {
		t.Fatal(err)
	}

	rooms := registry.List()

	if len(rooms) != 2 {
		t.Fatalf("rooms = %d, want 2", len(rooms))
	}

	if rooms[0].roomID != "room-a" ||
		rooms[1].roomID != "room-b" {
		t.Fatalf("unexpected room order: %+v", rooms)
	}

	for _, room := range rooms {
		if room.participantID != "" {
			t.Fatalf(
				"room %s should be pending, participant ID = %s",
				room.roomID,
				room.participantID,
			)
		}
	}

	active, err := registry.Active()
	if err != nil {
		t.Fatal(err)
	}

	if active.roomID != "room-a" {
		t.Fatalf(
			"active room = %s, want room-a",
			active.roomID,
		)
	}
}

func TestTerminalRoomRegistryEnsureDesiredRoomsRejectsInvalidID(
	t *testing.T,
) {
	registry := newTerminalRoomRegistry()

	err := registry.EnsureDesiredRooms([]string{
		"room-a",
		" ",
	})

	if !errors.Is(err, errInvalidTerminalRoom) {
		t.Fatalf(
			"error = %v, want errInvalidTerminalRoom",
			err,
		)
	}

	if len(registry.List()) != 0 {
		t.Fatal("invalid input must not partially modify the registry")
	}
}
