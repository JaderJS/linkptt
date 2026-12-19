import type { ControlMessage } from "@linkptt/sdk";

/**
 * Codec consumed by the WebSocket transport. Its implementation should be
 * backed by @linkptt/protocol rather than duplicating the wire contract.
 */
export interface ControlMessageCodec {
  readonly protocolVersion: number;
  encode(message: ControlMessage): string;
  decode(text: string): ControlMessage;
}

/** Structural bindings to the functions exported by @linkptt/protocol. */
export interface ProtocolCodecBindings {
  readonly protocolVersion: number;
  readonly encodeControlMessage: (
    message: ControlMessage,
  ) => string | Uint8Array;
  readonly decodeControlMessage: (data: Uint8Array) => ControlMessage;
}

/**
 * Adapts the shared protocol package's byte codec to WebSocket text frames.
 * Go's gateway expects control envelopes as text, so encoded bytes are UTF-8
 * decoded before calling WebSocket.send().
 */
export function createControlMessageCodec(
  bindings: ProtocolCodecBindings,
): ControlMessageCodec {
  if (
    !Number.isInteger(bindings?.protocolVersion) ||
    bindings.protocolVersion <= 0
  ) {
    throw new TypeError("protocolVersion must be a positive integer.");
  }
  if (
    typeof bindings.encodeControlMessage !== "function" ||
    typeof bindings.decodeControlMessage !== "function"
  ) {
    throw new TypeError("Protocol encode/decode functions are required.");
  }

  const encoder = new TextEncoder();
  const decoder = new TextDecoder("utf-8", { fatal: true });

  return Object.freeze({
    protocolVersion: bindings.protocolVersion,
    encode(message: ControlMessage): string {
      const encoded = bindings.encodeControlMessage(message);
      return typeof encoded === "string" ? encoded : decoder.decode(encoded);
    },
    decode(text: string): ControlMessage {
      return bindings.decodeControlMessage(encoder.encode(text));
    },
  });
}
