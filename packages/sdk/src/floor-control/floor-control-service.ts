import type {
  ConnectionSupervisor,
  ConnectionSupervisorSnapshot,
} from "../connection/connection-supervisor.js";
import type { ControlMessage } from "../contracts/control-message.js";
import { ClientNotConnectedError, LinkPTTError } from "../errors.js";
import {
  TypedEventEmitter,
  type ListenerErrorHandler,
} from "../events/typed-event-emitter.js";
import type { TimerScheduler } from "../ports/timer-scheduler.js";
import { systemTimerScheduler } from "../ports/timer-scheduler.js";
import type { Unsubscribe } from "../ports/unsubscribe.js";
import type { SessionManager } from "../sessions/session-manager.js";
import type { FloorControlEvents } from "./floor-events.js";
import type {
  FloorControlSnapshot,
  FloorControlStatus,
  FloorDenial,
  FloorLease,
  FloorReleaseOptions,
  FloorRequestOptions,
} from "./floor-types.js";

const PTT_REQUEST = "ptt.request";
const PTT_GRANTED = "ptt.granted";
const PTT_DENIED = "ptt.denied";
const PTT_RENEW = "ptt.renew";
const PTT_RENEWED = "ptt.renewed";
const PTT_RELEASE = "ptt.release";
const PTT_RELEASED = "ptt.released";
const PTT_EXPIRED = "ptt.expired";

const DEFAULT_REQUEST_TIMEOUT_MS = 10_000;
const DEFAULT_RENEWAL_LEAD_TIME_MS = 10_000;

interface FloorGrantedPayload {
  readonly room_id: string;
  readonly participant_id: string;
  readonly lease_id: string;
  readonly expires_at: string;
}

interface FloorDeniedPayload {
  readonly room_id: string;
  readonly code: string;
  readonly message: string;
}

interface FloorRenewedPayload extends FloorGrantedPayload {}
interface FloorReleasedPayload {
  readonly room_id: string;
  readonly participant_id: string;
  readonly lease_id: string;
}
interface FloorExpiredPayload extends FloorReleasedPayload {}

interface PendingRequest {
  readonly roomId: string;
  readonly client: NonNullable<ConnectionSupervisorSnapshot["client"]>;
  readonly epoch: number;
  readonly promise: Promise<FloorControlSnapshot>;
}

export interface FloorControlServiceOptions {
  readonly supervisor: ConnectionSupervisor;
  readonly sessions: SessionManager;
  readonly scheduler?: TimerScheduler;
  readonly now?: () => number;
  /** Renew this many milliseconds before the server-provided expiry. */
  readonly renewalLeadTimeMs?: number;
  readonly requestTimeoutMs?: number;
  readonly onListenerError?: ListenerErrorHandler;
}

export class FloorRoomConflictError extends LinkPTTError {
  constructor(activeRoomId: string, requestedRoomId: string) {
    super(
      "FLOOR_ROOM_CONFLICT",
      `The connection already holds or requests the floor in room "${activeRoomId}"; it cannot request room "${requestedRoomId}" at the same time.`,
    );
  }
}

export class FloorNotJoinedError extends LinkPTTError {
  constructor(roomId: string) {
    super(
      "FLOOR_ROOM_NOT_JOINED",
      `Join room "${roomId}" before requesting its floor.`,
    );
  }
}

export class InvalidFloorResponseError extends LinkPTTError {
  constructor(message: string) {
    super("INVALID_FLOOR_RESPONSE", message);
  }
}

export class FloorOperationInProgressError extends LinkPTTError {
  constructor(operation: string) {
    super(
      "FLOOR_OPERATION_IN_PROGRESS",
      `A floor ${operation} operation is already in progress.`,
    );
  }
}

export class FloorRequestAbortedError extends LinkPTTError {
  constructor(reason?: unknown) {
    super(
      "FLOOR_REQUEST_ABORTED",
      "The floor request was aborted before it was sent.",
      reason === undefined ? undefined : { cause: reason },
    );
  }
}

