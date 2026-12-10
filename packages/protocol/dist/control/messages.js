/** Current version of the JSON control envelope implemented by the Go server. */
export const CURRENT_PROTOCOL_VERSION = 1;
/** Maximum encoded control message size, in bytes. */
export const MAX_CONTROL_MESSAGE_SIZE = 64 * 1024;
/**
 * Known message names. The Go decoder intentionally accepts unknown non-empty
 * message names, so ControlMessageType remains open to future extensions.
 */
export const CONTROL_MESSAGE_TYPES = [
    'room.join',
    'room.joined',
    'room.leave',
    'room.left',
    'room.participant_joined',
    'room.participant_left',
    'ptt.request',
    'ptt.granted',
    'ptt.denied',
    'ptt.renew',
    'ptt.renewed',
    'ptt.release',
    'ptt.released',
    'ptt.expired',
    'error',
];
//# sourceMappingURL=messages.js.map