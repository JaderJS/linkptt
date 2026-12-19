import {
  TypedEventEmitter,
  type ListenerErrorHandler,
} from "../events/typed-event-emitter.js";
import type { ConnectionSupervisorSnapshot } from "../connection/connection-supervisor.js";
import type { LinkPTTClient } from "../client/linkptt-client.js";
import { LinkPTTError } from "../errors.js";
import type { AudioTransport } from "../ports/audio-transport.js";
import type { Unsubscribe } from "../ports/unsubscribe.js";
import type {
  FloorControlSnapshot,
  FloorLease,
} from "../floor-control/floor-types.js";
import type { SessionManager } from "../sessions/session-manager.js";
import type {
  AudioTransmissionEvents,
  AudioTransmissionSnapshot,
  OpusAudioFrame,
} from "./audio-types.js";

export class AudioTransmissionNotAuthorizedError extends LinkPTTError {
  constructor() {
    super(
      "AUDIO_TRANSMISSION_NOT_AUTHORIZED",
      "The current connection does not hold a valid floor lease.",
    );
  }
}

export class AudioRoomMismatchError extends LinkPTTError {
  constructor(frameRoomId: string, leaseRoomId: string) {
    super(
      "AUDIO_ROOM_MISMATCH",
      `Audio frame targets room "${frameRoomId}" but the active floor lease belongs to room "${leaseRoomId}".`,
    );
  }
}

export class AudioRoomNotJoinedError extends LinkPTTError {
  constructor(roomId: string) {
    super(
      "AUDIO_ROOM_NOT_JOINED",
      `Join room "${roomId}" before sending audio.`,
    );
  }
}

export class InvalidOpusAudioFrameError extends LinkPTTError {
  constructor(message: string) {
    super("INVALID_OPUS_AUDIO_FRAME", message);
  }
}

export class AudioTransportUnavailableError extends LinkPTTError {
  constructor() {
    super(
      "AUDIO_TRANSPORT_UNAVAILABLE",
      "The active LinkPTT connection does not provide an audio transport.",
    );
  }
}

export class AudioTransmissionDisposedError extends LinkPTTError {
  constructor() {
    super(
      "AUDIO_TRANSMISSION_DISPOSED",
      "The audio transmission service has been disposed.",
    );
  }
}

export interface AudioFloorAuthorization {
  readonly canTransmit: boolean;
  readonly currentLease: FloorLease | undefined;
  on(
    event: "state",
    listener: (snapshot: FloorControlSnapshot) => void,
  ): Unsubscribe;
}

export interface AudioConnectionSource {
  readonly state: ConnectionSupervisorSnapshot;
  readonly currentClient: LinkPTTClient | undefined;
  on(
    event: "state",
    listener: (snapshot: ConnectionSupervisorSnapshot) => void,
  ): Unsubscribe;
}

export interface AudioTransmissionServiceOptions {
  readonly supervisor: AudioConnectionSource;
  readonly floorControl: AudioFloorAuthorization;
  readonly sessions: Pick<SessionManager, "getRoom">;
  readonly onListenerError?: ListenerErrorHandler;
}

/**
 * Gates outbound Opus frames with the current server-granted floor lease.
 *
 * This service deliberately has no outbound queue. A frame is either written
 * immediately by the platform adapter or rejected, preventing stale audio
 * from being played after network congestion or a PTT release.
 */
export class AudioTransmissionService {
  private readonly supervisor: AudioConnectionSource;
  private readonly floorControl: AudioFloorAuthorization;
  private readonly sessions: Pick<SessionManager, "getRoom">;
  private readonly events: TypedEventEmitter<AudioTransmissionEvents>;
  private unsubscribeAudio?: Unsubscribe;
  private readonly unsubscribeFloorState: Unsubscribe;
  private readonly unsubscribeSupervisor: Unsubscribe;
  private activeAudioTransport?: AudioTransport;
  private disposed = false;

  constructor(options: AudioTransmissionServiceOptions) {
    if (!options?.supervisor)
      throw new TypeError("A ConnectionSupervisor is required.");
    if (!options.floorControl)
      throw new TypeError("A FloorControlService is required.");
    if (!options.sessions) throw new TypeError("A SessionManager is required.");

    this.supervisor = options.supervisor;
    this.floorControl = options.floorControl;
    this.sessions = options.sessions;
    this.events = new TypedEventEmitter(options.onListenerError);

    this.unsubscribeFloorState = this.floorControl.on("state", () =>
      this.publishState(),
    );
    this.unsubscribeSupervisor = this.supervisor.on("state", (snapshot) => {
      this.handleSupervisorState(snapshot);
    });
    this.handleSupervisorState(this.supervisor.state);
  }

  get state(): AudioTransmissionSnapshot {
    if (this.disposed)
      return Object.freeze({ canTransmit: false, disposed: true });

    const lease = this.floorControl.currentLease;
    const canTransmit =
      this.floorControl.canTransmit &&
      lease !== undefined &&
      this.activeAudioTransport !== undefined;

    return Object.freeze({
      canTransmit,
      ...(canTransmit && lease
        ? {
            roomId: lease.roomId,
            leaseExpiresAt: lease.expiresAt,
          }
        : {}),
      disposed: false,
    });
  }

