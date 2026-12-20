export type RoomSessionStatus =
  "desired" | "joining" | "joined" | "leaving" | "failed";

export type RoomFloorStatus = "unknown" | "free" | "held";

export interface RoomParticipantDetails {
  readonly participantId: string;
  readonly displayName?: string;
}

export interface RoomFloorSnapshot {
  readonly status: RoomFloorStatus;
  readonly participantId?: string;
  readonly leaseId?: string;
  readonly expiresAt?: string;
}

export interface RoomJoinedParticipantPayload {
  readonly participant_id: string;
  readonly display_name?: string;
}

export interface RoomJoinedFloorPayload {
  readonly participant_id: string;
  readonly lease_id: string;
  readonly expires_at: string;
}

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
  readonly participants?: readonly string[];
  readonly participantDetails?: readonly RoomParticipantDetails[];
  readonly floor: RoomFloorSnapshot;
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
  readonly participants?: readonly RoomJoinedParticipantPayload[];
  readonly floor?: RoomJoinedFloorPayload | null;
}

export interface RoomLeftPayload {
  readonly room_id: string;
}

export interface RoomParticipantPayload {
  readonly room_id: string;
  readonly participant_id: string;
  readonly display_name?: string;
}
