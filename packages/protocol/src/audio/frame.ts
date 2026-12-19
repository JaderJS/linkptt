import { ProtocolError } from "../errors";

export const AUDIO_HEADER_SIZE = 18;
export const AUDIO_V2_HEADER_SIZE = 19;
export const MAX_AUDIO_PAYLOAD_SIZE = 0xffff;
export const MAX_AUDIO_ROOM_ID_LENGTH = 128;
export const MAX_AUDIO_MESSAGE_SIZE =
  AUDIO_V2_HEADER_SIZE + MAX_AUDIO_ROOM_ID_LENGTH + MAX_AUDIO_PAYLOAD_SIZE;

export const AUDIO_PROTOCOL_VERSION_V1 = 1 as const;
export const AUDIO_PROTOCOL_VERSION_V2 = 2 as const;

export const AUDIO_FLAG_TALKSPURT_START = 1 << 0;
export const AUDIO_FLAG_TALKSPURT_END = 1 << 1;
export const SUPPORTED_AUDIO_FLAGS =
  AUDIO_FLAG_TALKSPURT_START | AUDIO_FLAG_TALKSPURT_END;

const AUDIO_MAGIC = [0x4c, 0x50, 0x54, 0x54] as const; // ASCII "LPTT"
const AUDIO_PACKET_TYPE_OPUS = 1;
const encoder = new TextEncoder();
const decoder = new TextDecoder("utf-8", { fatal: true });

export interface AudioFrame {
  /**
   * Empty/omitted selects the legacy V1 format. A non-empty ID selects V2.
   */
  roomId?: string;
  flags: number;
  sequence: number;
  timestamp: number;
  payload: Uint8Array;
}

function fail(
  code: ConstructorParameters<typeof ProtocolError>[0],
  message: string,
): never {
  throw new ProtocolError(code, message);
}

function assertUint32(value: number, field: string): void {
  if (!Number.isInteger(value) || value < 0 || value > 0xffff_ffff) {
    fail("INVALID_AUDIO_FRAME", `${field} must be an unsigned 32-bit integer.`);
  }
}

function validateRoomId(roomId: string): Uint8Array {
  const bytes = encoder.encode(roomId);

  // TextEncoder replaces lone UTF-16 surrogates. A round trip detects them,
  // matching Go's requirement that the input string is valid UTF-8.
  let roundTrip: string;
  try {
    roundTrip = decoder.decode(bytes);
  } catch {
    return fail("INVALID_AUDIO_ROOM_ID", "Room ID must be valid UTF-8.");
  }

  if (
    roomId.length === 0 ||
    roomId.trim() !== roomId ||
    bytes.byteLength > MAX_AUDIO_ROOM_ID_LENGTH ||
    roundTrip !== roomId
  ) {
    return fail(
      "INVALID_AUDIO_ROOM_ID",
      `Room ID must be non-empty, trimmed UTF-8 and at most ${MAX_AUDIO_ROOM_ID_LENGTH} bytes.`,
    );
  }

  return bytes;
}

function validateFrame(frame: AudioFrame): {
  roomId: string;
  roomIdBytes: Uint8Array | undefined;
} {
  if (!(frame.payload instanceof Uint8Array)) {
    fail("INVALID_AUDIO_FRAME", "Audio payload must be a Uint8Array.");
  }

  if (
    frame.payload.byteLength === 0 ||
    frame.payload.byteLength > MAX_AUDIO_PAYLOAD_SIZE
  ) {
    fail(
      "INVALID_AUDIO_PAYLOAD_LENGTH",
      `Audio payload length must be between 1 and ${MAX_AUDIO_PAYLOAD_SIZE} bytes.`,
    );
  }

  if (
    !Number.isInteger(frame.flags) ||
    frame.flags < 0 ||
    frame.flags > 0xffff ||
    (frame.flags & ~SUPPORTED_AUDIO_FLAGS) !== 0
  ) {
    fail("INVALID_AUDIO_FLAGS", "Audio frame contains unsupported flags.");
  }

  assertUint32(frame.sequence, "sequence");
  assertUint32(frame.timestamp, "timestamp");

  const roomId = frame.roomId ?? "";
  const roomIdBytes = roomId.length === 0 ? undefined : validateRoomId(roomId);

  return { roomId, roomIdBytes };
}

