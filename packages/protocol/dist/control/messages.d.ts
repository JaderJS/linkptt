/** Current version of the JSON control envelope implemented by the Go server. */
export declare const CURRENT_PROTOCOL_VERSION: 1;
/** Maximum encoded control message size, in bytes. */
export declare const MAX_CONTROL_MESSAGE_SIZE: number;
/**
 * Known message names. The Go decoder intentionally accepts unknown non-empty
 * message names, so ControlMessageType remains open to future extensions.
 */
export declare const CONTROL_MESSAGE_TYPES: readonly ["room.join", "room.joined", "room.leave", "room.left", "room.participant_joined", "room.participant_left", "ptt.request", "ptt.granted", "ptt.denied", "ptt.renew", "ptt.renewed", "ptt.release", "ptt.released", "ptt.expired", "error"];
export type KnownControlMessageType = (typeof CONTROL_MESSAGE_TYPES)[number];
export type ControlMessageType = KnownControlMessageType | (string & {});
/** Mirrors Go's protocol.ControlMessage JSON field names exactly. */
export interface ControlMessage<TPayload = unknown> {
    version: typeof CURRENT_PROTOCOL_VERSION;
    type: ControlMessageType;
    request_id?: string;
    payload?: TPayload;
}
export interface RoomJoinRequest {
    room_id: string;
}
export interface RoomJoinedParticipant {
    participant_id: string;
    display_name?: string;
}
export interface RoomJoinedFloor {
    participant_id: string;
    lease_id: string;
    expires_at: string;
}
export interface RoomJoined {
    room_id: string;
    participant_id: string;
    participants?: readonly RoomJoinedParticipant[];
    floor?: RoomJoinedFloor | null;
}
export interface RoomLeaveRequest {
    room_id: string;
}
export interface RoomLeft {
    room_id: string;
}
export interface RoomParticipantJoined {
    room_id: string;
    participant_id: string;
    display_name?: string;
}
export interface RoomParticipantLeft {
    room_id: string;
    participant_id: string;
    display_name?: string;
}
export interface PTTRequest {
    room_id: string;
}
export interface PTTRenewRequest {
    room_id: string;
    lease_id: string;
}
/** Go time.Time is represented as an RFC 3339 JSON string. */
export interface PTTGranted {
    room_id: string;
    participant_id: string;
    lease_id: string;
    expires_at: string;
}
export interface PTTRenewed extends PTTGranted {
}
export interface PTTDenied {
    room_id: string;
    code: string;
    message: string;
}
export interface PTTReleaseRequest {
    room_id: string;
    lease_id: string;
}
export interface PTTReleased {
    room_id: string;
    participant_id: string;
    lease_id: string;
}
export interface PTTExpired {
    room_id: string;
    participant_id: string;
    lease_id: string;
}
export interface ErrorPayload {
    code: string;
    message: string;
    retryable: boolean;
}
/** Maps each known control message to its wire payload shape. */
export interface ControlPayloadMap {
    "room.join": RoomJoinRequest;
    "room.joined": RoomJoined;
    "room.leave": RoomLeaveRequest;
    "room.left": RoomLeft;
    "room.participant_joined": RoomParticipantJoined;
    "room.participant_left": RoomParticipantLeft;
    "ptt.request": PTTRequest;
    "ptt.granted": PTTGranted;
    "ptt.denied": PTTDenied;
    "ptt.renew": PTTRenewRequest;
    "ptt.renewed": PTTRenewed;
    "ptt.release": PTTReleaseRequest;
    "ptt.released": PTTReleased;
    "ptt.expired": PTTExpired;
    error: ErrorPayload;
}
export type ControlMessageFor<TType extends KnownControlMessageType> = ControlMessage<ControlPayloadMap[TType]> & {
    type: TType;
};
//# sourceMappingURL=messages.d.ts.map