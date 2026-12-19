import { describe, expect, it } from "bun:test";
import {
  AudioRoomMismatchError,
  AudioRoomNotJoinedError,
  AudioTransmissionNotAuthorizedError,
  AudioTransportUnavailableError,
  type AudioConnectionSource,
  AudioTransmissionService,
  type AudioFloorAuthorization,
  type AudioTransport,
  type OpusAudioFrame,
  type FloorControlSnapshot,
  type FloorControlEvents,
} from "../src/index.js";
import { TypedEventEmitter } from "../src/events/typed-event-emitter.js";
import type { Unsubscribe } from "../src/ports/unsubscribe.js";
import type { ConnectionSupervisorSnapshot } from "../src/connection/connection-supervisor.js";
import type { LinkPTTClient } from "../src/client/linkptt-client.js";

class FakeFloorAuthorization implements AudioFloorAuthorization {
  canTransmit = false;
  currentLease:
    | {
        roomId: string;
        participantId: string;
        leaseId: string;
        expiresAt: string;
      }
    | undefined;
  private readonly events = new TypedEventEmitter<
    Pick<FloorControlEvents, "state">
  >();

  on(
    event: "state",
    listener: (snapshot: FloorControlSnapshot) => void,
  ): Unsubscribe {
    return this.events.on(event, listener);
  }

  update(canTransmit: boolean, roomId = "room-a"): void {
    this.canTransmit = canTransmit;
    this.currentLease = canTransmit
      ? {
          roomId,
          participantId: "participant-1",
          leaseId: "lease-1",
          expiresAt: "2030-01-01T00:00:30.000Z",
        }
      : undefined;
    this.events.emit("state", { status: canTransmit ? "granted" : "idle" });
  }
}

class FakeAudioTransport implements AudioTransport {
  readonly isAudioEnabled = true;
  readonly sent: OpusAudioFrame[] = [];
  readonly listeners = new Set<(frame: OpusAudioFrame) => void>();

  async sendAudio(frame: OpusAudioFrame): Promise<void> {
    this.sent.push({ ...frame, payload: frame.payload.slice() });
  }

  onAudio(listener: (frame: OpusAudioFrame) => void): Unsubscribe {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  receive(frame: OpusAudioFrame): void {
    for (const listener of [...this.listeners]) listener(frame);
  }
}

class FakeConnectionSource implements AudioConnectionSource {
  private readonly events = new TypedEventEmitter<{
    state: ConnectionSupervisorSnapshot;
  }>();
  private snapshot: ConnectionSupervisorSnapshot = {
    status: "idle",
    attempt: 0,
    retryInMs: 0,
  };

  get state(): ConnectionSupervisorSnapshot {
    return this.snapshot;
  }
  get currentClient(): LinkPTTClient | undefined {
    return this.snapshot.client;
  }
  on(
    event: "state",
    listener: (snapshot: ConnectionSupervisorSnapshot) => void,
  ): Unsubscribe {
    return this.events.on(event, listener);
  }

