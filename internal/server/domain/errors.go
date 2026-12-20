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

	ErrInvalidOrganizationID = errors.New(
		"Invalid organization ID",
	)

	ErrInvalidOrganizationName = errors.New(
		"Invalid organization name",
	)

	ErrInvalidOrganizationRole = errors.New(
		"Invalid organization role",
	)

	ErrInvalidOrganizationMemberStatus = errors.New(
		"Invalid organization member status",
	)

	ErrOrganizationMemberAlreadyExists = errors.New(
		"Organization member already exists",
	)

	ErrOrganizationMemberNotFound = errors.New(
		"Organization member not found",
	)

	ErrOrganizationOwnerProtected = errors.New(
		"Organization owner cannot be removed, suspended or demoted",
	)

	ErrOrganizationMemberSuspended = errors.New(
		"Organization member is suspended",
	)

	ErrOrganizationSuspended = errors.New(
		"Organization is suspended",
	)
	ErrInvalidOrganizationStatus = errors.New(
		"Invalid organization status",
	)
	ErrInvalidRoomName = errors.New(
		"Invalid room name",
	)
	ErrInvalidAccessTokenID = errors.New(
		"Invalid access token ID",
	)
	ErrInvalidAccessTokenName = errors.New(
		"Invalid access token name",
	)
	ErrInvalidAccessTokenHash = errors.New(
		"Invalid access token hash",
	)
	ErrInvalidAccessTokenPrefix = errors.New(
		"Invalid access token prefix",
	)
	ErrInvalidAccessTokenRooms = errors.New(
		"Invalid access token rooms",
	)
	ErrAccessTokenExpired = errors.New(
		"Access token has expired",
	)
	ErrAccessTokenRevoked = errors.New(
		"Access token has been revoked",
	)
	ErrInvalidRoomMembership = errors.New(
		"Invalid room membership",
	)
	ErrRoomMembershipAlreadyExists = errors.New(
		"Room membership already exists",
	)
	ErrRoomMembershipNotFound = errors.New(
		"Room membership not found",
	)
	ErrRoomCredentialNotFound = errors.New(
		"Room credential not found",
	)
)
