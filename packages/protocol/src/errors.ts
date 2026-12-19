/** Stable error identifiers shared by protocol encoders and decoders. */
export type ProtocolErrorCode =
  | "INVALID_CONTROL_MESSAGE"
  | "CONTROL_MESSAGE_TOO_LARGE"
  | "UNSUPPORTED_PROTOCOL_VERSION"
  | "INVALID_AUDIO_FRAME"
  | "INVALID_AUDIO_FLAGS"
  | "INVALID_AUDIO_PAYLOAD_LENGTH"
  | "INVALID_AUDIO_ROOM_ID";

export class ProtocolError extends Error {
  readonly code: ProtocolErrorCode;

  constructor(
    code: ProtocolErrorCode,
    message: string,
    options?: ErrorOptions,
  ) {
    super(message, options);
    this.name = "ProtocolError";
    this.code = code;
  }
}