export class FloorControlDisposedError extends LinkPTTError {
  constructor() {
    super(
      "FLOOR_CONTROL_DISPOSED",
      "The floor control service has been disposed.",
    );
  }
}

/**
 * Coordinates the single floor lease that the current Go WebSocket session
 * may hold. It never restores a lease after a reconnect.
 */
export class FloorControlService {
  private readonly supervisor: ConnectionSupervisor;
  private readonly sessions: SessionManager;
  private readonly scheduler: TimerScheduler;
  private readonly now: () => number;
  private readonly renewalLeadTimeMs: number;
  private readonly requestTimeoutMs: number;
  private readonly events: TypedEventEmitter<FloorControlEvents>;

  private snapshotValue: FloorControlSnapshot = Object.freeze({
    status: "idle",
  });
  private lease?: FloorLease;
  private leaseClient?: NonNullable<ConnectionSupervisorSnapshot["client"]>;
  private leaseEpoch = 0;
  private connectionEpoch = 0;
  private client?: NonNullable<ConnectionSupervisorSnapshot["client"]>;
  private unsubscribeSupervisor?: Unsubscribe;
  private unsubscribeRoomLeft?: Unsubscribe;
  private unsubscribeControlMessage?: Unsubscribe;
  private cancelRenewal?: () => void;
  private pendingRequest?: PendingRequest;
  private renewalPromise?: Promise<void>;
  private releasePromise?: Promise<void>;
  private releaseRequested = false;
  private disposed = false;
  private disposing = false;
  private disposePromise?: Promise<void>;

  constructor(options: FloorControlServiceOptions) {
    if (!options?.supervisor)
      throw new TypeError("A ConnectionSupervisor is required.");
    if (!options?.sessions)
      throw new TypeError("A SessionManager is required.");

    this.supervisor = options.supervisor;
    this.sessions = options.sessions;
    this.scheduler = options.scheduler ?? systemTimerScheduler;
    this.now = options.now ?? Date.now;
    this.renewalLeadTimeMs =
      options.renewalLeadTimeMs ?? DEFAULT_RENEWAL_LEAD_TIME_MS;
    this.requestTimeoutMs =
      options.requestTimeoutMs ?? DEFAULT_REQUEST_TIMEOUT_MS;
    this.events = new TypedEventEmitter(options.onListenerError);

    if (!this.scheduler || typeof this.scheduler.schedule !== "function") {
      throw new TypeError("scheduler must implement schedule().");
    }
    if (
      !Number.isFinite(this.renewalLeadTimeMs) ||
      this.renewalLeadTimeMs <= 0
    ) {
      throw new TypeError(
        "renewalLeadTimeMs must be a positive finite number.",
      );
    }
    if (!Number.isFinite(this.requestTimeoutMs) || this.requestTimeoutMs <= 0) {
      throw new TypeError("requestTimeoutMs must be a positive finite number.");
    }
    if (typeof this.now !== "function")
      throw new TypeError("now must be a function.");

    this.unsubscribeSupervisor = this.supervisor.on("state", (snapshot) => {
      this.handleSupervisorState(snapshot);
    });
    this.unsubscribeRoomLeft = this.sessions.on("room.left", ({ roomId }) => {
      if (this.snapshotValue.roomId === roomId) this.clearForRoomLeave(roomId);
    });
    this.handleSupervisorState(this.supervisor.state);
  }

  get state(): FloorControlSnapshot {
    return this.snapshotValue;
  }

  get currentLease(): FloorLease | undefined {
    return this.lease ? { ...this.lease } : undefined;
  }

  /**
   * True while the current lease is valid and the connection that received
   * it is still active. Renewal is in progress does not revoke transmit rights.
   */
  get canTransmit(): boolean {
    if (!this.lease || !this.leaseClient) return false;
    if (
      this.snapshotValue.status !== "granted" &&
      this.snapshotValue.status !== "renewing"
    )
      return false;
    return (
      this.supervisor.currentClient === this.leaseClient &&
      this.leaseClient.connectionState === "connected" &&
      this.leaseEpoch === this.connectionEpoch &&
      Date.parse(this.lease.expiresAt) > this.now()
    );
  }

