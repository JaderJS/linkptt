import type {
  LinkPTTClient,
  RequestOptions,
} from "../client/linkptt-client.js";
import type {
  ConnectionSupervisor,
  ConnectionSupervisorSnapshot,
} from "../connection/connection-supervisor.js";
import {
  ClientDisconnectedError,
  ClientNotConnectedError,
  LinkPTTError,
} from "../errors.js";
import {
  TypedEventEmitter,
  type ListenerErrorHandler,
} from "../events/typed-event-emitter.js";
import type { Unsubscribe } from "../ports/unsubscribe.js";
import type { SessionManagerEvents } from "./session-events.js";
import type {
  JoinRoomOptions,
  LeaveRoomOptions,
  RoomFloorSnapshot,
  RoomJoinedPayload,
  RoomLeftPayload,
  RoomParticipantDetails,
  RoomParticipantPayload,
  RoomSessionSnapshot,
} from "./session-types.js";

const ROOM_JOIN = "room.join";
const ROOM_JOINED = "room.joined";
const ROOM_LEAVE = "room.leave";
const ROOM_LEFT = "room.left";
const ROOM_PARTICIPANT_JOINED = "room.participant_joined";
const ROOM_PARTICIPANT_LEFT = "room.participant_left";

export class InvalidRoomIdError extends LinkPTTError {
  constructor() {
    super("INVALID_ROOM_ID", "Room ID must be a non-empty string.");
  }
}

export class InvalidRoomResponseError extends LinkPTTError {
  constructor(message: string) {
    super("INVALID_ROOM_RESPONSE", message);
  }
}

export class SessionManagerDisposedError extends LinkPTTError {
  constructor() {
    super("SESSION_MANAGER_DISPOSED", "The session manager has been disposed.");
  }
}

export interface SessionManagerOptions {
  readonly supervisor: ConnectionSupervisor;
  readonly onListenerError?: ListenerErrorHandler;
}

interface RoomEntry {
  readonly roomId: string;
  desired: boolean;
  status: RoomSessionSnapshot["status"];
  participantId?: string;
  participants?: readonly string[];
  participantDetails?: readonly RoomParticipantDetails[];
  floor: RoomFloorSnapshot;
  error?: unknown;
  joinPromise?: Promise<RoomSessionSnapshot>;
  leavePromise?: Promise<void>;
}

interface ParsedRoomJoined {
  readonly room_id: string;
  readonly participant_id: string;
  readonly participants?: readonly string[];
  readonly participantDetails?: readonly RoomParticipantDetails[];
  readonly floor: RoomFloorSnapshot;
}

/**
 * Maintains desired room memberships across ConnectionSupervisor reconnects.
 *
 * A participant ID belongs to one server-side WebSocket session only. When
 * that connection is lost, the ID is discarded and desired rooms are joined
 * again on the next connection. Floor leases and PTT state are deliberately
 * not stored or restored here.
 */
export class SessionManager {
  private readonly supervisor: ConnectionSupervisor;
  private readonly events: TypedEventEmitter<SessionManagerEvents>;
  private readonly rooms = new Map<string, RoomEntry>();

  private unsubscribeSupervisor?: Unsubscribe;
  private unsubscribeClientMessage?: Unsubscribe;
  private client?: LinkPTTClient;
  private connectionEpoch = 0;
  private restorePromise?: Promise<void>;
  private readonly lifetimeController = new AbortController();
  private disposed = false;

  constructor(options: SessionManagerOptions) {
    if (!options?.supervisor) {
      throw new TypeError("A ConnectionSupervisor is required.");
    }

    this.supervisor = options.supervisor;
    this.events = new TypedEventEmitter(options.onListenerError);
    this.unsubscribeSupervisor = this.supervisor.on("state", (snapshot) => {
      this.handleSupervisorState(snapshot);
    });

    // ConnectionSupervisor does not replay state when subscribing, so read its
    // current snapshot after installing the listener to avoid a missed connect.
    this.handleSupervisorState(this.supervisor.state);
  }

