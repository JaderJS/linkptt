import type {
  AudioTransport,
  ControlMessage,
  ControlTransport,
  OpusAudioFrame,
  TransportCloseInfo,
  Unsubscribe,
} from "@linkptt/sdk";
import type { ControlMessageCodec } from "../contracts/control-message-codec.js";
import type { AudioFrameCodec } from "../audio/audio-frame-codec.js";
import {
  InvalidWebSocketEndpointError,
  WebSocketConnectionError,
  WebSocketAudioBackpressureError,
  WebSocketAudioCodecRequiredError,
  WebSocketAudioFrameCodecError,
  WebSocketControlCodecError,
  WebSocketMessageTooLargeError,
  WebSocketNotConnectedError,
  WebSocketTransportStateError,
  WebSocketUnsupportedMessageError,
} from "./errors.js";
import type {
  BinaryMessageEvent,
  WebSocketCloseEventLike,
  WebSocketFactory,
  WebSocketLike,
} from "./websocket-types.js";

const WS_CONNECTING = 0;
const WS_OPEN = 1;
const WS_CLOSING = 2;
const WS_CLOSED = 3;
const DEFAULT_MAX_CONTROL_MESSAGE_BYTES = 64 * 1024;
const DEFAULT_MAX_AUDIO_FRAME_BYTES = 19 + 128 + 0xffff;
// At common Opus bitrates this bounds the browser's unsent audio to roughly
// a few hundred milliseconds. Frames are dropped, never queued by the SDK.
const DEFAULT_MAX_AUDIO_BUFFERED_BYTES = 2 * 1024;
const NORMAL_CLOSURE = 1000;
const PROTOCOL_ERROR = 1002;
const UNSUPPORTED_DATA = 1003;

export type WebSocketTransportState =
  "idle" | "connecting" | "open" | "closing" | "closed";

export interface WebSocketControlTransportOptions {
  readonly endpoint: string;
  readonly codec: ControlMessageCodec;
  /** Required only when using typed Opus frame send/receive methods. */
  readonly audioCodec?: AudioFrameCodec;
  readonly protocols?: string | string[];
  readonly webSocketFactory?: WebSocketFactory;
  readonly maxControlMessageBytes?: number;
  readonly maxAudioFrameBytes?: number;
  readonly maxAudioBufferedBytes?: number;
  readonly onListenerError?: (error: unknown) => void;
}

/**
 * Browser WebSocket adapter for the LinkPTT SDK ControlTransport port.
 *
 * Control messages are always sent as WebSocket text frames. When an audio
 * frame codec is supplied, Opus frames are sent as binary messages on the same
 * connection and decoded frames are exposed through AudioTransport.onAudio().
 * Raw binary access remains available through onBinary().
 */
