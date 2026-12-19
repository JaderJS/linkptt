import type { ControlMessage } from "../contracts/control-message.js";
import {
  ClientDisconnectedError,
  RequestAbortedError,
  ClientNotConnectedError,
  InvalidClientStateError,
  TransportClosedError,
} from "../errors.js";
import {
  TypedEventEmitter,
  type ListenerErrorHandler,
} from "../events/typed-event-emitter.js";
import type {
  ControlTransport,
  TransportCloseInfo,
} from "../ports/control-transport.js";
import type { AudioTransport } from "../ports/audio-transport.js";
import type { RequestIdFactory } from "../ports/request-id-factory.js";
import { secureRequestIdFactory } from "../ports/request-id-factory.js";
import type { TimerScheduler } from "../ports/timer-scheduler.js";
import { systemTimerScheduler } from "../ports/timer-scheduler.js";
import { RequestRegistry } from "../requests/request-registry.js";
import type { ConnectionState, LinkPTTClientEvents } from "./client-events.js";

export interface LinkPTTClientOptions {
  readonly transport: ControlTransport;
  readonly requestTimeoutMs?: number;
  readonly requestIdFactory?: RequestIdFactory;
  readonly scheduler?: TimerScheduler;
  readonly onListenerError?: ListenerErrorHandler;
}

export interface RequestOptions {
  readonly expectedTypes: readonly string[];
  readonly timeoutMs?: number;
  readonly signal?: AbortSignal;
}

/**
 * Framework-independent LinkPTT control client.
 *
 * A client instance owns one transport lifecycle. Reconnection will create a
 * fresh client/transport through ConnectionSupervisor in the next SDK layer.
 */
export class LinkPTTClient {
  private readonly transport: ControlTransport;
  private readonly requestTimeoutMs: number;
  private readonly requestIdFactory: RequestIdFactory;
  private readonly requests: RequestRegistry;
  private readonly events: TypedEventEmitter<LinkPTTClientEvents>;

  private state: ConnectionState = "idle";
  private connectPromise?: Promise<void>;
  private disconnectPromise?: Promise<void>;
  private unsubscribeMessage?: () => void;
  private unsubscribeClose?: () => void;

  constructor(options: LinkPTTClientOptions) {
    if (!options.transport) {
      throw new Error("A ControlTransport implementation is required.");
    }

    this.transport = options.transport;
    this.requestTimeoutMs = options.requestTimeoutMs ?? 10_000;
    this.requestIdFactory = options.requestIdFactory ?? secureRequestIdFactory;
    this.requests = new RequestRegistry(
      options.scheduler ?? systemTimerScheduler,
    );
    this.events = new TypedEventEmitter(options.onListenerError);

    if (!Number.isFinite(this.requestTimeoutMs) || this.requestTimeoutMs <= 0) {
      throw new Error("requestTimeoutMs must be a positive finite number.");
    }

    if (
      !Number.isInteger(this.transport.protocolVersion) ||
      this.transport.protocolVersion <= 0
    ) {
      throw new Error(
        "ControlTransport.protocolVersion must be a positive integer.",
      );
    }
  }

  get connectionState(): ConnectionState {
    return this.state;
  }

  get pendingRequestCount(): number {
    return this.requests.size;
  }

  /** Returns the media capability of the current platform transport, if any. */
  get audioTransport(): AudioTransport | undefined {
    const candidate = this.transport as ControlTransport &
      Partial<AudioTransport>;
    if (
      candidate.isAudioEnabled !== true ||
      typeof candidate.sendAudio !== "function" ||
      typeof candidate.onAudio !== "function"
    ) {
      return undefined;
    }
    return candidate as ControlTransport & AudioTransport;
  }

  on<TKey extends keyof LinkPTTClientEvents>(
    event: TKey,
    listener: (payload: LinkPTTClientEvents[TKey]) => void,
  ): () => void {
    return this.events.on(event, listener);
  }

  once<TKey extends keyof LinkPTTClientEvents>(
    event: TKey,
    listener: (payload: LinkPTTClientEvents[TKey]) => void,
  ): () => void {
    return this.events.once(event, listener);
  }

