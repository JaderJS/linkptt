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
	ErrTransmissionRecordingNotFound = errors.New(
		"transmission recording not found",
	)
	ErrRecordingAudioNotFound = errors.New(
		"recording audio file not found",
	)
	ErrRecordingStorageFailure = errors.New(
		"recording storage failure",
	)
	ErrRecordingAudioUnavailable = errors.New(
		"recording audio unavailable",
	)
	ErrMissingIdentity = errors.New(
		"authenticated application identity is required",
	)
	ErrOrganizationNotFound = errors.New(
		"organization not found",
	)
	ErrOrganizationForbidden = errors.New(
		"organization operation forbidden",
	)
	ErrAccessTokenSecretGeneration = errors.New(
		"failed to generate access token secret",
	)
	ErrInvalidAccessTokenSecret = errors.New(
		"invalid generated access token secret",
	)
	ErrAccessTokenNotFound = errors.New(
		"access token not found",
	)
	ErrInvalidAccessTokenRecord = errors.New(
		"invalid access token record",
	)
	ErrAccessTokenAlreadyExists = errors.New(
		"access token already exists",
	)
	ErrAccessTokenRoomsUnavailable = errors.New(
		"access token rooms unavailable",
	)
	ErrAccessTokenStateConflict = errors.New(
		"access token state conflict",
	)
	ErrInvalidAccessTokenCredential = errors.New(
		"invalid access token credential",
	)
	ErrInvalidRoomPassword = errors.New(
		"invalid room password",
	)
	ErrRoomMembershipKicked = errors.New(
		"room membership was kicked",
	)
	ErrRoomNotJoinable = errors.New(
		"room is not joinable",
	)
	ErrRoomMembershipSessionRequired = errors.New(
		"room membership requires an authenticated session",
	)
)
