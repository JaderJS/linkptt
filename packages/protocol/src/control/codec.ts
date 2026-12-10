import {
  CURRENT_PROTOCOL_VERSION,
  MAX_CONTROL_MESSAGE_SIZE,
  type ControlMessage,
  type ControlMessageType,
  type ControlPayloadMap,
  type KnownControlMessageType,
} from './messages'
import { ProtocolError } from '../errors'

const encoder = new TextEncoder()
const decoder = new TextDecoder('utf-8', { fatal: true, ignoreBOM: true })

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function validateControlMessage(value: unknown): asserts value is ControlMessage {
  if (!isRecord(value)) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message must be a JSON object.',
    )
  }

  if (value.version !== CURRENT_PROTOCOL_VERSION) {
    throw new ProtocolError(
      'UNSUPPORTED_PROTOCOL_VERSION',
      `Unsupported control protocol version: ${String(value.version)}.`,
    )
  }

  if (typeof value.type !== 'string' || value.type.trim().length === 0) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message type is required.',
    )
  }

  if (value.request_id !== undefined && typeof value.request_id !== 'string') {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message request_id must be a string when provided.',
    )
  }
}

/**
 * Encodes a control envelope as JSON text, matching Go's EncodeControlMessage.
 * Unknown non-empty message types are allowed for forward compatibility.
 */
export function encodeControlMessage<TPayload>(
  message: ControlMessage<TPayload>,
): string {
  validateControlMessage(message)

  let encoded: string | undefined

  try {
    encoded = JSON.stringify(message)
  } catch (cause) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message could not be serialized as JSON.',
      { cause },
    )
  }

  if (encoded === undefined) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message serialization produced no JSON output.',
    )
  }

  if (encoder.encode(encoded).byteLength > MAX_CONTROL_MESSAGE_SIZE) {
    throw new ProtocolError(
      'CONTROL_MESSAGE_TOO_LARGE',
      `Control message exceeds ${MAX_CONTROL_MESSAGE_SIZE} bytes.`,
    )
  }

  return encoded
}

/**
 * Decodes JSON text or UTF-8 bytes received from a WebSocket text message.
 * Pass the decoded text, not an audio/binary WebSocket frame.
 */
export function decodeControlMessage(data: string | Uint8Array): ControlMessage {
  let text: string

  try {
    text = typeof data === 'string' ? data : decoder.decode(data)
  } catch (cause) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message is not valid UTF-8.',
      { cause },
    )
  }

  const encodedLength = encoder.encode(text).byteLength

  if (encodedLength === 0) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message cannot be empty.',
    )
  }

  if (encodedLength > MAX_CONTROL_MESSAGE_SIZE) {
    throw new ProtocolError(
      'CONTROL_MESSAGE_TOO_LARGE',
      `Control message exceeds ${MAX_CONTROL_MESSAGE_SIZE} bytes.`,
    )
  }

  let parsed: unknown

  try {
    parsed = JSON.parse(text) as unknown
  } catch (cause) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control message contains invalid JSON.',
      { cause },
    )
  }

  validateControlMessage(parsed)
  return parsed
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function assertStringFields(
  payload: unknown,
  fields: readonly string[],
): asserts payload is Record<string, unknown> {
  if (!isObject(payload)) {
    throw new ProtocolError(
      'INVALID_CONTROL_MESSAGE',
      'Control payload must be a JSON object.',
    )
  }

  for (const field of fields) {
    if (typeof payload[field] !== 'string') {
      throw new ProtocolError(
        'INVALID_CONTROL_MESSAGE',
        `Control payload field "${field}" must be a string.`,
      )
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
    case 'room.join':
    case 'room.leave':
    case 'room.left':
    case 'ptt.request':
      assertStringFields(payload, ['room_id'])
      break

    case 'room.joined':
    case 'room.participant_joined':
    case 'room.participant_left':
    case 'ptt.released':
    case 'ptt.expired':
      assertStringFields(payload, ['room_id', 'participant_id'])
      if (
        messageType === 'ptt.released' ||
        messageType === 'ptt.expired'
      ) {
        assertStringFields(payload, ['room_id', 'participant_id', 'lease_id'])
      }
      break

    case 'ptt.renew':
    case 'ptt.release':
      assertStringFields(payload, ['room_id', 'lease_id'])
      break

    case 'ptt.granted':
    case 'ptt.renewed':
      assertStringFields(payload, [
        'room_id',
        'participant_id',
        'lease_id',
        'expires_at',
      ])
      break

    case 'ptt.denied':
      assertStringFields(payload, ['room_id', 'code', 'message'])
      break

    case 'error':
      assertStringFields(payload, ['code', 'message'])
      if (!isObject(payload) || typeof payload.retryable !== 'boolean') {
        throw new ProtocolError(
          'INVALID_CONTROL_MESSAGE',
          'Control payload field "retryable" must be a boolean.',
        )
      }
      break
  }

  return payload as ControlPayloadMap[TType]
}
