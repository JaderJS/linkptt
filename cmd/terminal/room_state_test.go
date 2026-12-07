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
