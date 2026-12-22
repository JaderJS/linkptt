import {
  CURRENT_PROTOCOL_VERSION,
  decodeAudioFrame,
  decodeControlMessage,
  encodeAudioFrame,
  encodeControlMessage,
  type ControlMessage as ProtocolControlMessage,
} from "@linkptt/protocol";

import type {
  AudioTransport,
  ControlMessage,
  ControlTransport,
  OpusAudioFrame,
  TransportCloseInfo,
  Unsubscribe,
} from "@linkptt/sdk";

type NativeSocketCloseEvent = {
  code: number;
  reason: string;
  wasClean: boolean;
};

type NativeSocketMessageEvent = {
  data: unknown;
};

type NativeSocket = {
  readyState: number;
  bufferedAmount?: number;
  binaryType?: "blob" | "arraybuffer";
  onopen: ((event: unknown) => void) | null;
  onmessage: ((event: NativeSocketMessageEvent) => void) | null;
  onerror: ((event: unknown) => void) | null;
  onclose: ((event: NativeSocketCloseEvent) => void) | null;
  send(data: string | Uint8Array): void;
  close(code?: number, reason?: string): void;
};

type NativeSocketConstructor = new (
  endpoint: string,
  protocols?: string | string[],
) => NativeSocket;

type TransportState = "idle" | "connecting" | "open" | "closing" | "closed";

const WS_CONNECTING = 0;
const WS_OPEN = 1;
const WS_CLOSING = 2;
const WS_CLOSED = 3;

// Evita acumular vários segundos de áudio na fila nativa do WebSocket.
const MAX_BUFFERED_AUDIO_BYTES = 16 * 1024;

export interface ReactNativeWebSocketTransportOptions {
  endpoint: string;
  protocols: string;
}

function getWebSocketConstructor(): NativeSocketConstructor {
  const WebSocketConstructor = (
    globalThis as typeof globalThis & {
      WebSocket?: NativeSocketConstructor;
    }
  ).WebSocket;

  if (!WebSocketConstructor) {
    throw new Error("WebSocket não está disponível neste dispositivo.");
  }

  return WebSocketConstructor;
}

function errorMessage(event: unknown): string {
  if (
    typeof event === "object" &&
    event !== null &&
    "message" in event &&
    typeof event.message === "string" &&
    event.message.trim()
  ) {
    return event.message;
  }

  return "Falha na conexão WebSocket.";
}

/**
 * Converte os formatos binários suportados pelo WebSocket
 * para uma visão Uint8Array sem copiar o buffer inteiro.
 */
function toUint8Array(data: unknown): Uint8Array | undefined {
  if (data instanceof ArrayBuffer) {
    return new Uint8Array(data);
  }

  if (ArrayBuffer.isView(data)) {
    const view = data as ArrayBufferView;

    return new Uint8Array(view.buffer, view.byteOffset, view.byteLength);
  }

  return undefined;
}

/**
 * Adaptador mobile para controle JSON e frames binários Opus.
 *
 * Mensagens de controle continuam trafegando como texto.
 * Frames de áudio utilizam o envelope binário V1/V2 do protocolo.
 */
