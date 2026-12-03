package main

import (
	"fmt"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	clockinfra "github.com/JaderJS/linkptt/internal/server/infrastructure/clock"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/eventbus"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/identity"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/memory"
)

const defaultFloorLeaseTTL = 30 * time.Second

type serverDependencies struct {
	rooms *memory.RoomRepository
	ids   *identity.UUIDGenerator
	clock clockinfra.SystemClock

	joinRoom     *application.JoinRoom
	leaveRoom    *application.LeaveRoom
	requestFloor *application.RequestFloor
	releaseFloor *application.ReleaseFloor

	createRoom *application.CreateRoom
	closeRoom  *application.CloseRoom

	eventBus   *eventbus.EventBus
	renewFloor *application.RenewFloor

	authorizeAudio *application.AuthorizeAudio
}

func newServerDependencies() (serverDependencies, error) {
	rooms := memory.NewRoomRepository()
	ids := identity.NewUUIDGenerator()
	systemClock := clockinfra.NewSystemClock()

	joinRoom, err := application.NewJoinRoom(
		rooms,
		systemClock,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize join room: %w",
			err,
		)
	}

	leaveRoom, err := application.NewLeaveRoom(
		rooms,
		systemClock,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize leave room: %w",
			err,
		)
	}

	requestFloor, err := application.NewRequestFloor(
		rooms,
		ids,
		systemClock,
		defaultFloorLeaseTTL,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize request floor: %w",
			err,
		)
	}

	releaseFloor, err := application.NewReleaseFloor(
		rooms,
		systemClock,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize release floor: %w",
			err,
		)
	}

	renewFloor, err := application.NewRenewFloor(
		rooms,
		systemClock,
		defaultFloorLeaseTTL,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize renew floor: %w",
			err,
		)
	}

	authorizeAudio, err := application.NewAuthorizeAudio(
		rooms,
		systemClock,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize authorize audio: %w",
			err,
		)
	}

	createRoom, err := application.NewCreateRoom(
		rooms,
		ids,
		systemClock,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize create room: %w",
			err,
		)
	}

	closeRoom, err := application.NewCloseRoom(
		rooms,
		rooms,
		systemClock,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize close room: %w",
			err,
		)
	}

	events := eventbus.NewEventBus()

	return serverDependencies{
		rooms:    rooms,
		ids:      ids,
		clock:    systemClock,
		eventBus: events,

		joinRoom:     joinRoom,
		leaveRoom:    leaveRoom,
		requestFloor: requestFloor,
		releaseFloor: releaseFloor,
		renewFloor:   renewFloor,

		authorizeAudio: authorizeAudio,

		createRoom: createRoom,
		closeRoom:  closeRoom,
	}, nil
}
