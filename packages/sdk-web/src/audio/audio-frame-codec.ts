import type { OpusAudioFrame } from "@linkptt/sdk";

/** Codec boundary backed by @linkptt/protocol's binary V1/V2 codec. */
export interface AudioFrameCodec {
  encode(frame: OpusAudioFrame): Uint8Array;
  decode(packet: Uint8Array): OpusAudioFrame;
}

/** Structural bindings avoid coupling sdk-web to a particular protocol build tool. */
export interface ProtocolAudioFrameCodecBindings {
  readonly encodeAudioFrame: (frame: OpusAudioFrame) => Uint8Array;
  readonly decodeAudioFrame: (packet: Uint8Array) => OpusAudioFrame;
}

/**
 * Creates the WebSocket binary audio codec from the shared protocol package.
 * The protocol package remains the sole owner of the V1/V2 wire layout.
 */
export function createAudioFrameCodec(
  bindings: ProtocolAudioFrameCodecBindings,
): AudioFrameCodec {
  if (
    typeof bindings?.encodeAudioFrame !== "function" ||
    typeof bindings?.decodeAudioFrame !== "function"
  ) {
    throw new TypeError("Protocol audio encode/decode functions are required.");
  }

  return Object.freeze({
    encode(frame: OpusAudioFrame): Uint8Array {
      const encoded = bindings.encodeAudioFrame(cloneFrame(frame));
      if (!(encoded instanceof Uint8Array) || encoded.byteLength === 0) {
        throw new TypeError(
          "encodeAudioFrame must return a non-empty Uint8Array.",
        );
      }
      return encoded.slice();
    },
    decode(packet: Uint8Array): OpusAudioFrame {
      const decoded = bindings.decodeAudioFrame(packet.slice());
      validateDecodedFrame(decoded);
      const roomId = decoded.roomId?.trim();
      return Object.freeze({
        roomId: roomId ?? "",
        flags: decoded.flags,
        sequence: decoded.sequence,
        timestamp: decoded.timestamp,
        payload: decoded.payload.slice(),
      });
    },
  });
}

function cloneFrame(frame: OpusAudioFrame): OpusAudioFrame {
  return {
    roomId: frame.roomId,
    flags: frame.flags,
    sequence: frame.sequence,
    timestamp: frame.timestamp,
    payload: frame.payload.slice(),
  };
}

function validateDecodedFrame(frame: OpusAudioFrame): void {
  if (!frame || typeof frame !== "object") {
    throw new TypeError("Decoded audio frame must be an object.");
  }
  if (typeof frame.roomId !== "string") {
    throw new TypeError("Decoded audio frame roomId must be a string.");
  }
  if (
    !Number.isInteger(frame.flags) ||
    frame.flags < 0 ||
    frame.flags > 0xffff
  ) {
    throw new TypeError("Decoded audio frame flags are invalid.");
  }
  if (
    !Number.isInteger(frame.sequence) ||
    frame.sequence < 0 ||
    frame.sequence > 0xffff_ffff
  ) {
    throw new TypeError("Decoded audio frame sequence is invalid.");
  }
  if (
    !Number.isInteger(frame.timestamp) ||
    frame.timestamp < 0 ||
    frame.timestamp > 0xffff_ffff
  ) {
    throw new TypeError("Decoded audio frame timestamp is invalid.");
  }
  if (
    !(frame.payload instanceof Uint8Array) ||
    frame.payload.byteLength === 0 ||
    frame.payload.byteLength > 0xffff
  ) {
    throw new TypeError("Decoded audio frame payload is invalid.");
  }
}