  connect(transport?: AudioTransport): void {
    const client = transport
      ? ({ audioTransport: transport } as unknown as LinkPTTClient)
      : undefined;
    this.snapshot = client
      ? { status: "connected", attempt: 1, retryInMs: 0, client }
      : { status: "reconnecting", attempt: 1, retryInMs: 1 };
    this.events.emit("state", this.snapshot);
  }
}

const frame: OpusAudioFrame = {
  roomId: "room-a",
  flags: 1,
  sequence: 10,
  timestamp: 4_800,
  payload: new Uint8Array([0xf8, 0xff, 0xfe]),
};

describe("AudioTransmissionService", () => {
  it("sends only when joined and the active floor lease matches the V2 room ID", async () => {
    const floor = new FakeFloorAuthorization();
    const transport = new FakeAudioTransport();
    const supervisor = new FakeConnectionSource();
    supervisor.connect(transport);
    const service = new AudioTransmissionService({
      supervisor,
      floorControl: floor,
      sessions: {
        getRoom: (roomId) =>
          roomId === "room-a"
            ? { roomId, desired: true, status: "joined" }
            : undefined,
      },
    });

    await expect(service.sendFrame(frame)).rejects.toBeInstanceOf(
      AudioTransmissionNotAuthorizedError,
    );
    expect(transport.sent).toHaveLength(0);

    floor.update(true);
    await service.sendFrame(frame);
    expect(transport.sent).toHaveLength(1);
    expect(transport.sent[0]?.roomId).toBe("room-a");

    service.dispose();
  });

  it("does not claim transmit capability when the active client has no audio adapter", async () => {
    const floor = new FakeFloorAuthorization();
    floor.update(true);
    const supervisor = new FakeConnectionSource();
    supervisor.connect();
    const service = new AudioTransmissionService({
      supervisor,
      floorControl: floor,
      sessions: {
        getRoom: (roomId) => ({ roomId, desired: true, status: "joined" }),
      },
    });

    expect(service.state.canTransmit).toBe(false);
    await expect(service.sendFrame(frame)).rejects.toBeInstanceOf(
      AudioTransportUnavailableError,
    );
    service.dispose();
  });

  it("rejects a frame that targets a different room from the active lease", async () => {
    const floor = new FakeFloorAuthorization();
    floor.update(true, "room-a");
    const transport = new FakeAudioTransport();
    const supervisor = new FakeConnectionSource();
    supervisor.connect(transport);
    const service = new AudioTransmissionService({
      supervisor,
      floorControl: floor,
      sessions: {
        getRoom: (roomId) => ({ roomId, desired: true, status: "joined" }),
      },
    });

    await expect(
      service.sendFrame({ ...frame, roomId: "room-b" }),
    ).rejects.toBeInstanceOf(AudioRoomMismatchError);
    expect(transport.sent).toHaveLength(0);
    service.dispose();
  });

  it("rejects sending when the target room is not joined", async () => {
    const floor = new FakeFloorAuthorization();
    floor.update(true);
    const transport = new FakeAudioTransport();
    const supervisor = new FakeConnectionSource();
    supervisor.connect(transport);
    const service = new AudioTransmissionService({
      supervisor,
      floorControl: floor,
      sessions: {
        getRoom: () => ({ roomId: "room-a", desired: true, status: "desired" }),
      },
    });

    await expect(service.sendFrame(frame)).rejects.toBeInstanceOf(
      AudioRoomNotJoinedError,
    );
    expect(transport.sent).toHaveLength(0);
    service.dispose();
  });

  it("switches the audio subscription when the supervisor replaces the client", () => {
    const floor = new FakeFloorAuthorization();
    const firstTransport = new FakeAudioTransport();
    const secondTransport = new FakeAudioTransport();
    const supervisor = new FakeConnectionSource();
    supervisor.connect(firstTransport);
    const service = new AudioTransmissionService({
      supervisor,
      floorControl: floor,
      sessions: {
        getRoom: (roomId) => ({ roomId, desired: true, status: "joined" }),
      },
    });
    const received: OpusAudioFrame[] = [];
    service.on("audio.frame.received", ({ frame: receivedFrame }) =>
      received.push(receivedFrame),
    );

    firstTransport.receive(frame);
    expect(received).toHaveLength(1);

    supervisor.connect(secondTransport);
    firstTransport.receive(frame);
    secondTransport.receive({ ...frame, sequence: 11 });

    expect(received).toHaveLength(2);
    expect(received[1]?.sequence).toBe(11);
    service.dispose();
  });

  it("does not queue audio and forwards received frames using defensive copies", async () => {
    const floor = new FakeFloorAuthorization();
    const transport = new FakeAudioTransport();
    const supervisor = new FakeConnectionSource();
    supervisor.connect(transport);
    const service = new AudioTransmissionService({
      supervisor,
      floorControl: floor,
      sessions: {
        getRoom: (roomId) => ({ roomId, desired: true, status: "joined" }),
      },
    });
    const received: OpusAudioFrame[] = [];
    service.on("audio.frame.received", ({ frame: receivedFrame }) =>
      received.push(receivedFrame),
    );

    transport.receive(frame);
    expect(received).toHaveLength(1);
    expect(received[0]?.payload).not.toBe(frame.payload);
    expect(received[0]?.payload).toEqual(frame.payload);

    floor.update(true);
    await service.sendFrame(frame);
    floor.update(false);
    expect(service.state.canTransmit).toBe(false);
    expect(transport.sent).toHaveLength(1);
    service.dispose();
  });
});