export class WebSocketControlTransport
  implements ControlTransport, AudioTransport
{
  readonly protocolVersion: number;

  private readonly endpoint: string;
  private readonly codec: ControlMessageCodec;
  private readonly audioCodec: AudioFrameCodec | undefined;
  private readonly protocols: string | string[] | undefined;
  private readonly webSocketFactory: WebSocketFactory;
  private readonly maxControlMessageBytes: number;
  private readonly maxAudioFrameBytes: number;
  private readonly maxAudioBufferedBytes: number;
  private readonly onListenerError: (error: unknown) => void;

  private socket?: WebSocketLike;
  private lifecycle: WebSocketTransportState = "idle";
  private resolveConnect: (() => void) | undefined;
  private rejectConnect: ((error: unknown) => void) | undefined;
  private connectAbortSignal: AbortSignal | undefined;
  private connectAbortListener: (() => void) | undefined;
  private closeNotified = false;
  private incomingChain: Promise<void> = Promise.resolve();

  private readonly messageListeners = new Set<
    (message: ControlMessage) => void
  >();
  private readonly binaryListeners = new Set<
    (event: BinaryMessageEvent) => void
  >();
  private readonly audioListeners = new Set<(frame: OpusAudioFrame) => void>();
  private readonly closeListeners = new Set<
    (info: TransportCloseInfo) => void
  >();

  constructor(options: WebSocketControlTransportOptions) {
    const endpoint = validateEndpoint(options?.endpoint);
    if (
      !options.codec ||
      typeof options.codec.encode !== "function" ||
      typeof options.codec.decode !== "function"
    ) {
      throw new TypeError(
        "A valid ControlMessageCodec implementation is required.",
      );
    }
    if (
      !Number.isInteger(options.codec.protocolVersion) ||
      options.codec.protocolVersion <= 0
    ) {
      throw new TypeError("codec.protocolVersion must be a positive integer.");
    }

    const maxBytes =
      options.maxControlMessageBytes ?? DEFAULT_MAX_CONTROL_MESSAGE_BYTES;
    if (!Number.isInteger(maxBytes) || maxBytes <= 0) {
      throw new TypeError("maxControlMessageBytes must be a positive integer.");
    }
    const maxAudioFrameBytes =
      options.maxAudioFrameBytes ?? DEFAULT_MAX_AUDIO_FRAME_BYTES;
    if (!Number.isInteger(maxAudioFrameBytes) || maxAudioFrameBytes <= 0) {
      throw new TypeError("maxAudioFrameBytes must be a positive integer.");
    }
    const maxAudioBufferedBytes =
      options.maxAudioBufferedBytes ?? DEFAULT_MAX_AUDIO_BUFFERED_BYTES;
    if (
      !Number.isInteger(maxAudioBufferedBytes) ||
      maxAudioBufferedBytes <= 0
    ) {
      throw new TypeError("maxAudioBufferedBytes must be a positive integer.");
    }

    this.endpoint = endpoint;
    this.codec = options.codec;
    this.audioCodec = options.audioCodec;
    this.protocolVersion = options.codec.protocolVersion;
    this.protocols = options.protocols;
    this.webSocketFactory = options.webSocketFactory ?? browserWebSocketFactory;
    this.maxControlMessageBytes = maxBytes;
    this.maxAudioFrameBytes = maxAudioFrameBytes;
    this.maxAudioBufferedBytes = maxAudioBufferedBytes;
    this.onListenerError = options.onListenerError ?? (() => undefined);
  }

  get state(): WebSocketTransportState {
    return this.lifecycle;
  }

  get isAudioEnabled(): boolean {
    return this.audioCodec !== undefined;
  }

  connect(signal?: AbortSignal): Promise<void> {
    if (this.lifecycle !== "idle") {
      return Promise.reject(
        new WebSocketTransportStateError(this.lifecycle, "connect"),
      );
    }
    if (signal?.aborted) {
      return Promise.reject(abortReason(signal));
    }

    let socket: WebSocketLike;
    try {
      socket = this.webSocketFactory(this.endpoint, this.protocols);
    } catch (error) {
      this.lifecycle = "closed";
      return Promise.reject(new WebSocketConnectionError(undefined, error));
    }

    this.socket = socket;
    this.lifecycle = "connecting";
    socket.binaryType = "arraybuffer";

    const connection = new Promise<void>((resolve, reject) => {
      this.resolveConnect = resolve;
      this.rejectConnect = reject;

      socket.onopen = () => {
        if (this.lifecycle !== "connecting") return;
        this.lifecycle = "open";
        this.cleanupConnectAbort();
        this.resolveConnect?.();
        this.clearConnectSettlers();
      };

      socket.onmessage = (event) => {
        this.incomingChain = this.incomingChain
          .then(() => this.handleIncoming(event.data))
          .catch((error: unknown) => this.failProtocol(error));
      };

      socket.onerror = (event) => {
        if (this.lifecycle === "connecting") {
          const error = new WebSocketConnectionError(
            event.message?.trim() || "The WebSocket connection failed.",
            event.error,
          );
          this.failConnect(error);
          try {
            socket.close();
          } catch {
            // The initial connection promise has already been rejected.
          }
        }
      };

      socket.onclose = (event) => this.handleClose(event);

      if (signal) {
        this.connectAbortSignal = signal;
        this.connectAbortListener = () => {
          const error = abortReason(signal);
          this.failConnect(error);
          this.lifecycle = "closing";
          try {
            socket.close(NORMAL_CLOSURE, "connection aborted");
          } catch {
            this.lifecycle = "closed";
          }
        };
        signal.addEventListener("abort", this.connectAbortListener, {
          once: true,
        });
      }
    });

    return connection;
  }

  /**
   * Encodes and sends one Opus frame as a WebSocket binary message.
   * This method intentionally does not buffer/retry audio when the browser
   * already has too much unsent data.
   */
  async sendAudio(frame: OpusAudioFrame, signal?: AbortSignal): Promise<void> {
    if (signal?.aborted) throw abortReason(signal);
    if (!this.audioCodec) throw new WebSocketAudioCodecRequiredError();

    const socket = this.socket;
    if (this.lifecycle !== "open" || !socket || socket.readyState !== WS_OPEN) {
      throw new WebSocketNotConnectedError();
    }

    let encoded: Uint8Array;
    try {
      encoded = this.audioCodec.encode(frame);
    } catch (error) {
      throw new WebSocketAudioFrameCodecError("encode", error);
    }

    if (!(encoded instanceof Uint8Array) || encoded.byteLength === 0) {
      throw new WebSocketAudioFrameCodecError(
        "encode",
        new TypeError(
          "Audio frame codec must return non-empty Uint8Array data.",
        ),
      );
    }
    if (encoded.byteLength > this.maxAudioFrameBytes) {
      throw new WebSocketAudioFrameCodecError(
        "encode",
        new RangeError(
          `Encoded audio frame exceeds ${this.maxAudioFrameBytes} bytes.`,
        ),
      );
    }

    const bufferedAmount = socket.bufferedAmount ?? 0;
    if (bufferedAmount + encoded.byteLength > this.maxAudioBufferedBytes) {
      throw new WebSocketAudioBackpressureError(
        this.maxAudioBufferedBytes,
        bufferedAmount,
        encoded.byteLength,
      );
    }
    if (signal?.aborted) throw abortReason(signal);

    try {
      socket.send(encoded.slice());
    } catch (error) {
      throw new WebSocketConnectionError(
        "Could not write an audio frame to the WebSocket.",
        error,
      );
    }
  }

  async sendControl(
    message: ControlMessage,
    signal?: AbortSignal,
  ): Promise<void> {
    if (signal?.aborted) throw abortReason(signal);
    const socket = this.socket;
    if (this.lifecycle !== "open" || !socket || socket.readyState !== WS_OPEN) {
      throw new WebSocketNotConnectedError();
    }

    let encoded: string;
    try {
      encoded = this.codec.encode(message);
    } catch (error) {
      throw new WebSocketControlCodecError("encode", error);
    }

    if (typeof encoded !== "string") {
      throw new WebSocketControlCodecError(
        "encode",
        new TypeError(
          "Control codec must return a string for WebSocket text frames.",
        ),
      );
    }

    const byteLength = new TextEncoder().encode(encoded).byteLength;
    if (byteLength > this.maxControlMessageBytes) {
      throw new WebSocketMessageTooLargeError(
        this.maxControlMessageBytes,
        byteLength,
      );
    }
    if (signal?.aborted) throw abortReason(signal);

    try {
      socket.send(encoded);
    } catch (error) {
      throw new WebSocketConnectionError(
        "Could not write to the WebSocket.",
        error,
      );
    }
  }

  close(): Promise<void> {
    const socket = this.socket;
    if (
      !socket ||
      this.lifecycle === "closed" ||
      this.lifecycle === "closing"
    ) {
      if (!socket && this.lifecycle === "idle") this.lifecycle = "closed";
      return Promise.resolve();
    }

    if (this.lifecycle === "connecting") {
      this.failConnect(
        new WebSocketConnectionError(
          "WebSocket connection closed before opening.",
        ),
      );
    }

    this.lifecycle = "closing";
    try {
      if (
        socket.readyState === WS_CONNECTING ||
        socket.readyState === WS_OPEN
      ) {
        socket.close(NORMAL_CLOSURE, "client shutdown");
      } else if (
        socket.readyState === WS_CLOSING ||
        socket.readyState === WS_CLOSED
      ) {
        this.lifecycle = "closed";
      }
    } catch (error) {
      this.lifecycle = "closed";
      this.notifyClose({ error, wasClean: false });
    }

    return Promise.resolve();
  }

  onMessage(listener: (message: ControlMessage) => void): Unsubscribe {
    this.messageListeners.add(listener);
    return () => this.messageListeners.delete(listener);
  }

  onBinary(listener: (event: BinaryMessageEvent) => void): Unsubscribe {
    this.binaryListeners.add(listener);
    return () => this.binaryListeners.delete(listener);
  }

  onAudio(listener: (frame: OpusAudioFrame) => void): Unsubscribe {
    if (!this.audioCodec) throw new WebSocketAudioCodecRequiredError();
    this.audioListeners.add(listener);
    return () => this.audioListeners.delete(listener);
  }

  onClose(listener: (info: TransportCloseInfo) => void): Unsubscribe {
    this.closeListeners.add(listener);
    return () => this.closeListeners.delete(listener);
  }

  private async handleIncoming(data: unknown): Promise<void> {
    if (typeof data === "string") {
      const size = new TextEncoder().encode(data).byteLength;
      if (size > this.maxControlMessageBytes) {
        throw new WebSocketMessageTooLargeError(
          this.maxControlMessageBytes,
          size,
        );
      }

      let message: ControlMessage;
      try {
        message = this.codec.decode(data);
      } catch (error) {
        throw new WebSocketControlCodecError("decode", error);
      }
      validateDecodedMessage(message, this.protocolVersion);
      for (const listener of [...this.messageListeners]) {
        try {
          listener(message);
        } catch (error) {
          this.reportListenerError(error);
        }
      }
      return;
    }

    const bytes = await toUint8Array(data);
    if (!bytes) {
      throw new WebSocketUnsupportedMessageError();
    }

    const immutableCopy = bytes.slice();
    const event = Object.freeze({ data: immutableCopy.slice() });
    for (const listener of [...this.binaryListeners]) {
      try {
        listener(event);
      } catch (error) {
        this.reportListenerError(error);
      }
    }

    if (this.audioCodec) {
      let frame: OpusAudioFrame;
      try {
        frame = this.audioCodec.decode(immutableCopy);
      } catch (error) {
        throw new WebSocketAudioFrameCodecError("decode", error);
      }
      for (const listener of [...this.audioListeners]) {
        try {
          listener(cloneAudioFrame(frame));
        } catch (error) {
          this.reportListenerError(error);
        }
      }
    }
  }

  private failProtocol(error: unknown): void {
    if (this.lifecycle === "closed" || this.lifecycle === "closing") return;
    this.lifecycle = "closing";
    this.failConnect(error);
    const closeCode =
      error instanceof WebSocketUnsupportedMessageError
        ? UNSUPPORTED_DATA
        : PROTOCOL_ERROR;
    const closeReason =
      error instanceof WebSocketUnsupportedMessageError
        ? "unsupported WebSocket data"
        : "invalid LinkPTT message";
    try {
      this.socket?.close(closeCode, closeReason);
    } catch {
      this.lifecycle = "closed";
      this.notifyClose({ error, wasClean: false });
    }
  }

  private failConnect(error: unknown): void {
    this.cleanupConnectAbort();
    this.rejectConnect?.(error);
    this.clearConnectSettlers();
  }

  private handleClose(event: WebSocketCloseEventLike): void {
    const wasConnecting = this.lifecycle === "connecting";
    this.lifecycle = "closed";
    this.cleanupConnectAbort();

    if (wasConnecting) {
      this.rejectConnect?.(
        new WebSocketConnectionError(
          event.reason?.trim() ||
            "WebSocket closed before the connection opened.",
        ),
      );
      this.clearConnectSettlers();
    }

    this.notifyClose({
      code: event.code,
      reason: event.reason,
      wasClean: event.wasClean,
    });

    this.detachSocketHandlers();
  }

  private notifyClose(info: TransportCloseInfo): void {
    if (this.closeNotified) return;
    this.closeNotified = true;
    for (const listener of [...this.closeListeners]) {
      try {
        listener(info);
      } catch (error) {
        this.reportListenerError(error);
      }
    }
  }

  private reportListenerError(error: unknown): void {
    try {
      this.onListenerError(error);
    } catch {
      // A logging callback must never destabilize the transport.
    }
  }

  private cleanupConnectAbort(): void {
    if (this.connectAbortSignal && this.connectAbortListener) {
      this.connectAbortSignal.removeEventListener(
        "abort",
        this.connectAbortListener,
      );
    }
    this.connectAbortSignal = undefined;
    this.connectAbortListener = undefined;
  }

  private clearConnectSettlers(): void {
    this.resolveConnect = undefined;
    this.rejectConnect = undefined;
  }

  private detachSocketHandlers(): void {
    if (!this.socket) return;
    this.socket.onopen = null;
    this.socket.onmessage = null;
    this.socket.onerror = null;
    this.socket.onclose = null;
  }
}

