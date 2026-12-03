package application

import "errors"

var (
	ErrRoomNotFound = errors.New(
		"room not found",
	)

	ErrInvalidCommand = errors.New(
		"invalid application command",
	)

	ErrMissingDependency = errors.New(
		"missing application dependency",
	)

	ErrIDGeneration = errors.New(
		"failed to generate identifier",
	)

	ErrInvalidContext = errors.New(
		"invalid context",
	)
)