  on<TKey extends keyof AudioTransmissionEvents>(
    event: TKey,
    listener: (payload: AudioTransmissionEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.on(event, listener);
  }

  once<TKey extends keyof AudioTransmissionEvents>(
    event: TKey,
    listener: (payload: AudioTransmissionEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.once(event, listener);
  }

  /**
   * Sends one frame only when its V2 room ID matches the active floor lease.
   * No buffering or retry is performed for audio frames.
   */
  async sendFrame(frame: OpusAudioFrame, signal?: AbortSignal): Promise<void> {
    this.assertActive();
    validateFrame(frame);

    if (signal?.aborted) {
      throw (
        signal.reason ??
        new DOMException("The operation was aborted.", "AbortError")
      );
    }

    const lease = this.floorControl.currentLease;
    if (!this.floorControl.canTransmit || !lease) {
      throw new AudioTransmissionNotAuthorizedError();
    }

    const roomId = frame.roomId.trim();
    if (!roomId || roomId !== frame.roomId) {
      throw new InvalidOpusAudioFrameError(
        "Outbound audio requires a non-empty, trimmed roomId (protocol V2).",
      );
    }
    if (roomId !== lease.roomId) {
      throw new AudioRoomMismatchError(roomId, lease.roomId);
    }

    const room = this.sessions.getRoom(roomId);
    if (!room || room.status !== "joined" || !room.desired) {
      throw new AudioRoomNotJoinedError(roomId);
    }

    // Clone before handing ownership to an adapter so callers may safely
    // reuse their PCM/Opus buffers after this method has been invoked.
    const transport = this.supervisor.currentClient?.audioTransport;
    if (!transport || transport !== this.activeAudioTransport) {
      throw new AudioTransportUnavailableError();
    }

    const safeFrame = cloneFrame(frame);

    try {
      await transport.sendAudio(safeFrame, signal);
      this.events.emit("audio.frame.sent", { frame: cloneFrame(safeFrame) });
    } catch (error) {
      this.events.emit("audio.error", { direction: "send", roomId, error });
      throw error;
    }
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.unsubscribeAudio?.();
    this.unsubscribeAudio = undefined;
    this.unsubscribeFloorState();
    this.unsubscribeSupervisor();
    this.activeAudioTransport = undefined;
    this.events.emit("state", this.state);
    this.events.removeAllListeners();
  }

  private assertActive(): void {
    if (this.disposed) throw new AudioTransmissionDisposedError();
  }

  private publishState(): void {
    if (!this.disposed) this.events.emit("state", this.state);
  }

  private handleSupervisorState(snapshot: ConnectionSupervisorSnapshot): void {
    if (this.disposed) return;
    const nextTransport = snapshot.client?.audioTransport;
    if (nextTransport === this.activeAudioTransport) {
      this.publishState();
      return;
    }

    this.unsubscribeAudio?.();
    this.unsubscribeAudio = undefined;
    this.activeAudioTransport = nextTransport;

    if (nextTransport) {
      this.unsubscribeAudio = nextTransport.onAudio((frame) => {
        if (this.disposed || this.activeAudioTransport !== nextTransport)
          return;
        this.events.emit("audio.frame.received", { frame: cloneFrame(frame) });
      });
    }
    this.publishState();
  }
}

function validateFrame(frame: OpusAudioFrame): void {
  if (!frame || typeof frame !== "object") {
    throw new InvalidOpusAudioFrameError("An audio frame object is required.");
  }
  if (
    !Number.isInteger(frame.flags) ||
    frame.flags < 0 ||
    frame.flags > 0xffff
  ) {
    throw new InvalidOpusAudioFrameError(
      "Audio flags must be an unsigned 16-bit integer.",
    );
  }
  if (
    !Number.isInteger(frame.sequence) ||
    frame.sequence < 0 ||
    frame.sequence > 0xffff_ffff
  ) {
    throw new InvalidOpusAudioFrameError(
      "Audio sequence must be an unsigned 32-bit integer.",
    );
  }
  if (
    !Number.isInteger(frame.timestamp) ||
    frame.timestamp < 0 ||
    frame.timestamp > 0xffff_ffff
  ) {
    throw new InvalidOpusAudioFrameError(
      "Audio timestamp must be an unsigned 32-bit integer.",
    );
  }
  if (
    !(frame.payload instanceof Uint8Array) ||
    frame.payload.byteLength === 0 ||
    frame.payload.byteLength > 0xffff
  ) {
    throw new InvalidOpusAudioFrameError(
      "Opus payload must contain between 1 and 65535 bytes.",
    );
  }
  if (typeof frame.roomId !== "string") {
    throw new InvalidOpusAudioFrameError("Audio roomId must be a string.");
  }
}

function cloneFrame(frame: OpusAudioFrame): OpusAudioFrame {
  return Object.freeze({
    roomId: frame.roomId,
    flags: frame.flags,
    sequence: frame.sequence,
    timestamp: frame.timestamp,
    payload: frame.payload.slice(),
  });
}
