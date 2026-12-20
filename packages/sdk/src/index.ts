export {
  ConnectionSupervisor,
  type ConnectionSupervisorEvents,
  type ConnectionSupervisorOptions,
  type ConnectionSupervisorSnapshot,
  type ConnectionSupervisorStatus,
  type LinkPTTClientFactory,
} from "./connection/connection-supervisor.js";

export type {
  ControlErrorPayload,
  ControlMessage,
} from "./contracts/control-message.js";
export { CONTROL_ERROR_TYPE } from "./contracts/control-message.js";

export type {
  ConnectionState,
  ConnectionStateChange,
  LinkPTTClientEvents,
} from "./client/client-events.js";
export {
  LinkPTTClient,
  type LinkPTTClientOptions,
  type RequestOptions,
} from "./client/linkptt-client.js";

export {
  TypedEventEmitter,
  type EventListener,
  type ListenerErrorHandler,
} from "./events/typed-event-emitter.js";

export {
  LinkPTTError,
  InvalidClientStateError,
  ClientNotConnectedError,
  ClientDisconnectedError,
  RequestTimeoutError,
  RequestAbortedError,
  UnexpectedResponseError,
  RemoteError,
  TransportClosedError,
  InvalidSupervisorOptionsError,
  SupervisorAlreadyStoppedError,
} from "./errors.js";

export type {
  ControlTransport,
  TransportCloseInfo,
} from "./ports/control-transport.js";
export type { Unsubscribe } from "./ports/unsubscribe.js";
export type { TimerScheduler, CancelTimer } from "./ports/timer-scheduler.js";
export { systemTimerScheduler } from "./ports/timer-scheduler.js";
export type { RequestIdFactory } from "./ports/request-id-factory.js";
export { secureRequestIdFactory } from "./ports/request-id-factory.js";

export {
  SessionManager,
  InvalidRoomIdError,
  InvalidRoomResponseError,
  SessionManagerDisposedError,
  type SessionManagerOptions,
} from "./sessions/session-manager.js";
export type {
  JoinRoomOptions,
  LeaveRoomOptions,
  RoomFloorSnapshot,
  RoomFloorStatus,
  RoomJoinedFloorPayload,
  RoomJoinedParticipantPayload,
  RoomJoinedPayload,
  RoomLeftPayload,
  RoomParticipantPayload,
  RoomSessionSnapshot,
  RoomSessionStatus,
  RoomParticipantDetails,
} from "./sessions/session-types.js";
export type {
  RoomErrorEvent,
  RoomLeftEvent,
  RoomParticipantEvent,
  RoomsRestoreCompletedEvent,
  RoomsRestoreStartedEvent,
  SessionManagerEvents,
} from "./sessions/session-events.js";

export {
  FloorControlService,
  FloorNotJoinedError,
  FloorRoomConflictError,
  InvalidFloorResponseError,
  FloorOperationInProgressError,
  FloorRequestAbortedError,
  FloorControlDisposedError,
  type FloorControlServiceOptions,
} from "./floor-control/floor-control-service.js";
export type { FloorControlEvents } from "./floor-control/floor-events.js";
export type {
  FloorControlSnapshot,
  FloorControlStatus,
  FloorDenial,
  FloorErrorEvent,
  FloorLease,
  FloorRemoteLeaseEvent,
  FloorReleasedEvent,
  FloorReleaseOptions,
  FloorRequestOptions,
} from "./floor-control/floor-types.js";

export {
  AudioTransmissionService,
  AudioTransmissionNotAuthorizedError,
  AudioRoomMismatchError,
  AudioRoomNotJoinedError,
  InvalidOpusAudioFrameError,
  AudioTransmissionDisposedError,
  AudioTransportUnavailableError,
  type AudioFloorAuthorization,
  type AudioConnectionSource,
  type AudioTransmissionServiceOptions,
} from "./audio/audio-transmission-service.js";
export {
  OPUS_AUDIO_FLAG_TALKSPURT_START,
  OPUS_AUDIO_FLAG_TALKSPURT_END,
} from "./audio/audio-types.js";
export type {
  AudioTransmissionEvents,
  AudioTransmissionSnapshot,
  AudioFrameReceivedEvent,
  AudioFrameSentEvent,
  AudioTransmissionErrorEvent,
  OpusAudioFrame,
} from "./audio/audio-types.js";
export type { AudioTransport } from "./ports/audio-transport.js";
