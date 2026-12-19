import {
  CONTROL_ERROR_TYPE,
  type ControlErrorPayload,
  type ControlMessage,
} from "../contracts/control-message.js";
import {
  RemoteError,
  RequestAbortedError,
  RequestTimeoutError,
  UnexpectedResponseError,
} from "../errors.js";
import type { TimerScheduler } from "../ports/timer-scheduler.js";
import { systemTimerScheduler } from "../ports/timer-scheduler.js";

export interface RegisterRequestOptions {
  readonly requestId: string;
  readonly expectedTypes: readonly string[];
  readonly timeoutMs: number;
  readonly signal?: AbortSignal;
}

interface PendingRequest {
  readonly expectedTypes: ReadonlySet<string>;
  readonly promise: Promise<ControlMessage>;
  readonly resolve: (message: ControlMessage) => void;
  readonly reject: (error: unknown) => void;
  readonly cancelTimeout: () => void;
  readonly signal?: AbortSignal;
  readonly abortListener?: () => void;
}

/** Correlates response messages with requests using the protocol request_id. */
export class RequestRegistry {
  private readonly pending = new Map<string, PendingRequest>();

  constructor(
    private readonly scheduler: TimerScheduler = systemTimerScheduler,
  ) {}

  register(options: RegisterRequestOptions): Promise<ControlMessage> {
    const { requestId, expectedTypes, timeoutMs, signal } = options;

    if (!requestId.trim()) {
      return Promise.reject(new Error("requestId is required."));
    }

    if (this.pending.has(requestId)) {
      return Promise.reject(
        new Error(`Request ID "${requestId}" is already pending.`),
      );
    }

    if (
      expectedTypes.length === 0 ||
      expectedTypes.some((type) => !type.trim())
    ) {
      return Promise.reject(
        new Error("At least one non-empty expected response type is required."),
      );
    }

    if (!Number.isFinite(timeoutMs) || timeoutMs <= 0) {
      return Promise.reject(
        new Error("timeoutMs must be a positive finite number."),
      );
    }

    if (signal?.aborted) {
      return Promise.reject(new RequestAbortedError(requestId, signal.reason));
    }

    let resolvePromise!: (message: ControlMessage) => void;
    let rejectPromise!: (error: unknown) => void;

    const promise = new Promise<ControlMessage>((resolve, reject) => {
      resolvePromise = resolve;
      rejectPromise = reject;
    });

    let cancelTimeout: () => void = () => undefined;
    const abortListener = signal
      ? () =>
          this.reject(
            requestId,
            new RequestAbortedError(requestId, signal.reason),
          )
      : undefined;

    const pending: PendingRequest = {
      expectedTypes: new Set(expectedTypes),
      promise,
      resolve: resolvePromise,
      reject: rejectPromise,
      cancelTimeout: () => cancelTimeout(),
      signal,
      abortListener,
    };

    this.pending.set(requestId, pending);

    cancelTimeout = this.scheduler.schedule(
      () =>
        this.reject(requestId, new RequestTimeoutError(requestId, timeoutMs)),
      timeoutMs,
    );

    if (signal && abortListener) {
      signal.addEventListener("abort", abortListener, { once: true });
    }

    return promise;
  }

  /** Returns true when the message matched and settled a pending request. */
  accept(message: ControlMessage): boolean {
    const requestId = message.request_id;
    if (!requestId) return false;

    const pending = this.pending.get(requestId);
    if (!pending) return false;

    if (message.type === CONTROL_ERROR_TYPE) {
      const payload = isControlErrorPayload(message.payload)
        ? message.payload
        : {};
      this.reject(requestId, new RemoteError(payload, requestId));
      return true;
    }

    if (!pending.expectedTypes.has(message.type)) {
      this.reject(
        requestId,
        new UnexpectedResponseError(requestId, message.type, [
          ...pending.expectedTypes,
        ]),
      );
      return true;
    }

    this.resolve(requestId, message);
    return true;
  }

  resolve(requestId: string, message: ControlMessage): boolean {
    const pending = this.take(requestId);
    if (!pending) return false;
    pending.resolve(message);
    return true;
  }

  reject(requestId: string, error: unknown): boolean {
    const pending = this.take(requestId);
    if (!pending) return false;
    pending.reject(error);
    return true;
  }

  rejectAll(error: unknown): void {
    for (const requestId of [...this.pending.keys()]) {
      this.reject(requestId, error);
    }
  }

  get size(): number {
    return this.pending.size;
  }

  private take(requestId: string): PendingRequest | undefined {
    const pending = this.pending.get(requestId);
    if (!pending) return undefined;

    this.pending.delete(requestId);
    pending.cancelTimeout();

    if (pending.signal && pending.abortListener) {
      pending.signal.removeEventListener("abort", pending.abortListener);
    }

    return pending;
  }
}

function isControlErrorPayload(value: unknown): value is ControlErrorPayload {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return false;
  }

  const payload = value as Record<string, unknown>;
  return (
    (payload.code === undefined || typeof payload.code === "string") &&
    (payload.message === undefined || typeof payload.message === "string") &&
    (payload.retryable === undefined || typeof payload.retryable === "boolean")
  );
}
