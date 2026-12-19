import {
  ClientDisconnectedError,
  InvalidSupervisorOptionsError,
  SupervisorAlreadyStoppedError,
} from "../errors.js";
import {
  TypedEventEmitter,
  type ListenerErrorHandler,
} from "../events/typed-event-emitter.js";
import type { TimerScheduler } from "../ports/timer-scheduler.js";
import { systemTimerScheduler } from "../ports/timer-scheduler.js";
import type { Unsubscribe } from "../ports/unsubscribe.js";
import { LinkPTTClient } from "../client/linkptt-client.js";

export type LinkPTTClientFactory = () => LinkPTTClient | Promise<LinkPTTClient>;

export type ConnectionSupervisorStatus =
  "idle" | "connecting" | "connected" | "reconnecting" | "stopped";

export interface ConnectionSupervisorSnapshot {
  readonly status: ConnectionSupervisorStatus;
  /** Number of consecutive connection attempts in the current failure streak. */
  readonly attempt: number;
  /** Delay before the next attempt, or zero when no retry is scheduled. */
  readonly retryInMs: number;
  readonly client?: LinkPTTClient;
  readonly lastError?: unknown;
}

export interface ConnectionSupervisorEvents {
  state: ConnectionSupervisorSnapshot;
}

export interface ConnectionSupervisorOptions {
  /** Creates a fresh LinkPTTClient for every attempt. */
  readonly createClient: LinkPTTClientFactory;
  readonly initialBackoffMs?: number;
  readonly maxBackoffMs?: number;
  readonly backoffMultiplier?: number;
  /** Randomized delay spread, from 0 (none) up to but excluding 1. */
  readonly jitterRatio?: number;
  /** A connection that lasts this long resets the consecutive-failure count. */
  readonly stableConnectionMs?: number;
  readonly scheduler?: TimerScheduler;
  /** Injection points keep retry behavior deterministic in tests. */
  readonly random?: () => number;
  readonly now?: () => number;
  readonly onListenerError?: ListenerErrorHandler;
}

interface NormalizedOptions {
  readonly createClient: LinkPTTClientFactory;
  readonly initialBackoffMs: number;
  readonly maxBackoffMs: number;
  readonly backoffMultiplier: number;
  readonly jitterRatio: number;
  readonly stableConnectionMs: number;
  readonly scheduler: TimerScheduler;
  readonly random: () => number;
  readonly now: () => number;
  readonly onListenerError?: ListenerErrorHandler;
}

/**
 * Owns an indefinitely retrying connection lifecycle.
 *
 * A new LinkPTTClient must be created for every attempt because each client
 * owns a single transport lifecycle. The supervisor intentionally knows
 * nothing about rooms, leases, audio, or platform APIs.
 */
export class ConnectionSupervisor {
  private readonly options: NormalizedOptions;
  private readonly events: TypedEventEmitter<ConnectionSupervisorEvents>;

  private snapshot: ConnectionSupervisorSnapshot = {
    status: "idle",
    attempt: 0,
    retryInMs: 0,
  };

  private controller?: AbortController;
  private runPromise?: Promise<void>;
  private stopPromise?: Promise<void>;

  constructor(options: ConnectionSupervisorOptions) {
    this.options = normalizeOptions(options);
    this.events = new TypedEventEmitter(options.onListenerError);
  }

  get state(): ConnectionSupervisorSnapshot {
    return this.snapshot;
  }

  /** Returns a client only while the supervisor considers it connected. */
  get currentClient(): LinkPTTClient | undefined {
    return this.snapshot.status === "connected"
      ? this.snapshot.client
      : undefined;
  }