  on<TKey extends keyof SessionManagerEvents>(
    event: TKey,
    listener: (payload: SessionManagerEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.on(event, listener);
  }

  once<TKey extends keyof SessionManagerEvents>(
    event: TKey,
    listener: (payload: SessionManagerEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.once(event, listener);
  }

  getRoom(roomId: string): RoomSessionSnapshot | undefined {
    const normalized = normalizeRoomId(roomId);
    const entry = this.rooms.get(normalized);
    return entry ? snapshotOf(entry) : undefined;
  }

  getRooms(): readonly RoomSessionSnapshot[] {
    return [...this.rooms.values()].map(snapshotOf);
  }

  /**
   * Adds a room to the desired set and joins it on the active connection.
   * If the request is interrupted by a disconnect, the desired room remains
   * registered and is automatically restored on the next connection.
   */
  async joinRoom(
    roomId: string,
    options: JoinRoomOptions = {},
  ): Promise<RoomSessionSnapshot> {
    this.assertActive();
    const normalized = normalizeRoomId(roomId);
    const client = this.getConnectedClient();
    const epoch = this.connectionEpoch;

    let entry = this.rooms.get(normalized);

    if (entry?.leavePromise) {
      try {
        await entry.leavePromise;
      } catch {
        // A subsequent explicit join is allowed to retry after a failed leave.
      }
      entry = this.rooms.get(normalized);
    }

    if (!entry) {
      entry = {
        roomId: normalized,
        desired: true,
        status: "desired",
        floor: {
          status: "unknown",
        },
      };
      this.rooms.set(normalized, entry);
      this.publishRoomState(entry);
    } else {
      entry.desired = true;
      entry.error = undefined;

      if (entry.participantId && this.isCurrentClient(client, epoch)) {
        entry.status = "joined";
        this.publishRoomState(entry);
        return snapshotOf(entry);
      }

      if (entry.status === "failed" || entry.status === "leaving") {
        entry.status = "desired";
        this.publishRoomState(entry);
      }
    }

    return this.ensureJoined(entry, client, epoch, options);
  }

  /**
   * Removes a room from the desired set. If connected and currently joined,
   * sends room.leave; otherwise removes the local desired membership only.
   */
  async leaveRoom(
    roomId: string,
    options: LeaveRoomOptions = {},
  ): Promise<void> {
    this.assertActive();
    const normalized = normalizeRoomId(roomId);
    const entry = this.rooms.get(normalized);
    if (!entry) return;

    if (entry.leavePromise) return entry.leavePromise;

    entry.desired = false;
    entry.error = undefined;

    const client = this.client;
    const epoch = this.connectionEpoch;

    const operation = this.performLeave(entry, client, epoch, options);
    entry.leavePromise = operation;
    void operation.then(
      () => this.clearLeavePromise(entry, operation),
      () => this.clearLeavePromise(entry, operation),
    );

    return operation;
  }

  /**
   * Detaches from the supervisor. It does not stop the supervisor or send
   * room.leave messages; closing the underlying connection makes the server
   * clean up its memberships.
   */
  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.lifetimeController.abort(new SessionManagerDisposedError());
    this.connectionEpoch += 1;
    this.unsubscribeSupervisor?.();
    this.unsubscribeClientMessage?.();
    this.unsubscribeSupervisor = undefined;
    this.unsubscribeClientMessage = undefined;
    this.client = undefined;
    this.rooms.clear();
    this.events.removeAllListeners();
  }

  private async ensureJoined(
    entry: RoomEntry,
    client: LinkPTTClient,
    epoch: number,
    options: JoinRoomOptions,
  ): Promise<RoomSessionSnapshot> {
    if (!entry.desired) {
      throw new ClientDisconnectedError();
    }
    if (entry.status === "joined" && entry.participantId) {
      return snapshotOf(entry);
    }
    if (entry.joinPromise) return entry.joinPromise;
    if (!this.isCurrentClient(client, epoch)) {
      throw new ClientNotConnectedError();
    }

    const operation = this.performJoin(entry, client, epoch, options);
    entry.joinPromise = operation;
    void operation.then(
      () => this.clearJoinPromise(entry, operation),
      () => this.clearJoinPromise(entry, operation),
    );
    return operation;
  }

  private async performJoin(
    entry: RoomEntry,
    client: LinkPTTClient,
    epoch: number,
    options: JoinRoomOptions,
  ): Promise<RoomSessionSnapshot> {
    entry.status = "joining";
    entry.error = undefined;
    entry.participants = undefined;
    entry.participantDetails = undefined;
    entry.floor = {
      status: "unknown",
    };
    this.publishRoomState(entry);

    const composedSignal = combineAbortSignals(
      options.signal,
      this.lifetimeController.signal,
    );
    try {
      const response = await client.request<RoomJoinedPayload>(
        ROOM_JOIN,
        { room_id: entry.roomId },
        requestOptions([ROOM_JOINED], options, composedSignal.signal),
      );

      if (
        !this.isCurrentClient(client, epoch) ||
        this.rooms.get(entry.roomId) !== entry
      ) {
        throw new ClientDisconnectedError();
      }

      const payload = parseRoomJoined(response.payload, entry.roomId);
      entry.participantId = payload.participant_id;
      entry.participants = payload.participants;
      entry.participantDetails = payload.participantDetails;
      entry.floor = payload.floor;
      entry.status = "joined";
      entry.error = undefined;
      const snapshot = snapshotOf(entry);
      this.publishRoomState(entry);
      this.events.emit("room.joined", snapshot);
      return snapshot;
    } catch (error) {
      if (this.rooms.get(entry.roomId) === entry && entry.desired) {
        if (this.isCurrentClient(client, epoch)) {
          entry.status = "failed";
          entry.error = error;
          this.publishRoomState(entry);
          this.events.emit("room.error", {
            roomId: entry.roomId,
            operation: "join",
            error,
          });
        } else {
          entry.participantId = undefined;
          entry.status = "desired";
          entry.error = undefined;
          this.publishRoomState(entry);
        }
      }
      throw error;
    } finally {
      composedSignal.dispose();
    }
  }

  private async performLeave(
    entry: RoomEntry,
    client: LinkPTTClient | undefined,
    epoch: number,
    options: LeaveRoomOptions,
  ): Promise<void> {
    try {
      // If a join is already in flight, wait for it before deciding whether
      // a server-side leave is still necessary.
      try {
        await entry.joinPromise;
      } catch {
        // A failed/interrupted join has no confirmed participant to leave.
      }

      if (this.rooms.get(entry.roomId) !== entry) return;

      const participantId = entry.participantId;
      if (!participantId || !client || !this.isCurrentClient(client, epoch)) {
        this.removeRoomEntry(entry);
        this.events.emit("room.left", {
          roomId: entry.roomId,
          participantId,
          confirmed: false,
        });
        return;
      }

      entry.status = "leaving";
      this.publishRoomState(entry);

      const composedSignal = combineAbortSignals(
        options.signal,
        this.lifetimeController.signal,
      );
      let response;
      try {
        response = await client.request<RoomLeftPayload>(
          ROOM_LEAVE,
          { room_id: entry.roomId },
          requestOptions([ROOM_LEFT], options, composedSignal.signal),
        );
      } finally {
        composedSignal.dispose();
      }

      if (
        !this.isCurrentClient(client, epoch) ||
        this.rooms.get(entry.roomId) !== entry
      ) {
        return;
      }

      parseRoomLeft(response.payload, entry.roomId);
      this.removeRoomEntry(entry);
      this.events.emit("room.left", {
        roomId: entry.roomId,
        participantId,
        confirmed: true,
      });
    } catch (error) {
      if (!this.isCurrentClient(client, epoch)) {
        if (this.rooms.get(entry.roomId) === entry) {
          this.removeRoomEntry(entry);
        }
        return;
      }

      entry.status = "failed";
      entry.error = error;
      this.publishRoomState(entry);
      this.events.emit("room.error", {
        roomId: entry.roomId,
        operation: "leave",
        error,
      });
      throw error;
    }
  }

  private handleSupervisorState(snapshot: ConnectionSupervisorSnapshot): void {
    if (this.disposed) return;

    const nextClient =
      snapshot.status === "connected" ? snapshot.client : undefined;
    if (nextClient === this.client) return;

    this.unsubscribeClientMessage?.();
    this.unsubscribeClientMessage = undefined;
    this.client = nextClient;
    this.connectionEpoch += 1;

    if (!nextClient) {
      for (const entry of [...this.rooms.values()]) {
        // A locally requested leave must not be restored after a disconnect.
        if (!entry.desired) {
          this.removeRoomEntry(entry);
          continue;
        }

        entry.participantId = undefined;
        entry.participants = undefined;
        entry.participantDetails = undefined;
        entry.floor = {
          status: "unknown",
        };
        entry.status = "desired";
        entry.error = undefined;
        // Detach stale operations. Their completion handlers check identity
        // and connection epoch before mutating current session state.
        entry.joinPromise = undefined;
        entry.leavePromise = undefined;
        this.publishRoomState(entry);
      }
      return;
    }

    this.unsubscribeClientMessage = nextClient.on(
      "control.message",
      (message) => {
        if (this.client !== nextClient) return;
        this.handleControlMessage(message.type, message.payload);
      },
    );

    this.scheduleRestore(nextClient, this.connectionEpoch);
  }

  private scheduleRestore(client: LinkPTTClient, epoch: number): void {
    if (this.restorePromise) return;

    const operation = this.restoreDesiredRooms(client, epoch);
    this.restorePromise = operation;
    const clear = () => {
      if (this.restorePromise === operation) this.restorePromise = undefined;

      const current = this.client;
      if (current && this.hasPendingDesiredRooms()) {
        this.scheduleRestore(current, this.connectionEpoch);
      }
    };
    void operation.then(clear, clear);
  }

  private async restoreDesiredRooms(
    client: LinkPTTClient,
    epoch: number,
  ): Promise<void> {
    const pending = [...this.rooms.values()].filter(
      (entry) =>
        entry.desired && !entry.participantId && entry.status === "desired",
    );
    if (pending.length === 0) return;

    this.events.emit("rooms.restore.started", {
      roomIds: pending.map((entry) => entry.roomId),
    });

    const joinedRoomIds: string[] = [];
    const failedRoomIds: string[] = [];
    let interrupted = false;

    for (const entry of pending) {
      if (!this.isCurrentClient(client, epoch)) {
        interrupted = true;
        break;
      }

      try {
        await this.ensureJoined(entry, client, epoch, {});
        joinedRoomIds.push(entry.roomId);
      } catch {
        failedRoomIds.push(entry.roomId);
        if (!this.isCurrentClient(client, epoch)) {
          interrupted = true;
          break;
        }
      }
    }

    this.events.emit("rooms.restore.completed", {
      joinedRoomIds,
      failedRoomIds,
      interrupted,
    });
  }

  private handleControlMessage(type: string, payload: unknown): void {
    if (type !== ROOM_PARTICIPANT_JOINED && type !== ROOM_PARTICIPANT_LEFT) {
      return;
    }

    const participant = parseRoomParticipant(payload);
    if (!participant) return;

    const entry = this.rooms.get(participant.room_id);

    if (!entry?.desired || entry.status !== "joined") return;
    if (entry.participantId === participant.participant_id) return;

    if (entry.participants !== undefined) {
      const alreadyPresent = entry.participants.includes(
        participant.participant_id,
      );

      if (type === ROOM_PARTICIPANT_JOINED) {
        if (!alreadyPresent) {
          entry.participants = [
            ...entry.participants,
            participant.participant_id,
          ].sort();
        }

        if (entry.participantDetails !== undefined) {
          const previous = entry.participantDetails.find(
            (item) => item.participantId === participant.participant_id,
          );

          const displayName = participant.display_name ?? previous?.displayName;

          entry.participantDetails = [
            ...entry.participantDetails.filter(
              (item) => item.participantId !== participant.participant_id,
            ),
            {
              participantId: participant.participant_id,
              ...(displayName ? { displayName } : {}),
            },
          ].sort((a, b) => a.participantId.localeCompare(b.participantId));
        }

        this.publishRoomState(entry);
      }

      if (type === ROOM_PARTICIPANT_LEFT && alreadyPresent) {
        entry.participants = entry.participants.filter(
          (participantId) => participantId !== participant.participant_id,
        );

        if (entry.participantDetails !== undefined) {
          entry.participantDetails = entry.participantDetails.filter(
            (item) => item.participantId !== participant.participant_id,
          );
        }

        this.publishRoomState(entry);
      }
    }

    this.events.emit(
      type === ROOM_PARTICIPANT_JOINED
        ? "room.participant.joined"
        : "room.participant.left",
      {
        roomId: participant.room_id,
        participantId: participant.participant_id,
        ...(participant.display_name
          ? { displayName: participant.display_name }
          : {}),
      },
    );
  }

  private getConnectedClient(): LinkPTTClient {
    const client = this.client;
    if (!client || client.connectionState !== "connected") {
      throw new ClientNotConnectedError();
    }
    return client;
  }

  private isCurrentClient(
    client: LinkPTTClient | undefined,
    epoch: number,
  ): boolean {
    return (
      client !== undefined &&
      !this.disposed &&
      this.client === client &&
      this.connectionEpoch === epoch &&
      client.connectionState === "connected"
    );
  }

  private hasPendingDesiredRooms(): boolean {
    return [...this.rooms.values()].some(
      (entry) =>
        entry.desired && !entry.participantId && entry.status === "desired",
    );
  }

  private publishRoomState(entry: RoomEntry): void {
    if (this.rooms.get(entry.roomId) !== entry) return;
    this.events.emit("room.state", snapshotOf(entry));
  }

  private removeRoomEntry(entry: RoomEntry): void {
    if (this.rooms.get(entry.roomId) !== entry) return;
    this.rooms.delete(entry.roomId);
  }

  private clearJoinPromise(
    entry: RoomEntry,
    operation: Promise<RoomSessionSnapshot>,
  ): void {
    if (entry.joinPromise === operation) entry.joinPromise = undefined;
  }

  private clearLeavePromise(entry: RoomEntry, operation: Promise<void>): void {
    if (entry.leavePromise === operation) entry.leavePromise = undefined;
  }

  private assertActive(): void {
    if (this.disposed) throw new SessionManagerDisposedError();
  }
}

function normalizeRoomId(roomId: string): string {
  if (typeof roomId !== "string" || roomId.trim().length === 0) {
    throw new InvalidRoomIdError();
  }
  return roomId.trim();
}

function requestOptions(
  expectedTypes: readonly string[],
  options: JoinRoomOptions | LeaveRoomOptions,
  signal?: AbortSignal,
): RequestOptions {
  return {
    expectedTypes,
    timeoutMs: options.timeoutMs,
    signal,
  };
}

function combineAbortSignals(...signals: Array<AbortSignal | undefined>): {
  signal: AbortSignal;
  dispose: () => void;
} {
  const controller = new AbortController();
  const active = signals.filter(
    (signal): signal is AbortSignal => signal !== undefined,
  );
  const listeners = new Map<AbortSignal, () => void>();

  for (const signal of active) {
    if (signal.aborted) {
      controller.abort(signal.reason);
      break;
    }

    const listener = () => {
      if (!controller.signal.aborted) controller.abort(signal.reason);
    };
    listeners.set(signal, listener);
    signal.addEventListener("abort", listener, { once: true });
  }

  return {
    signal: controller.signal,
    dispose: () => {
      for (const [signal, listener] of listeners) {
        signal.removeEventListener("abort", listener);
      }
      listeners.clear();
    },
  };
}

function snapshotOf(entry: RoomEntry): RoomSessionSnapshot {
  return Object.freeze({
    roomId: entry.roomId,
    desired: entry.desired,
    status: entry.status,

    ...(entry.participantId ? { participantId: entry.participantId } : {}),

    ...(entry.participants !== undefined
      ? { participants: Object.freeze([...entry.participants]) }
      : {}),

    ...(entry.participantDetails !== undefined
      ? {
          participantDetails: Object.freeze(
            entry.participantDetails.map((participant) =>
              Object.freeze({ ...participant }),
            ),
          ),
        }
      : {}),
    floor: Object.freeze({ ...entry.floor }),

    ...(entry.error !== undefined ? { error: entry.error } : {}),
  });
}

function parseRoomJoined(
  payload: unknown,
  requestedRoomId: string,
): ParsedRoomJoined {
  if (!isRecord(payload)) {
    throw new InvalidRoomResponseError(
      "room.joined payload must be an object.",
    );
  }

  const roomId = nonEmptyString(payload.room_id);
  const participantId = nonEmptyString(payload.participant_id);

  if (!roomId || !participantId) {
    throw new InvalidRoomResponseError(
      "room.joined payload requires room_id and participant_id.",
    );
  }

  if (roomId !== requestedRoomId) {
    throw new InvalidRoomResponseError(
      `room.joined returned room_id "${roomId}" for requested room "${requestedRoomId}".`,
    );
  }

  const hasParticipants = Object.hasOwn(payload, "participants");

  const hasFloor = Object.hasOwn(payload, "floor");

  // Servidor antigo: ainda não existe snapshot.
  if (!hasParticipants && !hasFloor) {
    return {
      room_id: roomId,
      participant_id: participantId,
      floor: {
        status: "unknown",
      },
    };
  }

  if (hasParticipants !== hasFloor) {
    throw new InvalidRoomResponseError(
      "room.joined snapshot must include both participants and floor.",
    );
  }

  if (!Array.isArray(payload.participants)) {
    throw new InvalidRoomResponseError(
      "room.joined participants must be an array.",
    );
  }

  const participants: string[] = [];
  const participantDetails: RoomParticipantDetails[] = [];

  for (const item of payload.participants as unknown[]) {
    if (!isRecord(item)) {
      throw new InvalidRoomResponseError(
        "room.joined participants must contain objects.",
      );
    }

    const id = nonEmptyString(item.participant_id);

    if (!id) {
      throw new InvalidRoomResponseError(
        "room.joined participant requires participant_id.",
      );
    }

    if (
      item.display_name !== undefined &&
      typeof item.display_name !== "string"
    ) {
      throw new InvalidRoomResponseError(
        "room.joined participant display_name must be a string.",
      );
    }

    if (participants.includes(id)) {
      throw new InvalidRoomResponseError(
        `room.joined contains duplicated participant "${id}".`,
      );
    }

    const displayName = nonEmptyString(item.display_name);

    participants.push(id);

    participantDetails.push({
      participantId: id,
      ...(displayName ? { displayName } : {}),
    });
  }

  participants.sort();

  participantDetails.sort((a, b) =>
    a.participantId.localeCompare(b.participantId),
  );

  if (!participants.includes(participantId)) {
    throw new InvalidRoomResponseError(
      "room.joined snapshot does not include the current participant.",
    );
  }

  participants.sort();

  if (payload.floor === null) {
    return {
      room_id: roomId,
      participant_id: participantId,
      participants,
      participantDetails,
      floor: {
        status: "free",
      },
    };
  }

  if (!isRecord(payload.floor)) {
    throw new InvalidRoomResponseError(
      "room.joined floor must be an object or null.",
    );
  }

  const floorParticipantId = nonEmptyString(payload.floor.participant_id);

  const leaseId = nonEmptyString(payload.floor.lease_id);

  const expiresAt = nonEmptyString(payload.floor.expires_at);

  if (!floorParticipantId || !leaseId || !expiresAt) {
    throw new InvalidRoomResponseError(
      "room.joined floor requires participant_id, lease_id and expires_at.",
    );
  }

  if (!Number.isFinite(Date.parse(expiresAt))) {
    throw new InvalidRoomResponseError(
      "room.joined floor expires_at must be a valid date.",
    );
  }

  if (!participants.includes(floorParticipantId)) {
    throw new InvalidRoomResponseError(
      "room.joined floor owner is not present in the participant list.",
    );
  }

  return {
    room_id: roomId,
    participant_id: participantId,
    participants,
    participantDetails,
    floor: {
      status: "held",
      participantId: floorParticipantId,
      leaseId,
      expiresAt,
    },
  };
}

function parseRoomLeft(
  payload: unknown,
  requestedRoomId: string,
): RoomLeftPayload {
  if (!isRecord(payload)) {
    throw new InvalidRoomResponseError("room.left payload must be an object.");
  }

  const roomId = nonEmptyString(payload.room_id);
  if (!roomId) {
    throw new InvalidRoomResponseError("room.left payload requires room_id.");
  }
  if (roomId !== requestedRoomId) {
    throw new InvalidRoomResponseError(
      `room.left returned room_id "${roomId}" for requested room "${requestedRoomId}".`,
    );
  }

  return { room_id: roomId };
}

function parseRoomParticipant(
  payload: unknown,
): RoomParticipantPayload | undefined {
  if (!isRecord(payload)) return undefined;

  const roomId = nonEmptyString(payload.room_id);
  const participantId = nonEmptyString(payload.participant_id);

  if (!roomId || !participantId) return undefined;

  if (
    payload.display_name !== undefined &&
    typeof payload.display_name !== "string"
  ) {
    return undefined;
  }

  const displayName = nonEmptyString(payload.display_name);

  return {
    room_id: roomId,
    participant_id: participantId,
    ...(displayName ? { display_name: displayName } : {}),
  };
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function nonEmptyString(value: unknown): string | undefined {
  return typeof value === "string" && value.trim().length > 0
    ? value.trim()
    : undefined;
}
