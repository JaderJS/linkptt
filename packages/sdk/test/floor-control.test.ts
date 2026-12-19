import { afterEach, describe, expect, test } from "bun:test";
import { ConnectionSupervisor } from "../src/connection/connection-supervisor.js";
import { LinkPTTClient } from "../src/client/linkptt-client.js";
import {
  FloorControlService,
  FloorNotJoinedError,
  FloorRoomConflictError,
} from "../src/index.js";
import { SessionManager } from "../src/sessions/session-manager.js";
import { FakeControlTransport } from "./fake-control-transport.js";
import { FakeTimerScheduler } from "./fake-timer-scheduler.js";

const BASE_TIME = Date.parse("2026-12-10T18:00:00.000Z");

interface Harness {
  readonly scheduler: FakeTimerScheduler;
  readonly transports: FakeControlTransport[];
  readonly supervisor: ConnectionSupervisor;
  readonly sessions: SessionManager;
  readonly floor: FloorControlService;
  readonly running: Promise<void>;
}

const activeHarnesses: Harness[] = [];

afterEach(async () => {
  for (const harness of activeHarnesses.splice(0)) {
    await harness.supervisor.stop();
    await harness.floor.dispose();
    harness.sessions.dispose();
    await harness.running;
  }
});

async function createHarness(
  joinedRooms: readonly string[] = ["room-a"],
): Promise<Harness> {
  const scheduler = new FakeTimerScheduler();
  const transports: FakeControlTransport[] = [];
  const clock = { now: BASE_TIME };
  const supervisor = new ConnectionSupervisor({
    createClient: () => {
      const transport = new FakeControlTransport();
      transports.push(transport);
      return new LinkPTTClient({ transport, scheduler });
    },
    initialBackoffMs: 20,
    maxBackoffMs: 100,
    jitterRatio: 0,
    scheduler,
    now: () => clock.now,
    stableConnectionMs: 60_000,
  });
  const sessions = new SessionManager({ supervisor });
  const floor = new FloorControlService({
    supervisor,
    sessions,
    scheduler,
    now: () => clock.now,
    renewalLeadTimeMs: 10_000,
  });
  const running = supervisor.start();
  const harness: Harness = {
    scheduler,
    transports,
    supervisor,
    sessions,
    floor,
    running,
  };
  activeHarnesses.push(harness);

  await waitFor(
    () => supervisor.state.status === "connected" && transports.length === 1,
  );
  for (const roomId of joinedRooms) {
    const joining = sessions.joinRoom(roomId);
    await waitFor(() =>
      transports[0]!.sent.some(
        (message) =>
          message.type === "room.join" &&
          (message.payload as { room_id: string }).room_id === roomId,
      ),
    );
    const request = [...transports[0]!.sent]
      .reverse()
      .find(
        (message) =>
          message.type === "room.join" &&
          (message.payload as { room_id: string }).room_id === roomId,
      )!;
    transports[0]!.emitMessage({
      version: 1,
      type: "room.joined",
      request_id: request.request_id,
      payload: { room_id: roomId, participant_id: `participant-${roomId}` },
    });
    await joining;
  }
  return harness;
}

function lastRequest(transport: FakeControlTransport, type: string) {
  const message = [...transport.sent]
    .reverse()
    .find((candidate) => candidate.type === type);
  if (!message?.request_id) throw new Error(`No ${type} request was sent.`);
  return message;
}

function respond(
  transport: FakeControlTransport,
  request: ReturnType<typeof lastRequest>,
  type: string,
  payload: unknown,
): void {
  transport.emitMessage({
    version: 1,
    type,
    request_id: request.request_id,
    payload,
  });
}

function grantedPayload(
  roomId = "room-a",
  suffix = "1",
  expiresAt = new Date(BASE_TIME + 30_000).toISOString(),
) {
  return {
    room_id: roomId,
    participant_id: `participant-${roomId}`,
    lease_id: `lease-${suffix}`,
    expires_at: expiresAt,
  };
}

async function grantFloor(harness: Harness, roomId = "room-a") {
  const promise = harness.floor.requestFloor(roomId);
  await waitFor(() =>
    harness.transports[0]!.sent.some(
      (message) => message.type === "ptt.request",
    ),
  );
  const request = lastRequest(harness.transports[0]!, "ptt.request");
  respond(
    harness.transports[0]!,
    request,
    "ptt.granted",
    grantedPayload(roomId),
  );
  return promise;
}

