import { expect, test } from "bun:test";
import {
  ClientNotConnectedError,
  ConnectionSupervisor,
  LinkPTTClient,
  SessionManager,
  InvalidRoomResponseError,
} from "../src/index.js";
import { FakeControlTransport } from "./fake-control-transport.js";
import { FakeTimerScheduler } from "./fake-timer-scheduler.js";

async function waitFor(
  predicate: () => boolean,
  timeoutMs = 500,
): Promise<void> {
  const startedAt = Date.now();
  while (!predicate()) {
    if (Date.now() - startedAt > timeoutMs) {
      throw new Error("Timed out waiting for expected session-manager state.");
    }
    await new Promise((resolve) => setTimeout(resolve, 0));
  }
}

function clientFor(transport: FakeControlTransport): LinkPTTClient {
  return new LinkPTTClient({ transport });
}

async function respond(
  transport: FakeControlTransport,
  requestType: string,
  responseType: string,
  payload: unknown,
): Promise<void> {
  await waitFor(() =>
    transport.sent.some((message) => message.type === requestType),
  );
  const request = [...transport.sent]
    .reverse()
    .find((message) => message.type === requestType);
  if (!request?.request_id)
    throw new Error(`No ${requestType} request was sent.`);
  transport.emitMessage({
    version: 1,
    type: responseType,
    request_id: request.request_id,
    payload,
  });
}

function supervisorFor(transport: FakeControlTransport): ConnectionSupervisor {
  return new ConnectionSupervisor({
    createClient: () => clientFor(transport),
    initialBackoffMs: 20,
    maxBackoffMs: 100,
    jitterRatio: 0,
  });
}

test("joins and leaves a room using the Go control contract", async () => {
  const transport = new FakeControlTransport();
  const supervisor = supervisorFor(transport);
  const sessions = new SessionManager({ supervisor });
  const running = supervisor.start();

  await waitFor(() => supervisor.state.status === "connected");

  const joinedEvents: string[] = [];
  sessions.on("room.joined", (room) =>
    joinedEvents.push(room.participantId ?? ""),
  );

  const joining = sessions.joinRoom(" room-a ");
  await waitFor(() =>
    transport.sent.some((message) => message.type === "room.join"),
  );
  expect(transport.sent.at(-1)?.type).toBe("room.join");
  await respond(transport, "room.join", "room.joined", {
    room_id: "room-a",
    participant_id: "participant-a",
  });

  const joined = await joining;
  expect(joined).toMatchObject({
    roomId: "room-a",
    desired: true,
    status: "joined",
    participantId: "participant-a",
  });
  expect(joinedEvents).toEqual(["participant-a"]);

  const leaving = sessions.leaveRoom("room-a");
  await waitFor(() =>
    transport.sent.some((message) => message.type === "room.leave"),
  );
  expect(transport.sent.at(-1)?.type).toBe("room.leave");
  await respond(transport, "room.leave", "room.left", { room_id: "room-a" });
  await leaving;

  expect(sessions.getRoom("room-a")).toBeUndefined();

  expect(joined.floor).toEqual({
    status: "unknown",
  });

  expect(joined.participants).toBeUndefined();

  sessions.dispose();
  await supervisor.stop();
  await running;
});

test("restores desired rooms with a new participant ID after reconnect", async () => {
  const scheduler = new FakeTimerScheduler();
  const transports: FakeControlTransport[] = [];
  const supervisor = new ConnectionSupervisor({
    createClient: () => {
      const transport = new FakeControlTransport();
      transports.push(transport);
      return clientFor(transport);
    },
    initialBackoffMs: 20,
    maxBackoffMs: 100,
    jitterRatio: 0,
    scheduler,
  });
  const sessions = new SessionManager({ supervisor });
  const restoreResults: string[][] = [];
  sessions.on("rooms.restore.completed", (result) => {
    restoreResults.push([...result.joinedRoomIds]);
  });

  const running = supervisor.start();
  await waitFor(
    () => supervisor.state.status === "connected" && transports.length === 1,
  );

  const joining = sessions.joinRoom("room-a");
  await respond(transports[0], "room.join", "room.joined", {
    room_id: "room-a",
    participant_id: "participant-old",
  });
  await joining;

  transports[0].emitClose({ code: 1006, reason: "network lost" });
  await waitFor(() => supervisor.state.status === "reconnecting");

  expect(sessions.getRoom("room-a")).toMatchObject({
    desired: true,
    status: "desired",
  });
  expect(sessions.getRoom("room-a")?.participantId).toBeUndefined();

  expect(scheduler.runNext()).toBe(20);
  await waitFor(
    () => supervisor.state.status === "connected" && transports.length === 2,
  );
  await waitFor(() =>
    transports[1].sent.some((message) => message.type === "room.join"),
  );

  await respond(transports[1], "room.join", "room.joined", {
    room_id: "room-a",
    participant_id: "participant-new",
  });

  await waitFor(
    () => sessions.getRoom("room-a")?.participantId === "participant-new",
  );
  expect(sessions.getRoom("room-a")).toMatchObject({
    desired: true,
    status: "joined",
    participantId: "participant-new",
  });
  expect(restoreResults).toContainEqual(["room-a"]);

  sessions.dispose();
  await supervisor.stop();
  await running;
});

