import type { RoomSessionSnapshot } from "./session-types.js";

export interface RoomParticipantEvent {
  readonly roomId: string;
  readonly participantId: string;
  readonly displayName?: string;
}

export interface RoomErrorEvent {
  readonly roomId: string;
  readonly operation: "join" | "leave";
  readonly error: unknown;
}

export interface RoomsRestoreStartedEvent {
  readonly roomIds: readonly string[];
}

export interface RoomsRestoreCompletedEvent {
  readonly joinedRoomIds: readonly string[];
  readonly failedRoomIds: readonly string[];
  readonly interrupted: boolean;
}

export interface RoomLeftEvent {
  readonly roomId: string;
  readonly participantId?: string;
  /** False when the underlying connection was already gone. */
  readonly confirmed: boolean;
}

export interface SessionManagerEvents {
  "room.state": RoomSessionSnapshot;
  "room.joined": RoomSessionSnapshot;
  "room.left": RoomLeftEvent;
  "room.participant.joined": RoomParticipantEvent;
  "room.participant.left": RoomParticipantEvent;
  "room.error": RoomErrorEvent;
  "rooms.restore.started": RoomsRestoreStartedEvent;
  "rooms.restore.completed": RoomsRestoreCompletedEvent;
}
