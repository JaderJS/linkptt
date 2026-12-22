import {
  CURRENT_PROTOCOL_VERSION,
  decodeControlMessage,
  encodeControlMessage,
  type ControlMessage as ProtocolControlMessage,
} from "@linkptt/protocol";

import type {
  ControlMessage,
  ControlTransport,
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
  binaryType?: "blob" | "arraybuffer";
  onopen: ((event: unknown) => void) | null;
  onmessage: ((event: NativeSocketMessageEvent) => void) | null;
  onerror: ((event: unknown) => void) | null;
  onclose: ((event: NativeSocketCloseEvent) => void) | null;
  send(data: string): void;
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

export class ReactNativeWebSocketTransport implements ControlTransport {
  readonly protocolVersion = CURRENT_PROTOCOL_VERSION;

  private readonly endpoint: string;
  private readonly protocols: string;

  private socket?: NativeSocket;
  private state: TransportState = "idle";
  private closeError?: unknown;
  private closeNotified = false;

  private readonly messageListeners = new Set<
    (message: ControlMessage) => void
  >();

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
        // Nesta etapa tratamos somente mensagens de controle.
        // Frames binários Opus serão integrados posteriormente.
        if (typeof event.data !== "string") {
          return;
        }

        try {
          const message = decodeControlMessage(event.data) as ControlMessage;

          for (const listener of [...this.messageListeners]) {
            try {
              listener(message);
            } catch {
              // Um listener não pode interromper os demais.
            }
          }
        } catch (cause) {
          this.closeError = cause;
          this.state = "closing";

          try {
            socket.close(4002, "invalid control message");
          } catch {
            this.notifyClose({
              error: cause,
              wasClean: false,
            });
          }
        }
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

  async sendControl(
    message: ControlMessage,
    signal?: AbortSignal,
  ): Promise<void> {
    if (signal?.aborted) {
      throw signal.reason ?? new Error("Envio cancelado.");
    }

    const socket = this.socket;

    if (this.state !== "open" || !socket || socket.readyState !== WS_OPEN) {
      throw new Error("WebSocket não está conectado.");
    }

    const encoded = encodeControlMessage(message as ProtocolControlMessage);

    socket.send(encoded);
  }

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

  onMessage(listener: (message: ControlMessage) => void): Unsubscribe {
    this.messageListeners.add(listener);

    return () => {
      this.messageListeners.delete(listener);
    };
  }

  onClose(listener: (info: TransportCloseInfo) => void): Unsubscribe {
    this.closeListeners.add(listener);

    return () => {
      this.closeListeners.delete(listener);
    };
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