  on<TKey extends keyof ConnectionSupervisorEvents>(
    event: TKey,
    listener: (payload: ConnectionSupervisorEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.on(event, listener);
  }

  once<TKey extends keyof ConnectionSupervisorEvents>(
    event: TKey,
    listener: (payload: ConnectionSupervisorEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.once(event, listener);
  }

  /**
   * Starts the retry loop. The returned promise settles when stop() is called.
   * Calling start() more than once returns the same running promise.
   */
  start(): Promise<void> {
    if (this.snapshot.status === "stopped") {
      return Promise.reject(new SupervisorAlreadyStoppedError());
    }
    if (this.runPromise) return this.runPromise;

    this.controller = new AbortController();
    this.runPromise = this.run(this.controller.signal).finally(() => {
      this.publish({
        status: "stopped",
        attempt: this.snapshot.attempt,
        retryInMs: 0,
        lastError: this.snapshot.lastError,
      });
    });

    return this.runPromise;
  }

  /** Stops retries and closes the active client, if any. */
  stop(): Promise<void> {
    if (this.stopPromise) return this.stopPromise;

    if (!this.controller || !this.runPromise) {
      if (this.snapshot.status !== "stopped") {
        this.publish({ status: "stopped", attempt: 0, retryInMs: 0 });
      }
      return Promise.resolve();
    }

    this.controller.abort(new Error("Connection supervisor stopped."));
    this.stopPromise = this.runPromise.then(() => undefined);
    return this.stopPromise;
  }

  private async run(signal: AbortSignal): Promise<void> {
    let consecutiveFailures = 0;

    while (!signal.aborted) {
      const attempt = consecutiveFailures + 1;
      this.publish({ status: "connecting", attempt, retryInMs: 0 });

      let client: LinkPTTClient | undefined;
      let unsubscribeState: Unsubscribe | undefined;
      let unsubscribeClose: Unsubscribe | undefined;
      let closeError: unknown;

      try {
        const clientCreation = Promise.resolve(
          this.options.createClient(),
        ).then(async (created) => {
          if (signal.aborted) {
            await safeDisconnect(created);
            throw abortReason(signal);
          }
          return created;
        });
        client = await raceWithAbort(clientCreation, signal);

        if (!(client instanceof LinkPTTClient)) {
          throw new TypeError(
            "createClient must return a LinkPTTClient instance.",
          );
        }

        const disconnected = createDeferred<void>();
        unsubscribeState = client.on("connection.state", ({ current }) => {
          if (current === "disconnected") disconnected.resolve();
        });
        unsubscribeClose = client.on("connection.closed", (info) => {
          closeError = new Error(
            info.reason?.trim() || "The LinkPTT transport closed unexpectedly.",
            info.error === undefined ? undefined : { cause: info.error },
          );
        });

        await raceWithAbort(client.connect(signal), signal);

        if (signal.aborted) break;
        if (client.connectionState !== "connected") {
          throw closeError ?? new ClientDisconnectedError();
        }

        const connectedAt = this.options.now();
        this.publish({
          status: "connected",
          attempt,
          retryInMs: 0,
          client,
        });

        const abortWait = createAbortWait(signal);
        try {
          await Promise.race([disconnected.promise, abortWait.promise]);
        } finally {
          abortWait.dispose();
        }

        if (signal.aborted) break;

        const connectionDuration = Math.max(
          0,
          this.options.now() - connectedAt,
        );
        if (connectionDuration >= this.options.stableConnectionMs) {
          consecutiveFailures = 0;
        }

        throw closeError ?? new ClientDisconnectedError();
      } catch (error) {
        if (signal.aborted) break;

        await safeDisconnect(client);
        unsubscribeState?.();
        unsubscribeClose?.();

        consecutiveFailures += 1;
        const retryInMs = calculateBackoffDelay(
          consecutiveFailures - 1,
          this.options,
        );

        this.publish({
          status: "reconnecting",
          attempt: consecutiveFailures,
          retryInMs,
          lastError: error,
        });

        const elapsed = await waitForDelay(
          retryInMs,
          this.options.scheduler,
          signal,
        );
        if (!elapsed) break;
        continue;
      } finally {
        unsubscribeState?.();
        unsubscribeClose?.();
        await safeDisconnect(client);
      }

      // The only normal exit from the connected wait is cancellation.
      if (signal.aborted) break;
    }
  }

  private publish(next: ConnectionSupervisorSnapshot): void {
    this.snapshot = Object.freeze({ ...next });
    this.events.emit("state", this.snapshot);
  }
}

function normalizeOptions(
  options: ConnectionSupervisorOptions,
): NormalizedOptions {
  if (!options || typeof options.createClient !== "function") {
    throw new InvalidSupervisorOptionsError("createClient must be a function.");
  }

  const normalized: NormalizedOptions = {
    createClient: options.createClient,
    initialBackoffMs: options.initialBackoffMs ?? 1_000,
    maxBackoffMs: options.maxBackoffMs ?? 30_000,
    backoffMultiplier: options.backoffMultiplier ?? 2,
    jitterRatio: options.jitterRatio ?? 0.2,
    stableConnectionMs: options.stableConnectionMs ?? 30_000,
    scheduler: options.scheduler ?? systemTimerScheduler,
    random: options.random ?? Math.random,
    now: options.now ?? Date.now,
    onListenerError: options.onListenerError,
  };

  if (
    typeof normalized.random !== "function" ||
    typeof normalized.now !== "function"
  ) {
    throw new InvalidSupervisorOptionsError(
      "random and now must be functions.",
    );
  }
  if (
    !normalized.scheduler ||
    typeof normalized.scheduler.schedule !== "function"
  ) {
    throw new InvalidSupervisorOptionsError(
      "scheduler must implement schedule().",
    );
  }

  if (
    !Number.isFinite(normalized.initialBackoffMs) ||
    normalized.initialBackoffMs <= 0 ||
    !Number.isFinite(normalized.maxBackoffMs) ||
    normalized.maxBackoffMs < normalized.initialBackoffMs ||
    !Number.isFinite(normalized.backoffMultiplier) ||
    normalized.backoffMultiplier < 1 ||
    !Number.isFinite(normalized.jitterRatio) ||
    normalized.jitterRatio < 0 ||
    normalized.jitterRatio >= 1 ||
    !Number.isFinite(normalized.stableConnectionMs) ||
    normalized.stableConnectionMs < 0
  ) {
    throw new InvalidSupervisorOptionsError(
      "Backoff values must be finite and positive; maxBackoffMs must be at least initialBackoffMs, multiplier >= 1, jitterRatio in [0, 1), and stableConnectionMs >= 0.",
    );
  }

  return normalized;
}

function calculateBackoffDelay(
  failureIndex: number,
  options: Pick<
    NormalizedOptions,
    | "initialBackoffMs"
    | "maxBackoffMs"
    | "backoffMultiplier"
    | "jitterRatio"
    | "random"
  >,
): number {
  const exponential =
    options.initialBackoffMs * options.backoffMultiplier ** failureIndex;
  const capped = Math.min(options.maxBackoffMs, exponential);
  const sample = options.random();
  if (!Number.isFinite(sample) || sample < 0 || sample > 1) {
    throw new InvalidSupervisorOptionsError(
      "random must return a number between 0 and 1.",
    );
  }
  const random = clamp(sample, 0, 1);
  const jitter = 1 - options.jitterRatio + 2 * options.jitterRatio * random;
  return Math.min(
    options.maxBackoffMs,
    Math.max(1, Math.round(capped * jitter)),
  );
}

function waitForDelay(
  delayMs: number,
  scheduler: TimerScheduler,
  signal: AbortSignal,
): Promise<boolean> {
  if (signal.aborted) return Promise.resolve(false);

  return new Promise((resolve) => {
    let settled = false;
    let cancelTimer: () => void = () => undefined;

    const finish = (elapsed: boolean) => {
      if (settled) return;
      settled = true;
      cancelTimer();
      signal.removeEventListener("abort", onAbort);
      resolve(elapsed);
    };
    const onAbort = () => finish(false);

    signal.addEventListener("abort", onAbort, { once: true });
    cancelTimer = scheduler.schedule(() => finish(true), delayMs);

    // Also handle schedulers that invoke the callback synchronously.
    if (settled) cancelTimer();
    if (signal.aborted) finish(false);
  });
}

function createAbortWait(signal: AbortSignal): {
  promise: Promise<void>;
  dispose: () => void;
} {
  if (signal.aborted) {
    return { promise: Promise.resolve(), dispose: () => undefined };
  }

  let listener: (() => void) | undefined;
  const promise = new Promise<void>((resolve) => {
    listener = resolve;
    signal.addEventListener("abort", listener, { once: true });
  });

  return {
    promise,
    dispose: () => {
      if (listener) signal.removeEventListener("abort", listener);
      listener = undefined;
    },
  };
}

function raceWithAbort<T>(
  promise: Promise<T>,
  signal: AbortSignal,
): Promise<T> {
  if (signal.aborted) return Promise.reject(abortReason(signal));

  return new Promise<T>((resolve, reject) => {
    const onAbort = () => {
      cleanup();
      reject(abortReason(signal));
    };
    const cleanup = () => signal.removeEventListener("abort", onAbort);

    signal.addEventListener("abort", onAbort, { once: true });
    promise.then(
      (value) => {
        cleanup();
        resolve(value);
      },
      (error: unknown) => {
        cleanup();
        reject(error);
      },
    );
  });
}

function abortReason(signal: AbortSignal): unknown {
  return signal.reason ?? new Error("The operation was aborted.");
}

async function safeDisconnect(
  client: LinkPTTClient | undefined,
): Promise<void> {
  if (!client) return;
  try {
    await client.disconnect();
  } catch {
    // Cleanup must not prevent the retry loop from continuing.
  }
}

function createDeferred<T>(): {
  promise: Promise<T>;
  resolve: (value: T) => void;
} {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}

function clamp(value: number, minimum: number, maximum: number): number {
  return Math.min(maximum, Math.max(minimum, value));
}