  async connect(signal?: AbortSignal): Promise<void> {
    if (this.state === "connected") return;
    if (this.state === "connecting" && this.connectPromise)
      return this.connectPromise;

    if (this.state !== "idle") {
      throw new InvalidClientStateError(this.state, "connect");
    }

    if (signal?.aborted) {
      throw signal.reason ?? new Error("The connection attempt was aborted.");
    }

    this.transition("connecting");
    this.subscribeTransport();

    this.connectPromise = (async () => {
      try {
        await this.transport.connect(signal);

        if (this.state === "connecting") {
          this.transition("connected");
        } else if (
          this.state === "disconnecting" ||
          this.state === "disconnected"
        ) {
          throw new ClientDisconnectedError();
        }
      } catch (error) {
        this.requests.rejectAll(error);
        this.unsubscribeTransport();

        if (this.state !== "disconnecting" && this.state !== "disconnected") {
          this.transition("disconnected");
        }

        throw error;
      } finally {
        this.connectPromise = undefined;
      }
    })();

    return this.connectPromise;
  }

  async disconnect(): Promise<void> {
    if (this.state === "disconnected") return;
    if (this.state === "disconnecting" && this.disconnectPromise) {
      return this.disconnectPromise;
    }

    if (this.state === "idle") {
      this.transition("disconnected");
      this.requests.rejectAll(new ClientDisconnectedError());
      return;
    }

    this.transition("disconnecting");
    this.requests.rejectAll(new ClientDisconnectedError());

    this.disconnectPromise = (async () => {
      try {
        await this.transport.close();
      } finally {
        this.unsubscribeTransport();
        this.transition("disconnected");
        this.disconnectPromise = undefined;
      }
    })();

    return this.disconnectPromise;
  }

  /**
   * Sends one request and resolves only when a response with the same
   * request_id and one of expectedTypes arrives.
   */
  async request<TResponse = unknown>(
    type: string,
    payload: unknown,
    options: RequestOptions,
  ): Promise<ControlMessage<TResponse>> {
    if (this.state !== "connected") {
      throw new ClientNotConnectedError();
    }

    if (!type.trim()) {
      throw new Error("Control message type is required.");
    }

    if (
      !options ||
      !Array.isArray(options.expectedTypes) ||
      options.expectedTypes.length === 0
    ) {
      throw new Error("At least one expected response type is required.");
    }

    const requestId = this.requestIdFactory();
    if (!requestId.trim()) {
      throw new Error("requestIdFactory must return a non-empty ID.");
    }

    if (options.signal?.aborted) {
      throw new RequestAbortedError(requestId, options.signal.reason);
    }

    const timeoutMs = options.timeoutMs ?? this.requestTimeoutMs;
    const responsePromise = this.requests.register({
      requestId,
      expectedTypes: options.expectedTypes,
      timeoutMs,
      signal: options.signal,
    });

    // Attach a rejection handler before sending: timeout/abort may win the race
    // while a slow transport is still completing sendControl().
    void responsePromise.catch(() => undefined);

    const message: ControlMessage = {
      version: this.transport.protocolVersion,
      type,
      request_id: requestId,
      payload,
    };

    try {
      await this.transport.sendControl(message, options.signal);
    } catch (error) {
      this.requests.reject(requestId, error);
    }

    return (await responsePromise) as ControlMessage<TResponse>;
  }

  private subscribeTransport(): void {
    this.unsubscribeMessage = this.transport.onMessage((message) => {
      this.events.emit("control.message", message);
      this.requests.accept(message);
    });

    this.unsubscribeClose = this.transport.onClose((info) => {
      this.handleTransportClose(info);
    });
  }

  private handleTransportClose(info: TransportCloseInfo): void {
    this.events.emit("connection.closed", info);
    this.requests.rejectAll(
      new TransportClosedError(info.code, info.reason, info.error),
    );

    if (this.state !== "disconnecting" && this.state !== "disconnected") {
      this.transition("disconnected");
      this.unsubscribeTransport();
    }
  }

  private transition(next: ConnectionState): void {
    if (this.state === next) return;

    const previous = this.state;
    this.state = next;
    this.events.emit("connection.state", { previous, current: next });
  }

  private unsubscribeTransport(): void {
    this.unsubscribeMessage?.();
    this.unsubscribeClose?.();
    this.unsubscribeMessage = undefined;
    this.unsubscribeClose = undefined;
  }
}
