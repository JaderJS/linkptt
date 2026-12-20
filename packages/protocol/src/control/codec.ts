import {
  CURRENT_PROTOCOL_VERSION,
  MAX_CONTROL_MESSAGE_SIZE,
  type ControlMessage,
  type ControlMessageType,
  type ControlPayloadMap,
  type KnownControlMessageType,
} from "./messages";
import { ProtocolError } from "../errors";

const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", { fatal: true, ignoreBOM: true });

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function validateControlMessage(
  value: unknown,
): asserts value is ControlMessage {
  if (!isRecord(value)) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message must be a JSON object.",
    );
  }

  if (value.version !== CURRENT_PROTOCOL_VERSION) {
    throw new ProtocolError(
      "UNSUPPORTED_PROTOCOL_VERSION",
      `Unsupported control protocol version: ${String(value.version)}.`,
    );
  }

  if (typeof value.type !== "string" || value.type.trim().length === 0) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message type is required.",
    );
  }

  if (value.request_id !== undefined && typeof value.request_id !== "string") {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message request_id must be a string when provided.",
    );
  }
}

/**
 * Encodes a control envelope as JSON text, matching Go's EncodeControlMessage.
 * Unknown non-empty message types are allowed for forward compatibility.
 */
export function encodeControlMessage<TPayload>(
  message: ControlMessage<TPayload>,
): string {
  validateControlMessage(message);

  let encoded: string | undefined;

  try {
    encoded = JSON.stringify(message);
  } catch (cause) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message could not be serialized as JSON.",
      { cause },
    );
  }

  if (encoded === undefined) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message serialization produced no JSON output.",
    );
  }

  if (encoder.encode(encoded).byteLength > MAX_CONTROL_MESSAGE_SIZE) {
    throw new ProtocolError(
      "CONTROL_MESSAGE_TOO_LARGE",
      `Control message exceeds ${MAX_CONTROL_MESSAGE_SIZE} bytes.`,
    );
  }

  return encoded;
}

/**
 * Decodes JSON text or UTF-8 bytes received from a WebSocket text message.
 * Pass the decoded text, not an audio/binary WebSocket frame.
 */
export function decodeControlMessage(
  data: string | Uint8Array,
): ControlMessage {
  let text: string;

  try {
    text = typeof data === "string" ? data : decoder.decode(data);
  } catch (cause) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message is not valid UTF-8.",
      { cause },
    );
  }

  const encodedLength = encoder.encode(text).byteLength;

  if (encodedLength === 0) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message cannot be empty.",
    );
  }

  if (encodedLength > MAX_CONTROL_MESSAGE_SIZE) {
    throw new ProtocolError(
      "CONTROL_MESSAGE_TOO_LARGE",
      `Control message exceeds ${MAX_CONTROL_MESSAGE_SIZE} bytes.`,
    );
  }

  let parsed: unknown;

  try {
    parsed = JSON.parse(text) as unknown;
  } catch (cause) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control message contains invalid JSON.",
      { cause },
    );
  }

  validateControlMessage(parsed);
  return parsed;
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function assertOptionalStringField(payload: unknown, field: string): void {
  if (!isObject(payload)) return;

  if (payload[field] !== undefined && typeof payload[field] !== "string") {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      `Control payload field "${field}" must be a string when provided.`,
    );
  }
}

function assertStringFields(
  payload: unknown,
  fields: readonly string[],
): asserts payload is Record<string, unknown> {
  if (!isObject(payload)) {
    throw new ProtocolError(
      "INVALID_CONTROL_MESSAGE",
      "Control payload must be a JSON object.",
    );
  }

  for (const field of fields) {
    if (typeof payload[field] !== "string") {
      throw new ProtocolError(
        "INVALID_CONTROL_MESSAGE",
        `Control payload field "${field}" must be a string.`,
      );
    }
  }
}

