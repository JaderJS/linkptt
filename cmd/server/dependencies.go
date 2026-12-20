package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
	clockinfra "github.com/JaderJS/linkptt/internal/server/infrastructure/clock"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/eventbus"
	filesysteminfra "github.com/JaderJS/linkptt/internal/server/infrastructure/filesystem"
	"github.com/JaderJS/linkptt/internal/server/infrastructure/identity"
	postgresinfra "github.com/JaderJS/linkptt/internal/server/infrastructure/postgres"
	recordinginfra "github.com/JaderJS/linkptt/internal/server/infrastructure/recording"
	"github.com/jackc/pgx/v5/pgxpool"
)

const defaultFloorLeaseTTL = 30 * time.Second

type serverDependencies struct {
	rooms         *postgresinfra.RoomRepository
	organizations *postgresinfra.OrganizationRepository

	pool  *pgxpool.Pool
	ids   *identity.UUIDGenerator
	clock clockinfra.SystemClock

	joinRoom     *application.JoinRoom
	leaveRoom    *application.LeaveRoom
	requestFloor *application.RequestFloor
	releaseFloor *application.ReleaseFloor

	accessTokens            *postgresinfra.AccessTokenRepository
	createAccessToken       *application.CreateAccessToken
	listAccessTokens        *application.ListAccessTokens
	revokeAccessToken       *application.RevokeAccessToken
	authenticateAccessToken *application.AuthenticateAccessToken

	createRoom  *application.CreateRoom
	archiveRoom *application.ArchiveRoom

	eventBus   *eventbus.EventBus
	renewFloor *application.RenewFloor

	authorizeAudio *application.AuthorizeAudio
	recordings     *application.RecordingService

	listRoomRecordings *application.ListRoomRecordings
	getRecording       *application.GetRecording
	openRecordingAudio *application.OpenRecordingAudio

	createOrganization  *application.CreateOrganization
	listMyOrganizations *application.ListMyOrganizations
	getOrganization     *application.GetOrganization

	addOrganizationMember         *application.AddOrganizationMember
	changeOrganizationMemberRole  *application.ChangeOrganizationMemberRole
	setOrganizationMemberStatus   *application.SetOrganizationMemberStatus
	removeOrganizationMember      *application.RemoveOrganizationMember
	transferOrganizationOwnership *application.TransferOrganizationOwnership
	suspendOrganization           *application.SuspendOrganization
	reactivateOrganization        *application.ReactivateOrganization

	roomMemberships *postgresinfra.RoomMembershipRepository
	roomCredentials *postgresinfra.RoomCredentialRepository

	roomPasswordHasher *identity.RoomPasswordHasher

	joinRoomWithPassword  *application.JoinRoomWithPassword
	listMyRoomMemberships *application.ListMyRoomMemberships
	setRoomPassword       *application.SetRoomPassword
}