async function waitFor(
  predicate: () => boolean,
  timeoutMs = 1_000,
): Promise<void> {
  const start = Date.now();
  while (!predicate()) {
    if (Date.now() - start > timeoutMs)
      throw new Error("Timed out waiting for test condition.");
    await new Promise((resolve) => setTimeout(resolve, 1));
  }
}

describe("FloorControlService", () => {
  test("requests the floor using the Go protocol and schedules renewal before expiry", async () => {
    const harness = await createHarness();
    const granted = await grantFloor(harness);

    expect(granted).toMatchObject({
      status: "granted",
      roomId: "room-a",
      participantId: "participant-room-a",
      leaseId: "lease-1",
    });
    expect(lastRequest(harness.transports[0]!, "ptt.request").payload).toEqual({
      room_id: "room-a",
    });
    expect(harness.scheduler.pending.map((task) => task.delayMs)).toContain(
      20_000,
    );
  });

  test("renews a lease and schedules the next renewal from the new expiry", async () => {
    const harness = await createHarness();
    await grantFloor(harness);

    expect(harness.scheduler.runNext()).toBe(20_000);
    await waitFor(() => harness.floor.state.status === "renewing");
    expect(harness.floor.canTransmit).toBe(true);
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.renew",
      ),
    );
    const renewal = lastRequest(harness.transports[0]!, "ptt.renew");
    expect(renewal.payload).toEqual({ room_id: "room-a", lease_id: "lease-1" });
    respond(
      harness.transports[0]!,
      renewal,
      "ptt.renewed",
      grantedPayload("room-a", "1", new Date(BASE_TIME + 60_000).toISOString()),
    );

    await waitFor(
      () =>
        harness.floor.state.status === "granted" &&
        harness.floor.state.expiresAt ===
          new Date(BASE_TIME + 60_000).toISOString(),
    );
    expect(harness.scheduler.pending.map((task) => task.delayMs)).toContain(
      50_000,
    );
  });

  test("releases the current lease and cancels the renewal timer", async () => {
    const harness = await createHarness();
    await grantFloor(harness);

    const releasing = harness.floor.releaseFloor("room-a");
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.release",
      ),
    );
    const request = lastRequest(harness.transports[0]!, "ptt.release");
    expect(harness.floor.canTransmit).toBe(false);
    expect(request.payload).toEqual({ room_id: "room-a", lease_id: "lease-1" });
    respond(harness.transports[0]!, request, "ptt.released", {
      room_id: "room-a",
      participant_id: "participant-room-a",
      lease_id: "lease-1",
    });
    await releasing;

    expect(harness.floor.state).toEqual({ status: "idle" });
    expect(harness.scheduler.pending).toHaveLength(0);
  });

  test("returns a denial without creating a lease", async () => {
    const harness = await createHarness();
    const requestPromise = harness.floor.requestFloor("room-a");
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.request",
      ),
    );
    const request = lastRequest(harness.transports[0]!, "ptt.request");
    respond(harness.transports[0]!, request, "ptt.denied", {
      room_id: "room-a",
      code: "busy",
      message: "Transmission floor is occupied",
    });

    const result = await requestPromise;
    expect(result).toMatchObject({
      status: "denied",
      denial: { code: "busy" },
    });
    expect(harness.floor.currentLease).toBeUndefined();
    expect(harness.scheduler.pending).toHaveLength(0);
  });

  test("latches release while a floor request is pending and never exposes a usable grant", async () => {
    const harness = await createHarness();
    const grantedEvents: unknown[] = [];
    harness.floor.on("floor.granted", (lease) => grantedEvents.push(lease));

    const requesting = harness.floor.requestFloor("room-a");
    const releasing = harness.floor.releaseFloor("room-a");
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.request",
      ),
    );
    const request = lastRequest(harness.transports[0]!, "ptt.request");
    respond(harness.transports[0]!, request, "ptt.granted", grantedPayload());
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.release",
      ),
    );
    const release = lastRequest(harness.transports[0]!, "ptt.release");
    respond(harness.transports[0]!, release, "ptt.released", {
      room_id: "room-a",
      participant_id: "participant-room-a",
      lease_id: "lease-1",
    });

    await Promise.all([requesting, releasing]);
    expect(grantedEvents).toHaveLength(0);
    expect(harness.floor.state).toEqual({ status: "idle" });
  });

  test("treats AbortSignal as a release intent instead of abandoning an in-flight grant", async () => {
    const harness = await createHarness();
    const controller = new AbortController();
    const requesting = harness.floor.requestFloor("room-a", {
      signal: controller.signal,
    });
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.request",
      ),
    );
    controller.abort(new Error("pointer released"));

    const request = lastRequest(harness.transports[0]!, "ptt.request");
    respond(harness.transports[0]!, request, "ptt.granted", grantedPayload());
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.release",
      ),
    );
    const release = lastRequest(harness.transports[0]!, "ptt.release");
    expect(harness.floor.canTransmit).toBe(false);
    respond(harness.transports[0]!, release, "ptt.released", {
      room_id: "room-a",
      participant_id: "participant-room-a",
      lease_id: "lease-1",
    });

    await requesting;
    await waitFor(() => harness.floor.state.status === "idle");
    expect(harness.floor.currentLease).toBeUndefined();
  });

  test("fails closed and rejects when the server does not confirm a release", async () => {
    const harness = await createHarness();
    await grantFloor(harness);

    const releasing = harness.floor.releaseFloor("room-a");
    await waitFor(() =>
      harness.transports[0]!.sent.some(
        (message) => message.type === "ptt.release",
      ),
    );
    const request = lastRequest(harness.transports[0]!, "ptt.release");
    respond(harness.transports[0]!, request, "error", {
      code: "lease_release_failed",
      message: "Release failed",
      retryable: false,
    });

    await expect(releasing).rejects.toBeInstanceOf(Error);
    expect(harness.floor.state.status).toBe("failed");
    expect(harness.floor.currentLease).toBeUndefined();
    expect(harness.floor.canTransmit).toBe(false);
  });

  test("requires a joined room and enforces one active floor per connection", async () => {
    const harness = await createHarness(["room-a", "room-b"]);
    await expect(
      harness.floor.requestFloor("missing-room"),
    ).rejects.toBeInstanceOf(FloorNotJoinedError);
    await grantFloor(harness, "room-a");
    await expect(harness.floor.requestFloor("room-b")).rejects.toBeInstanceOf(
      FloorRoomConflictError,
    );
  });

  test("clears the lease on transport loss and does not restore PTT after reconnect", async () => {
    const harness = await createHarness();
    await grantFloor(harness);
    harness.transports[0]!.emitClose({ code: 1006, reason: "network lost" });
    expect(harness.floor.canTransmit).toBe(false);
    await waitFor(() => harness.supervisor.state.status === "reconnecting");

    expect(harness.floor.state.status).toBe("lost");
    expect(harness.floor.currentLease).toBeUndefined();
    expect(harness.scheduler.runNext()).toBe(20);
    await waitFor(
      () =>
        harness.supervisor.state.status === "connected" &&
        harness.transports.length === 2,
    );
    await waitFor(() =>
      harness.transports[1]!.sent.some(
        (message) => message.type === "room.join",
      ),
    );
    const join = lastRequest(harness.transports[1]!, "room.join");
    respond(harness.transports[1]!, join, "room.joined", {
      room_id: "room-a",
      participant_id: "participant-new",
    });
    await waitFor(
      () =>
        harness.sessions.getRoom("room-a")?.participantId === "participant-new",
    );

    expect(
      harness.transports[1]!.sent.some((message) =>
        message.type.startsWith("ptt."),
      ),
    ).toBe(false);
    expect(harness.floor.state.status).toBe("idle");
  });

  test("forwards unsolicited floor events from other participants", async () => {
    const harness = await createHarness();
    const remote: string[] = [];
    harness.floor.on("floor.remote.granted", (lease) =>
      remote.push(`${lease.roomId}:${lease.participantId}`),
    );
    harness.transports[0]!.emitMessage({
      version: 1,
      type: "ptt.granted",
      payload: {
        room_id: "room-a",
        participant_id: "participant-other",
        lease_id: "remote-lease",
        expires_at: new Date(BASE_TIME + 30_000).toISOString(),
      },
    });
    expect(remote).toEqual(["room-a:participant-other"]);
  });
});
