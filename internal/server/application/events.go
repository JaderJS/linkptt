package application

import (
	"time"

	"github.com/JaderJS/linkptt/internal/server/domain"
)

type EventType string

const (
	EventRoomCreated EventType = "room.created"
	EventRoomClosed  EventType = "room.closed"

	EventParticipantJoined EventType = "participant.joined"
	EventParticipantLeft   EventType = "participant.left"

	EventFloorGranted  EventType = "floor.granted"
	EventFloorReleased EventType = "floor.released"
	EventFloorExpired  EventType = "floor.expired"
	EventFloorRenewed  EventType = "floor.renewed"
	EventRoomArchived  EventType = "room.archived"
)

// RoomArchived is emitted when a communication room is archived.
type RoomArchived struct {
	EventBase
}

func (RoomArchived) Type() EventType {
	return EventRoomArchived
}

// RoomCreated is emitted when a communication room is created.
type RoomCreated struct {
	EventBase
}

func (RoomCreated) Type() EventType {
	return EventRoomCreated
}

// RoomClosed is emitted when a communication room is closed.
type RoomClosed struct {
	EventBase
}

type FloorRenewed struct {
	EventBase
	Lease domain.FloorLease
}

func (FloorRenewed) Type() EventType {
	return EventFloorRenewed
}

func (RoomClosed) Type() EventType {
	return EventRoomClosed
}

// Event represents an application event.
type Event interface {
	Type() EventType
	RoomID() string
	OccurredAt() time.Time
}

// EventBase contains common event metadata.
type EventBase struct {
	Room string
	At   time.Time
}

func (e EventBase) RoomID() string {
	return e.Room
}

func (e EventBase) OccurredAt() time.Time {
	return e.At
}

// ParticipantJoined is emitted when a participant joins a room.
type ParticipantJoined struct {
	EventBase
	Participant domain.Participant
}

func (ParticipantJoined) Type() EventType {
	return EventParticipantJoined
}

// ParticipantLeft is emitted when a participant leaves a room.
type ParticipantLeft struct {
	EventBase
	Participant domain.Participant
}

func (ParticipantLeft) Type() EventType {
	return EventParticipantLeft
}

// FloorGranted is emitted when a participant receives transmission rights.
type FloorGranted struct {
	EventBase
	Lease domain.FloorLease
}

func (FloorGranted) Type() EventType {
	return EventFloorGranted
}

// FloorReleased is emitted when a transmission lease is released.
type FloorReleased struct {
	EventBase
	Lease domain.FloorLease
}

func (FloorReleased) Type() EventType {
	return EventFloorReleased
}

// FloorExpired is emitted when a transmission lease expires.
type FloorExpired struct {
	EventBase
	Lease domain.FloorLease
}

func (FloorExpired) Type() EventType {
	return EventFloorExpired
}