func newServerDependencies() (serverDependencies, error) {
	// rooms := memory.NewRoomRepository()

	databaseURL := strings.TrimSpace(os.Getenv("LINKPTT_DATABASE_URL"))

	if databaseURL == "" {
		return serverDependencies{}, fmt.Errorf(
			"LINKPTT_DATABASE_URL não foi configurada",
		)
	}

	pool, err := postgresinfra.OpenPool(
		context.Background(),
		postgresinfra.PoolConfig{
			URL:         databaseURL,
			MaxConns:    10,
			MinConns:    1,
			PingTimeout: 5 * time.Second,
		},
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"connect to postgres: %w",
			err,
		)
	}

	rooms, err := postgresinfra.NewRoomRepository(pool)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"create postgres room repository: %w",
			err,
		)
	}

	roomMemberships, err := postgresinfra.NewRoomMembershipRepository(pool)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"create postgres room membership repository: %w",
			err,
		)
	}

	roomCredentials, err := postgresinfra.NewRoomCredentialRepository(pool)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"create postgres room credential repository: %w",
			err,
		)
	}

	organizations, err := postgresinfra.NewOrganizationRepository(pool)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"create postgres organization repository: %w",
			err,
		)
	}

	ids := identity.NewUUIDGenerator()
	systemClock := clockinfra.NewSystemClock()

	roomPasswordHasher := identity.NewRoomPasswordHasher()

	joinRoomWithPassword, err := application.NewJoinRoomWithPassword(
		rooms,
		roomCredentials,
		roomMemberships,
		roomPasswordHasher,
		systemClock,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize join room with password: %w",
			err,
		)
	}

	listMyRoomMemberships, err := application.NewListMyRoomMemberships(
		roomMemberships,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize list my room memberships: %w",
			err,
		)
	}

	setRoomPassword, err := application.NewSetRoomPassword(
		rooms,
		roomCredentials,
		roomPasswordHasher,
		systemClock,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize set room password: %w",
			err,
		)
	}

	accessTokens, err := postgresinfra.NewAccessTokenRepository(pool)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"create postgres access token repository: %w",
			err,
		)
	}

	accessTokenSecrets := identity.NewAccessTokenSecretGenerator()

	createAccessToken, err := application.NewCreateAccessToken(
		accessTokens,
		ids,
		accessTokenSecrets,
		systemClock,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize create access token: %w",
			err,
		)
	}

	listAccessTokens, err := application.NewListAccessTokens(
		accessTokens,
		systemClock,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize list access tokens: %w",
			err,
		)
	}

	authenticateAccessToken, err := application.NewAuthenticateAccessToken(
		accessTokens,
		accessTokens,
		systemClock,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize authenticate access token: %w",
			err,
		)
	}

	revokeAccessToken, err := application.NewRevokeAccessToken(
		accessTokens,
		systemClock,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize revoke access token: %w",
			err,
		)
	}

	createOrganization, err := application.NewCreateOrganization(
		organizations,
		ids,
		systemClock,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize create organization: %w",
			err,
		)
	}

	listMyOrganizations, err := application.NewListMyOrganizations(
		organizations,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize list my organizations: %w",
			err,
		)
	}

	getOrganization, err := application.NewGetOrganization(
		organizations,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize get organization: %w",
			err,
		)
	}

	addOrganizationMember, err := application.NewAddOrganizationMember(
		organizations,
		systemClock,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize add organization member: %w",
			err,
		)
	}

	changeOrganizationMemberRole, err := application.NewChangeOrganizationMemberRole(
		organizations,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize change organization member role: %w",
			err,
		)
	}

	setOrganizationMemberStatus, err := application.NewSetOrganizationMemberStatus(
		organizations,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize set organization member status: %w",
			err,
		)
	}

	removeOrganizationMember, err := application.NewRemoveOrganizationMember(
		organizations,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize remove organization member: %w",
			err,
		)
	}

	transferOrganizationOwnership, err := application.NewTransferOrganizationOwnership(
		organizations,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize transfer organization ownership: %w",
			err,
		)
	}

	suspendOrganization, err := application.NewSuspendOrganization(
		organizations,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize suspend organization: %w",
			err,
		)
	}

	reactivateOrganization, err := application.NewReactivateOrganization(
		organizations,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize reactivate organization: %w",
			err,
		)
	}

	// PostgreSQL: metadados das gravações.
	recordingRepository, err := postgresinfra.NewTransmissionRecordingRepository(pool)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"create transmission recording repository: %w",
			err,
		)
	}

	// Filesystem: arquivos de áudio.
	recordingsDir := strings.TrimSpace(os.Getenv("LINKPTT_RECORDINGS_DIR"))
	if recordingsDir == "" {
		recordingsDir = "./.data/recordings"
	}

	recordingStorage, err := filesysteminfra.NewApplicationRecordingStorage(
		recordingsDir,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize recording storage: %w",
			err,
		)
	}

	// Consultas de gravações.
	listRoomRecordings, err := application.NewListRoomRecordings(
		recordingRepository,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize list room recordings: %w",
			err,
		)
	}

	getRecording, err := application.NewGetRecording(
		recordingRepository,
	)
	if err != nil {
		pool.Close()

		return serverDependencies{}, fmt.Errorf(
			"initialize get recording: %w",
			err,
		)
	}

	// Abertura dos arquivos de áudio.
	openRecordingAudio := application.NewOpenRecordingAudio(
		recordingRepository,
		recordingStorage,
	)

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

	streamFactory := func(
		destination io.Writer,
	) (application.RecordingAudioStream, error) {
		return recordinginfra.NewOpusRecordingStream(destination)
	}

	recordings, err := application.NewRecordingService(
		recordingRepository,
		recordingStorage,
		systemClock,
		ids,
		streamFactory,
	)
	if err != nil {
		pool.Close()
		return serverDependencies{}, fmt.Errorf(
			"initialize recording service: %w",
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

	archiveRoom, err := application.NewArchiveRoom(
		rooms,
		rooms,
		systemClock,
	)
	if err != nil {
		return serverDependencies{}, fmt.Errorf(
			"initialize archive room: %w",
			err,
		)
	}

	events := eventbus.NewEventBus()

	return serverDependencies{
		rooms:         rooms,
		organizations: organizations,

		pool:     pool,
		ids:      ids,
		clock:    systemClock,
		eventBus: events,

		joinRoom:     joinRoom,
		leaveRoom:    leaveRoom,
		requestFloor: requestFloor,
		releaseFloor: releaseFloor,
		renewFloor:   renewFloor,

		accessTokens:            accessTokens,
		createAccessToken:       createAccessToken,
		listAccessTokens:        listAccessTokens,
		revokeAccessToken:       revokeAccessToken,
		authenticateAccessToken: authenticateAccessToken,

		authorizeAudio: authorizeAudio,

		createRoom:  createRoom,
		archiveRoom: archiveRoom,

		recordings: recordings,

		listRoomRecordings: listRoomRecordings,
		getRecording:       getRecording,
		openRecordingAudio: openRecordingAudio,

		createOrganization:  createOrganization,
		listMyOrganizations: listMyOrganizations,
		getOrganization:     getOrganization,

		addOrganizationMember:         addOrganizationMember,
		changeOrganizationMemberRole:  changeOrganizationMemberRole,
		setOrganizationMemberStatus:   setOrganizationMemberStatus,
		removeOrganizationMember:      removeOrganizationMember,
		transferOrganizationOwnership: transferOrganizationOwnership,
		suspendOrganization:           suspendOrganization,
		reactivateOrganization:        reactivateOrganization,

		roomMemberships: roomMemberships,
		roomCredentials: roomCredentials,

		roomPasswordHasher: roomPasswordHasher,

		joinRoomWithPassword:  joinRoomWithPassword,
		listMyRoomMemberships: listMyRoomMemberships,
		setRoomPassword:       setRoomPassword,
	}, nil
}