function assertRoomJoinedPayload(
  payload: unknown,
): asserts payload is Record<string, unknown> {
  assertStringFields(payload, ["room_id", "participant_id"]);

  if (!isObject(payload)) return;

  if (payload.participants !== undefined) {
    if (!Array.isArray(payload.participants)) {
      throw new ProtocolError(
        "INVALID_CONTROL_MESSAGE",
        "Room joined participants must be an array.",
      );
    }

    for (const [index, participant] of payload.participants.entries()) {
      if (
        !isObject(participant) ||
        typeof participant.participant_id !== "string" ||
        participant.participant_id.trim().length === 0
      ) {
        throw new ProtocolError(
          "INVALID_CONTROL_MESSAGE",
          `Room joined participant at index ${index} is invalid.`,
        );
      }
    }
  }

  if (payload.floor !== undefined && payload.floor !== null) {
    assertStringFields(payload.floor, [
      "participant_id",
      "lease_id",
      "expires_at",
    ]);
  }
}

function assertNonEmptyStringFields(
  payload: unknown,
  fields: readonly string[],
): asserts payload is Record<string, unknown> {
  assertStringFields(payload, fields);

  for (const field of fields) {
    const value = payload[field];

    if (typeof value !== "string" || value.trim().length === 0) {
      throw new ProtocolError(
        "INVALID_CONTROL_MESSAGE",
        `Control payload field "${field}" must be a non-empty string.`,
      );
    }
  }
}

/**
 * Validates and narrows a payload for a known message type. Unknown message
 * types remain valid at the envelope level and are intentionally not handled
 * by this function.
 */
export function parseControlPayload<TType extends KnownControlMessageType>(
  messageType: TType,
  payload: unknown,
): ControlPayloadMap[TType] {
  switch (messageType as ControlMessageType) {
    case "room.join":
    case "room.leave":
    case "room.left":
    case "ptt.request":
      assertStringFields(payload, ["room_id"]);
      break;

    case "room.joined": {
      assertNonEmptyStringFields(payload, ["room_id", "participant_id"]);

      const hasParticipants = Object.hasOwn(payload, "participants");

      const hasFloor = Object.hasOwn(payload, "floor");

      // O snapshot deve estar completo ou ausente (payload legado).
      if (hasParticipants !== hasFloor) {
        throw new ProtocolError(
          "INVALID_CONTROL_MESSAGE",
          "Room joined snapshot must include both participants and floor.",
        );
      }

      // Compatibilidade com servidores antigos.
      if (!hasParticipants) {
        break;
      }

      if (!Array.isArray(payload.participants)) {
        throw new ProtocolError(
          "INVALID_CONTROL_MESSAGE",
          "Room joined participants must be an array.",
        );
      }

      for (const participant of payload.participants) {
        assertNonEmptyStringFields(participant, ["participant_id"]);
        assertOptionalStringField(participant, "display_name");
      }

      // Floor pode ser null quando ninguém está falando.
      if (payload.floor !== null) {
        assertNonEmptyStringFields(payload.floor, [
          "participant_id",
          "lease_id",
          "expires_at",
        ]);
      }

      break;
    }

    case "room.participant_joined":
    case "room.participant_left":
    case "ptt.released":
    case "ptt.expired":
      assertOptionalStringField(payload, "display_name");
      assertStringFields(payload, ["room_id", "participant_id"]);
      if (messageType === "ptt.released" || messageType === "ptt.expired") {
        assertStringFields(payload, ["room_id", "participant_id", "lease_id"]);
      }
      break;

    case "ptt.renew":
    case "ptt.release":
      assertStringFields(payload, ["room_id", "lease_id"]);
      break;

    case "ptt.granted":
    case "ptt.renewed":
      assertStringFields(payload, [
        "room_id",
        "participant_id",
        "lease_id",
        "expires_at",
      ]);
      break;

    case "ptt.denied":
      assertStringFields(payload, ["room_id", "code", "message"]);
      break;

    case "error":
      assertStringFields(payload, ["code", "message"]);
      if (!isObject(payload) || typeof payload.retryable !== "boolean") {
        throw new ProtocolError(
          "INVALID_CONTROL_MESSAGE",
          'Control payload field "retryable" must be a boolean.',
        );
      }
      break;
  }

  return payload as ControlPayloadMap[TType];
}