/** Encodes an Opus frame using the LinkPTT binary V1 or V2 envelope. */
export function encodeAudioFrame(frame: AudioFrame): Uint8Array {
  const { roomIdBytes } = validateFrame(frame);
  const version = roomIdBytes
    ? AUDIO_PROTOCOL_VERSION_V2
    : AUDIO_PROTOCOL_VERSION_V1;
  const headerSize = roomIdBytes ? AUDIO_V2_HEADER_SIZE : AUDIO_HEADER_SIZE;
  const roomIdLength = roomIdBytes?.byteLength ?? 0;
  const payloadOffset = headerSize + roomIdLength;
  const packet = new Uint8Array(payloadOffset + frame.payload.byteLength);
  const view = new DataView(
    packet.buffer,
    packet.byteOffset,
    packet.byteLength,
  );

  packet.set(AUDIO_MAGIC, 0);
  packet[4] = version;
  packet[5] = AUDIO_PACKET_TYPE_OPUS;
  view.setUint16(6, frame.flags, false);
  view.setUint32(8, frame.sequence, false);
  view.setUint32(12, frame.timestamp, false);
  view.setUint16(16, frame.payload.byteLength, false);

  if (roomIdBytes) {
    packet[18] = roomIdLength;
    packet.set(roomIdBytes, AUDIO_V2_HEADER_SIZE);
  }

  packet.set(frame.payload, payloadOffset);
  return packet;
}

/** Decodes LinkPTT audio V1/V2 envelopes. The returned payload is copied. */
export function decodeAudioFrame(packet: Uint8Array): AudioFrame {
  if (
    !(packet instanceof Uint8Array) ||
    packet.byteLength < AUDIO_HEADER_SIZE
  ) {
    return fail("INVALID_AUDIO_FRAME", "Audio frame header is incomplete.");
  }

  for (let index = 0; index < AUDIO_MAGIC.length; index += 1) {
    if (packet[index] !== AUDIO_MAGIC[index]) {
      return fail(
        "INVALID_AUDIO_FRAME",
        "Audio frame has an invalid magic value.",
      );
    }
  }

  const version = packet[4];
  if (
    version !== AUDIO_PROTOCOL_VERSION_V1 &&
    version !== AUDIO_PROTOCOL_VERSION_V2
  ) {
    return fail(
      "UNSUPPORTED_PROTOCOL_VERSION",
      `Unsupported audio protocol version: ${version}.`,
    );
  }

  if (packet[5] !== AUDIO_PACKET_TYPE_OPUS) {
    return fail(
      "INVALID_AUDIO_FRAME",
      `Unsupported audio packet type: ${packet[5]}.`,
    );
  }

  const view = new DataView(
    packet.buffer,
    packet.byteOffset,
    packet.byteLength,
  );
  const flags = view.getUint16(6, false);
  if ((flags & ~SUPPORTED_AUDIO_FLAGS) !== 0) {
    return fail(
      "INVALID_AUDIO_FLAGS",
      "Audio frame contains unsupported flags.",
    );
  }

  const sequence = view.getUint32(8, false);
  const timestamp = view.getUint32(12, false);
  const payloadLength = view.getUint16(16, false);

  if (payloadLength === 0) {
    return fail(
      "INVALID_AUDIO_PAYLOAD_LENGTH",
      "Audio payload cannot be empty.",
    );
  }

  let roomId: string | undefined;
  let payloadOffset = AUDIO_HEADER_SIZE;

  if (version === AUDIO_PROTOCOL_VERSION_V2) {
    if (packet.byteLength < AUDIO_V2_HEADER_SIZE) {
      return fail("INVALID_AUDIO_FRAME", "Audio V2 header is incomplete.");
    }

    const roomIdLength = packet[18];
    if (roomIdLength === 0 || roomIdLength > MAX_AUDIO_ROOM_ID_LENGTH) {
      return fail(
        "INVALID_AUDIO_ROOM_ID",
        "Audio V2 RoomID length is invalid.",
      );
    }

    payloadOffset = AUDIO_V2_HEADER_SIZE + roomIdLength;
    if (packet.byteLength < payloadOffset) {
      return fail("INVALID_AUDIO_FRAME", "Audio V2 RoomID is incomplete.");
    }

    try {
      roomId = decoder.decode(
        packet.subarray(AUDIO_V2_HEADER_SIZE, payloadOffset),
      );
    } catch (cause) {
      throw new ProtocolError(
        "INVALID_AUDIO_ROOM_ID",
        "Audio V2 RoomID is not valid UTF-8.",
        { cause },
      );
    }

    validateRoomId(roomId);
  }

  const expectedLength = payloadOffset + payloadLength;
  if (packet.byteLength !== expectedLength) {
    return fail(
      "INVALID_AUDIO_FRAME",
      `Audio frame length mismatch: expected ${expectedLength}, received ${packet.byteLength}.`,
    );
  }

  return {
    ...(roomId === undefined ? {} : { roomId }),
    flags,
    sequence,
    timestamp,
    payload: packet.slice(payloadOffset),
  };
}
