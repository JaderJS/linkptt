package domain

import "errors"

var (
	ErrInvalidRoomID = errors.New(
		"Invalid room ID",
	)

	ErrInvalidParticipantID = errors.New(
		"Invalid participant ID",
	)

	ErrParticipantAlreadyJoined = errors.New(
		"Participant already joined",
	)

	ErrParticipantNotFound = errors.New(
		"Participant not found",
	)

	ErrInvalidLeaseID = errors.New(
		"Invalid floor lease ID",
	)

	ErrInvalidLeaseTTL = errors.New(
		"Invalid floor lease TTL",
	)

	ErrInvalidTime = errors.New(
		"Invalid time",
	)

	ErrFloorBusy = errors.New(
		"Floor is already occupied",
	)

	ErrFloorNotActive = errors.New(
		"No active floor lease",
	)

	ErrFloorNotOwned = errors.New(
		"Floor lease does not belong to participant",
	)

	ErrFloorLeaseExpired = errors.New(
		"Floor lease has expired",
	)

	ErrRoomClosed = errors.New(
		"Room is closed",
	)

	ErrRoomNotEmpty = errors.New(
		"Room has active participants or transmission lease",
	)
	ErrInvalidUserID = errors.New(
		"Invalid user ID",
	)
)