test("forwards participant events for rooms managed by this session", async () => {
  const transport = new FakeControlTransport();
  const supervisor = supervisorFor(transport);
  const sessions = new SessionManager({ supervisor });
  const running = supervisor.start();

  await waitFor(() => supervisor.state.status === "connected");

  const joining = sessions.joinRoom("room-a");

  await respond(transport, "room.join", "room.joined", {
    room_id: "room-a",
    participant_id: "self",
    participants: [
      {
        participant_id: "self",
        display_name: "Minha Conta",
      },
    ],
    floor: null,
  });

  await joining;

  const joined: string[] = [];
  const joinedNames: string[] = [];
  const left: string[] = [];

  sessions.on("room.participant.joined", (event) => {
    joined.push(event.participantId);
    joinedNames.push(event.displayName ?? "");
  });

  sessions.on("room.participant.left", (event) => {
    left.push(event.participantId);
  });

  // Estado inicial recebido pelo snapshot.
  expect(sessions.getRoom("room-a")?.participants).toEqual(["self"]);

  expect(sessions.getRoom("room-a")?.participantDetails).toEqual([
    {
      participantId: "self",
      displayName: "Minha Conta",
    },
  ]);

  // Participante externo entrou.
  transport.emitMessage({
    version: 1,
    type: "room.participant_joined",
    payload: {
      room_id: "room-a",
      participant_id: "other",
      display_name: "Operador externo",
    },
  });

  // O estado e o evento devem refletir a entrada.
  expect(sessions.getRoom("room-a")?.participants).toEqual(["other", "self"]);

  expect(sessions.getRoom("room-a")?.participantDetails).toEqual([
    {
      participantId: "other",
      displayName: "Operador externo",
    },
    {
      participantId: "self",
      displayName: "Minha Conta",
    },
  ]);

  expect(joined).toEqual(["other"]);
  expect(joinedNames).toEqual(["Operador externo"]);
  // Participante externo saiu.
  transport.emitMessage({
    version: 1,
    type: "room.participant_left",
    payload: {
      room_id: "room-a",
      participant_id: "other",
    },
  });

  expect(sessions.getRoom("room-a")?.participants).toEqual(["self"]);

  // Evento de outra sala deve ser ignorado.
  transport.emitMessage({
    version: 1,
    type: "room.participant_joined",
    payload: {
      room_id: "different-room",
      participant_id: "ignored",
    },
  });

  // Evento da própria participação deve ser ignorado.
  transport.emitMessage({
    version: 1,
    type: "room.participant_joined",
    payload: {
      room_id: "room-a",
      participant_id: "self",
    },
  });

  // Payload inválido também deve ser ignorado.
  transport.emitMessage({
    version: 1,
    type: "room.participant_left",
    payload: {
      room_id: "room-a",
    },
  });

  expect(joined).toEqual(["other"]);
  expect(left).toEqual(["other"]);

  expect(sessions.getRoom("room-a")?.participants).toEqual(["self"]);

  expect(sessions.getRoom("room-a")?.participantDetails).toEqual([
    {
      participantId: "self",
      displayName: "Minha Conta",
    },
  ]);

  expect(left).toEqual(["other"]);

  sessions.dispose();
  await supervisor.stop();
  await running;
});