function cloneAudioFrame(frame: OpusAudioFrame): OpusAudioFrame {
  return Object.freeze({
    roomId: frame.roomId,
    flags: frame.flags,
    sequence: frame.sequence,
    timestamp: frame.timestamp,
    payload: frame.payload.slice(),
  });
}

function validateEndpoint(value: string | undefined): string {
  if (typeof value !== "string" || !value.trim()) {
    throw new InvalidWebSocketEndpointError(String(value ?? ""));
  }
  let url: URL;
  try {
    url = new URL(value);
  } catch {
    throw new InvalidWebSocketEndpointError(value);
  }
  if (
    (url.protocol !== "ws:" && url.protocol !== "wss:") ||
    url.username ||
    url.password
  ) {
    throw new InvalidWebSocketEndpointError(value);
  }
  return url.toString();
}

function browserWebSocketFactory(
  endpoint: string,
  protocols?: string | string[],
): WebSocketLike {
  if (typeof globalThis.WebSocket !== "function") {
    throw new WebSocketConnectionError(
      "WebSocket is not available in this runtime.",
    );
  }
  return new globalThis.WebSocket(
    endpoint,
    protocols,
  ) as unknown as WebSocketLike;
}

function abortReason(signal: AbortSignal): unknown {
  return (
    signal.reason ??
    new DOMException("The operation was aborted.", "AbortError")
  );
}

function validateDecodedMessage(
  message: ControlMessage,
  protocolVersion: number,
): void {
  if (
    typeof message !== "object" ||
    message === null ||
    Array.isArray(message)
  ) {
    throw new TypeError("Decoded control message must be an object.");
  }
  if (message.version !== protocolVersion) {
    throw new TypeError(
      `Unsupported control protocol version ${String(message.version)}.`,
    );
  }
  if (typeof message.type !== "string" || !message.type.trim()) {
    throw new TypeError("Decoded control message type is required.");
  }
  if (
    message.request_id !== undefined &&
    typeof message.request_id !== "string"
  ) {
    throw new TypeError("Decoded control message request_id must be a string.");
  }
}

async function toUint8Array(data: unknown): Promise<Uint8Array | undefined> {
  if (data instanceof ArrayBuffer) return new Uint8Array(data);
  if (ArrayBuffer.isView(data)) {
    return new Uint8Array(data.buffer, data.byteOffset, data.byteLength);
  }
  if (typeof Blob !== "undefined" && data instanceof Blob) {
    return new Uint8Array(await data.arrayBuffer());
  }
  return undefined;
}