  on<TKey extends keyof FloorControlEvents>(
    event: TKey,
    listener: (payload: FloorControlEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.on(event, listener);
  }

  once<TKey extends keyof FloorControlEvents>(
    event: TKey,
    listener: (payload: FloorControlEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.once(event, listener);
  }

  /**
   * Requests the floor for a room already joined by SessionManager.
   * A second request in the same room shares the in-flight operation. A
   * connection may hold at most one floor lease across all joined rooms.
   */
  requestFloor(
    roomId: string,
    options: FloorRequestOptions = {},
  ): Promise<FloorControlSnapshot> {
    this.assertUsable();
    const normalizedRoomId = normalizeRoomId(roomId);

    if (options.signal?.aborted) {
      return Promise.reject(
        new FloorRequestAbortedError(options.signal.reason),
      );
    }

    const membership = this.sessions.getRoom(normalizedRoomId);
    if (
      !membership ||
      membership.status !== "joined" ||
      !membership.participantId
    ) {
      return Promise.reject(new FloorNotJoinedError(normalizedRoomId));
    }

    if (this.pendingRequest) {
      if (this.pendingRequest.roomId !== normalizedRoomId) {
        return Promise.reject(
          new FloorRoomConflictError(
            this.pendingRequest.roomId,
            normalizedRoomId,
          ),
        );
      }
      return this.pendingRequest.promise;
    }

    if (this.lease) {
      if (this.lease.roomId !== normalizedRoomId) {
        return Promise.reject(
          new FloorRoomConflictError(this.lease.roomId, normalizedRoomId),
        );
      }
      if (
        this.snapshotValue.status === "granted" ||
        this.snapshotValue.status === "renewing"
      ) {
        return Promise.resolve(this.snapshotValue);
      }
      return Promise.reject(
        new FloorOperationInProgressError(this.snapshotValue.status),
      );
    }

    const client = this.supervisor.currentClient;
    if (!client) return Promise.reject(new ClientNotConnectedError());

    const epoch = this.connectionEpoch;
    this.releaseRequested = false;

    const signal = options.signal;
    const onAbort = () => {
      // Do not abort the WebSocket request after sending it: the server may
      // already have granted a lease. Latch a release and wait for its reply.
      this.releaseRequested = true;
      void this.releaseFloor(normalizedRoomId).catch(() => undefined);
    };
    signal?.addEventListener("abort", onAbort, { once: true });

    // Queue the operation in a microtask so the pending entry exists before
    // observers can react to the requesting state synchronously.
    const promise = Promise.resolve()
      .then(() =>
        this.performRequest(
          normalizedRoomId,
          membership.participantId!,
          client,
          epoch,
          options.timeoutMs,
        ),
      )
      .finally(() => signal?.removeEventListener("abort", onAbort));
    const pending: PendingRequest = {
      roomId: normalizedRoomId,
      client,
      epoch,
      promise,
    };
    this.pendingRequest = pending;
    this.publish({
      status: "requesting",
      roomId: normalizedRoomId,
      participantId: membership.participantId,
    });
    void promise.then(
      () => this.clearPendingRequest(pending),
      () => this.clearPendingRequest(pending),
    );
    return promise;
  }

  /**
   * Releases the current lease. Calling this while a grant/renewal is in
   * flight latches the release intent and waits for the operation to settle.
   */
  releaseFloor(
    roomId?: string,
    options: FloorReleaseOptions = {},
  ): Promise<void> {
    this.assertReleaseAllowed();
    const normalizedRoomId =
      roomId === undefined ? undefined : normalizeRoomId(roomId);

    const pending = this.pendingRequest;
    if (pending) {
      if (normalizedRoomId && normalizedRoomId !== pending.roomId) {
        return Promise.reject(
          new FloorRoomConflictError(pending.roomId, normalizedRoomId),
        );
      }
      this.releaseRequested = true;
      return pending.promise.then(
        async () => {
          if (
            this.lease &&
            (!normalizedRoomId || this.lease.roomId === normalizedRoomId)
          ) {
            await this.beginRelease(
              this.lease,
              this.leaseClient!,
              this.leaseEpoch,
              options.timeoutMs,
            );
          }
        },
        () => undefined,
      );
    }

    if (!this.lease) return Promise.resolve();
    if (normalizedRoomId && normalizedRoomId !== this.lease.roomId) {
      return Promise.reject(
        new FloorRoomConflictError(this.lease.roomId, normalizedRoomId),
      );
    }

    if (this.releasePromise) return this.releasePromise;
    if (this.renewalPromise) {
      this.releaseRequested = true;
      this.cancelRenewalTimer();
      return this.renewalPromise.then(
        async () => {
          if (this.lease)
            await this.beginRelease(
              this.lease,
              this.leaseClient!,
              this.leaseEpoch,
              options.timeoutMs,
            );
        },
        () => undefined,
      );
    }

    return this.beginRelease(
      this.lease,
      this.leaseClient!,
      this.leaseEpoch,
      options.timeoutMs,
    );
  }

  /**
   * Best-effort asynchronous disposal. An active lease is released while the
   * connection is still available; otherwise server-side disconnect cleanup
   * remains authoritative.
   */
  dispose(): Promise<void> {
    if (this.disposePromise) return this.disposePromise;
    if (this.disposed) return Promise.resolve();

    this.disposing = true;
    this.disposePromise = (async () => {
      try {
        await this.releaseFloor();
      } catch {
        // Disposal must complete even if the server is already unreachable.
      }
      this.cancelRenewalTimer();
      this.unsubscribeControlMessage?.();
      this.unsubscribeSupervisor?.();
      this.unsubscribeRoomLeft?.();
      this.unsubscribeControlMessage = undefined;
      this.unsubscribeSupervisor = undefined;
      this.unsubscribeRoomLeft = undefined;
      this.lease = undefined;
      this.leaseClient = undefined;
      this.pendingRequest = undefined;
      this.disposed = true;
      this.snapshotValue = Object.freeze({ status: "idle" });
      this.events.removeAllListeners();
    })();
    return this.disposePromise;
  }

  private async performRequest(
    roomId: string,
    participantId: string,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
    timeoutMs?: number,
  ): Promise<FloorControlSnapshot> {
    try {
      const response = await client.request<
        FloorGrantedPayload | FloorDeniedPayload
      >(
        PTT_REQUEST,
        { room_id: roomId },
        {
          expectedTypes: [PTT_GRANTED, PTT_DENIED],
          timeoutMs: timeoutMs ?? this.requestTimeoutMs,
        },
      );

      this.assertCurrent(client, epoch);
      if (response.type === PTT_DENIED) {
        const denial = parseDenial(response.payload, roomId);
        this.releaseRequested = false;
        this.publish({ status: "denied", roomId, participantId, denial });
        this.events.emit("floor.denied", denial);
        return this.snapshotValue;
      }

      const lease = parseGranted(response.payload, roomId);
      if (lease.participantId !== participantId) {
        throw new InvalidFloorResponseError(
          "The granted participant_id does not match the joined room session.",
        );
      }
      if (Date.parse(lease.expiresAt) <= this.now()) {
        throw new InvalidFloorResponseError(
          "The server returned an already expired floor lease.",
        );
      }

      this.lease = lease;
      this.leaseClient = client;
      this.leaseEpoch = epoch;

      if (this.releaseRequested) {
        // A release request is already waiting on this operation. Do not emit
        // floor.granted or expose a transmit-ready state in the meantime.
        this.publish(leaseSnapshot("releasing", lease));
        return this.snapshotValue;
      }

      this.publish(leaseSnapshot("granted", lease));
      this.events.emit("floor.granted", lease);
      this.scheduleRenewal(lease, client, epoch);
      return this.snapshotValue;
    } catch (error) {
      if (
        this.isCurrent(client, epoch) &&
        this.snapshotValue.status === "requesting"
      ) {
        this.releaseRequested = false;
        this.publish({ status: "failed", roomId, participantId, error });
        this.events.emit("floor.error", {
          roomId,
          operation: "request",
          error,
        });
      }
      throw error;
    }
  }

  private beginRelease(
    lease: FloorLease,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
    timeoutMs?: number,
  ): Promise<void> {
    if (this.releasePromise) return this.releasePromise;
    this.cancelRenewalTimer();
    this.releaseRequested = true;

    const operation = Promise.resolve()
      .then(() => this.performRelease(lease, client, epoch, timeoutMs))
      .finally(() => {
        if (this.releasePromise === operation) this.releasePromise = undefined;
      });
    this.releasePromise = operation;
    return operation;
  }

  private async performRelease(
    lease: FloorLease,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
    timeoutMs?: number,
  ): Promise<void> {
    if (!this.isCurrentLease(lease, client, epoch)) return;
    this.publish(leaseSnapshot("releasing", lease));

    try {
      const response = await client.request<
        FloorReleasedPayload | FloorExpiredPayload
      >(
        PTT_RELEASE,
        { room_id: lease.roomId, lease_id: lease.leaseId },
        {
          expectedTypes: [PTT_RELEASED, PTT_EXPIRED],
          timeoutMs: timeoutMs ?? this.requestTimeoutMs,
        },
      );
      if (!this.isCurrentLease(lease, client, epoch)) return;

      if (response.type === PTT_EXPIRED) {
        const expired = parseReleased(response.payload, lease);
        this.clearLease();
        this.publish({
          status: "expired",
          roomId: lease.roomId,
          participantId: lease.participantId,
        });
        this.events.emit("floor.expired", expired);
        return;
      }

      parseReleased(response.payload, lease);
      this.clearLease();
      this.publish({ status: "idle" });
      this.events.emit("floor.released", { lease, confirmed: true });
    } catch (error) {
      if (this.isCurrentLease(lease, client, epoch)) {
        this.clearLease();
        this.publish({
          status: "failed",
          roomId: lease.roomId,
          participantId: lease.participantId,
          error,
        });
        this.events.emit("floor.error", {
          roomId: lease.roomId,
          operation: "release",
          error,
        });
        this.events.emit("floor.released", { lease, confirmed: false });
      }
      // Do not renew after a release failure. The server's lease TTL is the
      // final safety net; the local client must stop transmitting immediately.
      throw error;
    }
  }

  private scheduleRenewal(
    lease: FloorLease,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
  ): void {
    this.cancelRenewalTimer();
    const remainingMs = Date.parse(lease.expiresAt) - this.now();
    if (!Number.isFinite(remainingMs) || remainingMs <= 0) {
      this.expireLocalLease(lease);
      return;
    }

    const delayMs =
      remainingMs > this.renewalLeadTimeMs
        ? remainingMs - this.renewalLeadTimeMs
        : Math.max(1, Math.floor(remainingMs / 2));

    let fired = false;
    const cancel = this.scheduler.schedule(() => {
      fired = true;
      this.cancelRenewal = undefined;
      void this.renewLease(lease, client, epoch);
    }, delayMs);
    if (fired) cancel();
    else this.cancelRenewal = cancel;
  }

  private renewLease(
    lease: FloorLease,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
  ): Promise<void> {
    if (!this.isCurrentLease(lease, client, epoch) || this.releaseRequested)
      return Promise.resolve();
    if (this.renewalPromise) return this.renewalPromise;

    const operation = Promise.resolve()
      .then(() => this.performRenewal(lease, client, epoch))
      .finally(() => {
        if (this.renewalPromise === operation) this.renewalPromise = undefined;
      });
    this.renewalPromise = operation;
    return operation;
  }

  private async performRenewal(
    lease: FloorLease,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
  ): Promise<void> {
    this.publish(leaseSnapshot("renewing", lease));
    try {
      const response = await client.request<
        FloorRenewedPayload | FloorExpiredPayload
      >(
        PTT_RENEW,
        { room_id: lease.roomId, lease_id: lease.leaseId },
        {
          expectedTypes: [PTT_RENEWED, PTT_EXPIRED],
          timeoutMs: this.requestTimeoutMs,
        },
      );
      if (!this.isCurrentLease(lease, client, epoch)) return;

      if (response.type === PTT_EXPIRED) {
        const expired = parseReleased(response.payload, lease);
        this.clearLease();
        this.publish({
          status: "expired",
          roomId: lease.roomId,
          participantId: lease.participantId,
        });
        this.events.emit("floor.expired", expired);
        return;
      }

      const renewed = parseGranted(response.payload, lease.roomId);
      if (
        renewed.participantId !== lease.participantId ||
        renewed.leaseId !== lease.leaseId
      ) {
        throw new InvalidFloorResponseError(
          "The renewed floor lease does not match the active lease.",
        );
      }
      if (Date.parse(renewed.expiresAt) <= this.now()) {
        throw new InvalidFloorResponseError(
          "The server returned an already expired renewed lease.",
        );
      }

      this.lease = renewed;
      if (this.releaseRequested) {
        // releaseFloor() is waiting for renewalPromise and will send the
        // release as soon as the renewed lease identity is known.
        this.publish(leaseSnapshot("releasing", renewed));
        return;
      }

      this.publish(leaseSnapshot("granted", renewed));
      this.events.emit("floor.renewed", renewed);
      this.scheduleRenewal(renewed, client, epoch);
    } catch (error) {
      if (!this.isCurrentLease(lease, client, epoch)) return;
      this.cancelRenewalTimer();
      this.clearLease();
      this.publish({
        status: "failed",
        roomId: lease.roomId,
        participantId: lease.participantId,
        error,
      });
      this.events.emit("floor.error", {
        roomId: lease.roomId,
        operation: "renew",
        error,
      });
      await this.bestEffortRelease(lease, client, epoch);
    }
  }

  private async bestEffortRelease(
    lease: FloorLease,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
  ): Promise<void> {
    if (!this.isCurrent(client, epoch)) return;
    try {
      await client.request<FloorReleasedPayload | FloorExpiredPayload>(
        PTT_RELEASE,
        { room_id: lease.roomId, lease_id: lease.leaseId },
        {
          expectedTypes: [PTT_RELEASED, PTT_EXPIRED],
          timeoutMs: Math.min(this.requestTimeoutMs, 3_000),
        },
      );
    } catch {
      // The lease expires on the server even if best-effort cleanup fails.
    }
  }

  private handleSupervisorState(snapshot: ConnectionSupervisorSnapshot): void {
    if (this.disposed) return;
    const nextClient =
      snapshot.status === "connected" ? snapshot.client : undefined;
    if (nextClient === this.client) return;

    this.unsubscribeControlMessage?.();
    this.unsubscribeControlMessage = undefined;
    this.client = nextClient;
    this.connectionEpoch += 1;

    if (!nextClient) {
      const previousLease = this.lease;
      const previousRoomId = this.snapshotValue.roomId;
      const hadFloorOperation = [
        "requesting",
        "granted",
        "renewing",
        "releasing",
      ].includes(this.snapshotValue.status);
      this.cancelRenewalTimer();
      this.lease = undefined;
      this.leaseClient = undefined;
      this.pendingRequest = undefined;
      this.releaseRequested = false;
      this.renewalPromise = undefined;
      this.releasePromise = undefined;
      if (previousLease || hadFloorOperation) {
        const roomId = previousLease?.roomId ?? previousRoomId;
        this.publish({ status: "lost", ...(roomId ? { roomId } : {}) });
        if (roomId)
          this.events.emit("floor.lost", {
            roomId,
            ...(previousLease ? { lease: previousLease } : {}),
          });
      }
      return;
    }

    if (this.snapshotValue.status === "lost") this.publish({ status: "idle" });
    this.unsubscribeControlMessage = nextClient.on(
      "control.message",
      (message) => {
        if (this.client === nextClient) this.handleControlMessage(message);
      },
    );
  }

  private handleControlMessage(message: ControlMessage): void {
    if (message.request_id) return;

    try {
      switch (message.type) {
        case PTT_GRANTED: {
          const lease = parseRemoteGranted(message.payload);
          this.events.emit("floor.remote.granted", lease);
          break;
        }
        case PTT_RENEWED: {
          const lease = parseRemoteGranted(message.payload);
          this.events.emit("floor.remote.renewed", lease);
          break;
        }
        case PTT_RELEASED: {
          const lease = parseRemoteReleased(message.payload);
          this.events.emit("floor.remote.released", lease);
          this.clearIfMatchingRemoteLease(lease, "released");
          break;
        }
        case PTT_EXPIRED: {
          const lease = parseRemoteReleased(message.payload);
          this.events.emit("floor.remote.expired", lease);
          this.clearIfMatchingRemoteLease(lease, "expired");
          break;
        }
      }
    } catch (error) {
      const roomId =
        readString(
          (message.payload as Record<string, unknown> | undefined)?.room_id,
        ) ?? "";
      if (roomId)
        this.events.emit("floor.error", {
          roomId,
          operation: "request",
          error,
        });
    }
  }

  private clearIfMatchingRemoteLease(
    event: Pick<FloorLease, "roomId" | "participantId" | "leaseId">,
    terminalStatus: "released" | "expired",
  ): void {
    const lease = this.lease;
    if (
      !lease ||
      lease.roomId !== event.roomId ||
      lease.participantId !== event.participantId ||
      lease.leaseId !== event.leaseId
    ) {
      return;
    }
    this.clearLease();
    if (terminalStatus === "released") {
      this.publish({ status: "idle" });
      this.events.emit("floor.released", { lease, confirmed: true });
    } else {
      this.publish({
        status: "expired",
        roomId: event.roomId,
        participantId: event.participantId,
      });
      this.events.emit("floor.expired", lease);
    }
  }

  private clearForRoomLeave(roomId: string): void {
    if (this.lease?.roomId === roomId) {
      const lease = this.lease;
      this.cancelRenewalTimer();
      this.clearLease();
      this.publish({ status: "idle" });
      this.events.emit("floor.released", { lease, confirmed: true });
      return;
    }
    if (this.pendingRequest?.roomId === roomId) {
      this.releaseRequested = true;
    }
  }

  private expireLocalLease(lease: FloorLease): void {
    if (this.lease !== lease) return;
    this.clearLease();
    this.publish({
      status: "expired",
      roomId: lease.roomId,
      participantId: lease.participantId,
    });
    this.events.emit("floor.expired", lease);
  }

  private clearLease(): void {
    this.cancelRenewalTimer();
    this.lease = undefined;
    this.leaseClient = undefined;
    this.leaseEpoch = 0;
    this.releaseRequested = false;
  }

  private cancelRenewalTimer(): void {
    this.cancelRenewal?.();
    this.cancelRenewal = undefined;
  }

  private publish(snapshot: FloorControlSnapshot): void {
    this.snapshotValue = Object.freeze({ ...snapshot });
    this.events.emit("state", this.snapshotValue);
  }

  private isCurrent(
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
  ): boolean {
    return (
      !this.disposed &&
      this.supervisor.currentClient === client &&
      client.connectionState === "connected" &&
      this.connectionEpoch === epoch
    );
  }

  private isCurrentLease(
    lease: FloorLease,
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
  ): boolean {
    return (
      this.lease?.leaseId === lease.leaseId &&
      this.lease.roomId === lease.roomId &&
      this.leaseClient === client &&
      this.leaseEpoch === epoch &&
      this.isCurrent(client, epoch)
    );
  }

  private assertCurrent(
    client: NonNullable<ConnectionSupervisorSnapshot["client"]>,
    epoch: number,
  ): void {
    if (!this.isCurrent(client, epoch)) throw new ClientNotConnectedError();
  }

  private assertUsable(): void {
    if (this.disposed || this.disposing) throw new FloorControlDisposedError();
  }

  private assertReleaseAllowed(): void {
    if (this.disposed) throw new FloorControlDisposedError();
  }

  private clearPendingRequest(pending: PendingRequest): void {
    if (this.pendingRequest === pending) this.pendingRequest = undefined;
  }
}

function normalizeRoomId(roomId: string): string {
  if (typeof roomId !== "string" || !roomId.trim()) {
    throw new FloorNotJoinedError(String(roomId));
  }
  return roomId.trim();
}

function leaseSnapshot(
  status: FloorControlStatus,
  lease: FloorLease,
): FloorControlSnapshot {
  return {
    status,
    roomId: lease.roomId,
    participantId: lease.participantId,
    leaseId: lease.leaseId,
    expiresAt: lease.expiresAt,
  };
}

function parseGranted(payload: unknown, expectedRoomId: string): FloorLease {
  const value = asRecord(payload, "PTT grant payload");
  const roomId = requiredString(value.room_id, "room_id");
  const participantId = requiredString(value.participant_id, "participant_id");
  const leaseId = requiredString(value.lease_id, "lease_id");
  const expiresAt = requiredString(value.expires_at, "expires_at");
  if (roomId !== expectedRoomId)
    throw new InvalidFloorResponseError(
      "The floor response room_id does not match the request.",
    );
  if (!Number.isFinite(Date.parse(expiresAt)))
    throw new InvalidFloorResponseError(
      "The floor response expires_at is not a valid timestamp.",
    );
  return Object.freeze({ roomId, participantId, leaseId, expiresAt });
}

function parseDenial(payload: unknown, expectedRoomId: string): FloorDenial {
  const value = asRecord(payload, "PTT denial payload");
  const roomId = requiredString(value.room_id, "room_id");
  if (roomId !== expectedRoomId)
    throw new InvalidFloorResponseError(
      "The floor denial room_id does not match the request.",
    );
  return Object.freeze({
    roomId,
    code: requiredString(value.code, "code"),
    message: requiredString(value.message, "message"),
  });
}

function parseReleased(payload: unknown, expected: FloorLease): FloorLease {
  const value = asRecord(payload, "PTT release payload");
  const roomId = requiredString(value.room_id, "room_id");
  const participantId = requiredString(value.participant_id, "participant_id");
  const leaseId = requiredString(value.lease_id, "lease_id");
  if (
    roomId !== expected.roomId ||
    participantId !== expected.participantId ||
    leaseId !== expected.leaseId
  ) {
    throw new InvalidFloorResponseError(
      "The floor release response does not match the active lease.",
    );
  }
  return expected;
}

function parseRemoteGranted(payload: unknown): FloorLease {
  const value = asRecord(payload, "remote PTT grant payload");
  const roomId = requiredString(value.room_id, "room_id");
  const participantId = requiredString(value.participant_id, "participant_id");
  const leaseId = requiredString(value.lease_id, "lease_id");
  const expiresAt = requiredString(value.expires_at, "expires_at");
  if (!Number.isFinite(Date.parse(expiresAt)))
    throw new InvalidFloorResponseError(
      "Remote floor expires_at is not a valid timestamp.",
    );
  return Object.freeze({ roomId, participantId, leaseId, expiresAt });
}

function parseRemoteReleased(payload: unknown): {
  readonly roomId: string;
  readonly participantId: string;
  readonly leaseId: string;
} {
  const value = asRecord(payload, "remote PTT release payload");
  return Object.freeze({
    roomId: requiredString(value.room_id, "room_id"),
    participantId: requiredString(value.participant_id, "participant_id"),
    leaseId: requiredString(value.lease_id, "lease_id"),
  });
}

function asRecord(
  value: unknown,
  description: string,
): Record<string, unknown> {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    throw new InvalidFloorResponseError(`${description} must be an object.`);
  }
  return value as Record<string, unknown>;
}

function requiredString(value: unknown, field: string): string {
  if (typeof value !== "string" || !value.trim()) {
    throw new InvalidFloorResponseError(
      `Floor response field "${field}" must be a non-empty string.`,
    );
  }
  return value;
}

function readString(value: unknown): string | undefined {
  return typeof value === "string" ? value : undefined;
}
