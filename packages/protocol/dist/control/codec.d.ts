import { type ControlMessage, type ControlPayloadMap, type KnownControlMessageType } from './messages';
/**
 * Encodes a control envelope as JSON text, matching Go's EncodeControlMessage.
 * Unknown non-empty message types are allowed for forward compatibility.
 */
export declare function encodeControlMessage<TPayload>(message: ControlMessage<TPayload>): string;
/**
 * Decodes JSON text or UTF-8 bytes received from a WebSocket text message.
 * Pass the decoded text, not an audio/binary WebSocket frame.
 */
export declare function decodeControlMessage(data: string | Uint8Array): ControlMessage;
/**
 * Validates and narrows a payload for a known message type. Unknown message
 * types remain valid at the envelope level and are intentionally not handled
 * by this function.
 */
export declare function parseControlPayload<TType extends KnownControlMessageType>(messageType: TType, payload: unknown): ControlPayloadMap[TType];
//# sourceMappingURL=codec.d.ts.map