export class ReactNativeWebSocketTransport
  implements ControlTransport, AudioTransport
{
  readonly protocolVersion = CURRENT_PROTOCOL_VERSION;

  /**
   * O adaptador já implementa o codec binário do protocolo.
   * A disponibilidade do envio efetivo depende da conexão ativa.
   */
  readonly isAudioEnabled = true;

  private readonly endpoint: string;
  private readonly protocols: string;

  private socket?: NativeSocket;
  private state: TransportState = "idle";
  private closeError?: unknown;
  private closeNotified = false;

  private readonly messageListeners = new Set<
    (message: ControlMessage) => void
  >();

  private readonly audioListeners = new Set<(frame: OpusAudioFrame) => void>();

  private readonly closeListeners = new Set<
    (info: TransportCloseInfo) => void
  >();

  constructor(options: ReactNativeWebSocketTransportOptions) {
    const endpoint = new URL(options.endpoint);

    if (
      endpoint.protocol !== "wss:" ||
      endpoint.username ||
      endpoint.password ||
      endpoint.search ||
      endpoint.hash
    ) {
      throw new Error("Endpoint WebSocket inválido.");
    }

    if (
      typeof options.protocols !== "string" ||
      !options.protocols.startsWith("linkptt-ticket.")
    ) {
      throw new Error("Subprotocolo de autenticação inválido.");
    }

    this.endpoint = endpoint.toString();
    this.protocols = options.protocols;
  }

  connect(signal?: AbortSignal): Promise<void> {
    if (this.state !== "idle") {
      return Promise.reject(
        new Error(`Não é possível conectar no estado ${this.state}.`),
      );
    }

    if (signal?.aborted) {
      return Promise.reject(signal.reason ?? new Error("Conexão cancelada."));
    }

    let socket: NativeSocket;

    try {
      const WebSocketConstructor = getWebSocketConstructor();

      socket = new WebSocketConstructor(this.endpoint, this.protocols);
    } catch (cause) {
      this.state = "closed";
      return Promise.reject(cause);
    }

    this.socket = socket;
    this.state = "connecting";

    // Recebe frames binários como ArrayBuffer.
    socket.binaryType = "arraybuffer";

    return new Promise<void>((resolve, reject) => {
      let settled = false;
      let abortListener: (() => void) | undefined;

      const cleanupAbort = () => {
        if (signal && abortListener) {
          signal.removeEventListener("abort", abortListener);
        }

        abortListener = undefined;
      };

      const resolveConnect = () => {
        if (settled) return;

        settled = true;
        cleanupAbort();
        resolve();
      };

      const rejectConnect = (error: unknown) => {
        if (settled) return;

        settled = true;
        cleanupAbort();
        reject(error);
      };

      socket.onopen = () => {
        if (this.state !== "connecting") return;

        this.state = "open";
        resolveConnect();
      };

      socket.onmessage = (event) => {
        this.handleMessage(event.data, socket);
      };

      socket.onerror = (event) => {
        const error = new Error(errorMessage(event));

        this.closeError = error;
        rejectConnect(error);

        if (
          socket.readyState === WS_CONNECTING ||
          socket.readyState === WS_OPEN
        ) {
          try {
            socket.close(4003, "websocket error");
          } catch {
            this.notifyClose({
              error,
              wasClean: false,
            });
          }
        }
      };

      socket.onclose = (event) => {
        this.state = "closed";

        rejectConnect(
          new Error(event.reason || "WebSocket fechado antes da conexão."),
        );

        this.notifyClose({
          code: event.code,
          reason: event.reason,
          wasClean: event.wasClean,
          error: this.closeError,
        });

        this.socket = undefined;
      };

      if (signal) {
        abortListener = () => {
          const error = signal.reason ?? new Error("Conexão cancelada.");

          rejectConnect(error);
          this.state = "closing";

          if (
            socket.readyState === WS_CONNECTING ||
            socket.readyState === WS_OPEN
          ) {
            try {
              socket.close(1000, "connection aborted");
            } catch {
              this.notifyClose({
                error,
                wasClean: false,
              });
            }
          }
        };

        signal.addEventListener("abort", abortListener, {
          once: true,
        });

        if (signal.aborted) {
          abortListener();
        }
      }
    });
  }

  // ---------------------------------------------------------------------------
  // Control transport
  // ---------------------------------------------------------------------------

  async sendControl(
    message: ControlMessage,
    signal?: AbortSignal,
  ): Promise<void> {
    if (signal?.aborted) {
      throw signal.reason ?? new Error("Envio cancelado.");
    }

    const socket = this.getOpenSocket();

    const encoded = encodeControlMessage(message as ProtocolControlMessage);

    socket.send(encoded);
  }

  onMessage(listener: (message: ControlMessage) => void): Unsubscribe {
    this.messageListeners.add(listener);

    return () => {
      this.messageListeners.delete(listener);
    };
  }

  // ---------------------------------------------------------------------------
  // Audio transport
  // ---------------------------------------------------------------------------

  async sendAudio(frame: OpusAudioFrame, signal?: AbortSignal): Promise<void> {
    if (signal?.aborted) {
      throw signal.reason ?? new Error("Envio de áudio cancelado.");
    }

    const socket = this.getOpenSocket();

    if (
      typeof frame.roomId !== "string" ||
      !frame.roomId ||
      frame.roomId.trim() !== frame.roomId
    ) {
      throw new Error(
        "O envio de áudio exige um roomId válido no protocolo V2.",
      );
    }

    const bufferedAmount = socket.bufferedAmount ?? 0;

    if (bufferedAmount > MAX_BUFFERED_AUDIO_BYTES) {
      throw new Error(
        "O WebSocket está congestionado; frame de áudio descartado.",
      );
    }

    // O encoder do protocolo gera o envelope binário V2,
    // incluindo roomId, flags, sequence e timestamp.
    const packet = encodeAudioFrame({
      roomId: frame.roomId,
      flags: frame.flags,
      sequence: frame.sequence,
      timestamp: frame.timestamp,
      payload: frame.payload,
    });

    // Uint8Array é enviado como mensagem binária, não como texto.
    socket.send(packet);
  }

  onAudio(listener: (frame: OpusAudioFrame) => void): Unsubscribe {
    this.audioListeners.add(listener);

    return () => {
      this.audioListeners.delete(listener);
    };
  }

  // ---------------------------------------------------------------------------
  // Close lifecycle
  // ---------------------------------------------------------------------------

  async close(): Promise<void> {
    const socket = this.socket;

    if (!socket || socket.readyState === WS_CLOSED || this.state === "closed") {
      this.state = "closed";
      return;
    }

    this.state = "closing";

    if (socket.readyState === WS_CONNECTING || socket.readyState === WS_OPEN) {
      try {
        socket.close(1000, "client shutdown");
      } catch (cause) {
        this.notifyClose({
          error: cause,
          wasClean: false,
        });
      }
    } else if (socket.readyState === WS_CLOSING) {
      this.state = "closing";
    }
  }

  onClose(listener: (info: TransportCloseInfo) => void): Unsubscribe {
    this.closeListeners.add(listener);

    return () => {
      this.closeListeners.delete(listener);
    };
  }

  // ---------------------------------------------------------------------------
  // Incoming messages
  // ---------------------------------------------------------------------------

  private handleMessage(data: unknown, socket: NativeSocket): void {
    if (typeof data === "string") {
      this.handleControlMessage(data, socket);
      return;
    }

    const packet = toUint8Array(data);

    if (!packet) {
      this.closeForProtocolError(
        socket,
        new Error("Formato binário WebSocket não suportado."),
        "unsupported binary message",
      );
      return;
    }

    this.handleAudioMessage(packet, socket);
  }

  private handleControlMessage(data: string, socket: NativeSocket): void {
    try {
      const message = decodeControlMessage(data) as ControlMessage;

      for (const listener of [...this.messageListeners]) {
        try {
          listener(message);
        } catch {
          // Um listener não pode interromper os demais.
        }
      }
    } catch (cause) {
      this.closeForProtocolError(socket, cause, "invalid control message");
    }
  }

  private handleAudioMessage(packet: Uint8Array, socket: NativeSocket): void {
    try {
      const decoded = decodeAudioFrame(packet);

      const frame: OpusAudioFrame = Object.freeze({
        // O formato V1 não possui roomId.
        // O consumidor global deverá ignorá-lo, pois não é possível
        // determinar a qual sala esse áudio pertence.
        roomId: decoded.roomId ?? "",
        flags: decoded.flags,
        sequence: decoded.sequence,
        timestamp: decoded.timestamp,
        payload: decoded.payload.slice(),
      });

      for (const listener of [...this.audioListeners]) {
        try {
          listener(frame);
        } catch {
          // Um listener não pode interromper os demais.
        }
      }
    } catch (cause) {
      this.closeForProtocolError(socket, cause, "invalid audio frame");
    }
  }

  // ---------------------------------------------------------------------------
  // Internal helpers
  // ---------------------------------------------------------------------------

  private getOpenSocket(): NativeSocket {
    const socket = this.socket;

    if (this.state !== "open" || !socket || socket.readyState !== WS_OPEN) {
      throw new Error("WebSocket não está conectado.");
    }

    return socket;
  }

  private closeForProtocolError(
    socket: NativeSocket,
    cause: unknown,
    reason: string,
  ): void {
    this.closeError = cause;
    this.state = "closing";

    try {
      socket.close(4002, reason);
    } catch {
      this.notifyClose({
        error: cause,
        wasClean: false,
      });
    }
  }

  private notifyClose(info: TransportCloseInfo): void {
    if (this.closeNotified) return;

    this.closeNotified = true;
    this.state = "closed";
    this.socket = undefined;

    for (const listener of [...this.closeListeners]) {
      try {
        listener(info);
      } catch {
        // Erros de listeners não podem interromper o transporte.
      }
    }
  }
}
