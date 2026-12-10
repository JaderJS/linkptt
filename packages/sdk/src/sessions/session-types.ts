export type RoomSessionStatus =
  | 'desired'
  | 'joining'
  | 'joined'
  | 'leaving'
  | 'failed';

/**
 * Client-side view of one desired room membership.
 * participantId is scoped to the current WebSocket session and is cleared
 * whenever that connection is replaced.
 */
export interface RoomSessionSnapshot {
  readonly roomId: string;
  readonly desired: boolean;
  readonly status: RoomSessionStatus;
  readonly participantId?: string;
  readonly error?: unknown;
}

export interface JoinRoomOptions {
  readonly signal?: AbortSignal;
  readonly timeoutMs?: number;
}

export interface LeaveRoomOptions {
  readonly signal?: AbortSignal;
  readonly timeoutMs?: number;
}

export interface RoomJoinedPayload {
  readonly room_id: string;
  readonly participant_id: string;
}

export interface RoomLeftPayload {
  readonly room_id: string;
}

export interface RoomParticipantPayload {
  readonly room_id: string;
  readonly participant_id: string;
}