test("allows removing a desired room while disconnected without restoring it", async () => {
  const scheduler = new FakeTimerScheduler();
  const transports: FakeControlTransport[] = [];
  const supervisor = new ConnectionSupervisor({
    createClient: () => {
      const transport = new FakeControlTransport();
      transports.push(transport);
      return clientFor(transport);
    },
    initialBackoffMs: 20,
    maxBackoffMs: 100,
    jitterRatio: 0,
    scheduler,
  });
  const sessions = new SessionManager({ supervisor });
  const running = supervisor.start();
  await waitFor(
    () => supervisor.state.status === "connected" && transports.length === 1,
  );

  const joining = sessions.joinRoom("room-a");
  await respond(transports[0], "room.join", "room.joined", {
    room_id: "room-a",
    participant_id: "participant-a",
  });
  await joining;

  transports[0].emitClose({ code: 1006, reason: "network lost" });
  await waitFor(() => supervisor.state.status === "reconnecting");
  await sessions.leaveRoom("room-a");
  expect(sessions.getRoom("room-a")).toBeUndefined();

  scheduler.runNext();
  await waitFor(
    () => supervisor.state.status === "connected" && transports.length === 2,
  );
  await new Promise((resolve) => setTimeout(resolve, 0));
  expect(
    transports[1].sent.some((message) => message.type === "room.join"),
  ).toBe(false);

  sessions.dispose();
  await supervisor.stop();
  await running;
});

test("rejects a join while disconnected and validates room IDs", async () => {
  const supervisor = supervisorFor(new FakeControlTransport());
  const sessions = new SessionManager({ supervisor });

  await expect(sessions.joinRoom("room-a")).rejects.toBeInstanceOf(
    ClientNotConnectedError,
  );
  expect(sessions.getRooms()).toHaveLength(0);
  await expect(sessions.joinRoom("   ")).rejects.toBeInstanceOf(Error);

  sessions.dispose();
  await supervisor.stop();
});

test("aborts pending room operations when the session manager is disposed", async () => {
  const transport = new FakeControlTransport();
  const supervisor = supervisorFor(transport);
  const sessions = new SessionManager({ supervisor });
  const running = supervisor.start();
  await waitFor(() => supervisor.state.status === "connected");

  const joining = sessions.joinRoom("room-a");
  await waitFor(() =>
    transport.sent.some((message) => message.type === "room.join"),
  );
  const client = supervisor.currentClient;
  expect(client?.pendingRequestCount).toBe(1);

  sessions.dispose();
  await expect(joining).rejects.toBeInstanceOf(Error);
  expect(client?.pendingRequestCount).toBe(0);

  await supervisor.stop();
  await running;
});

test("captures participants and active floor from room.joined snapshot", async () => {
  const transport = new FakeControlTransport();
  const supervisor = supervisorFor(transport);
  const sessions = new SessionManager({ supervisor });
  const running = supervisor.start();

  await waitFor(() => supervisor.state.status === "connected");

  const joining = sessions.joinRoom("room-a");

  const expiresAt = "2026-12-11T14:30:00Z";

  await respond(transport, "room.join", "room.joined", {
    room_id: "room-a",
    participant_id: "self",
    participants: [
      {
        participant_id: "other",
        display_name: "Operador B",
      },
      {
        participant_id: "self",
        display_name: "Operador A",
      },
    ],
    floor: {
      participant_id: "other",
      lease_id: "lease-other",
      expires_at: expiresAt,
    },
  });

  const joined = await joining;

  expect(joined).toMatchObject({
    status: "joined",
    participantId: "self",
    participants: ["other", "self"],
    floor: {
      status: "held",
      participantId: "other",
      leaseId: "lease-other",
      expiresAt,
    },
  });

  expect(joined.participantDetails).toEqual([
    {
      participantId: "other",
      displayName: "Operador B",
    },
    {
      participantId: "self",
      displayName: "Operador A",
    },
  ]);

  expect(sessions.getRoom("room-a")).toEqual(joined);

  sessions.dispose();
  await supervisor.stop();
  await running;
});

test("rejects incomplete room.joined snapshots", async () => {
  const transport = new FakeControlTransport();
  const supervisor = supervisorFor(transport);
  const sessions = new SessionManager({ supervisor });
  const running = supervisor.start();

  await waitFor(() => supervisor.state.status === "connected");

  const joining = sessions.joinRoom("room-a");

  await respond(transport, "room.join", "room.joined", {
    room_id: "room-a",
    participant_id: "self",
    participants: [{ participant_id: "self" }],
    // floor ausente: snapshot incompleto.
  });

  await expect(joining).rejects.toBeInstanceOf(InvalidRoomResponseError);

  expect(sessions.getRoom("room-a")).toMatchObject({
    status: "failed",
    floor: {
      status: "unknown",
    },
  });

  sessions.dispose();
  await supervisor.stop();
  await running;
});
