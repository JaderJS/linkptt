import { expect, test } from "bun:test";
import {
  ClientNotConnectedError,
  LinkPTTClient,
  RequestTimeoutError,
  UnexpectedResponseError,
} from "../src/index.js";
import { FakeControlTransport } from "./fake-control-transport.js";

function createClient() {
  const transport = new FakeControlTransport();
  let nextId = 0;
  const client = new LinkPTTClient({
    transport,
    requestIdFactory: () => `request-${++nextId}`,
    requestTimeoutMs: 100,
  });
  return { client, transport };
}

test("connects and emits connection state changes", async () => {
  const { client } = createClient();
  const states: string[] = [];
  client.on("connection.state", ({ current }) => states.push(current));

  await client.connect();

  expect(client.connectionState).toBe("connected");
  expect(states).toEqual(["connecting", "connected"]);

  await client.disconnect();
  expect(client.connectionState).toBe("disconnected");
});

test("correlates a response using request_id", async () => {
  const { client, transport } = createClient();
  await client.connect();

  const responsePromise = client.request<{ room_id: string }>(
    "room.join",
    { room_id: "room-1" },
    { expectedTypes: ["room.joined"] },
  );

  const sent = transport.sent[0];
  expect(sent.type).toBe("room.join");
  expect(sent.version).toBe(1);
  expect(sent.request_id).toBe("request-1");

  transport.emitMessage({
    version: 1,
    type: "room.joined",
    request_id: sent.request_id,
    payload: { room_id: "room-1", participant_id: "participant-1" },
  });

  const response = await responsePromise;
  expect(response.type).toBe("room.joined");
  expect(response.payload).toEqual({
    room_id: "room-1",
    participant_id: "participant-1",
  });
  expect(client.pendingRequestCount).toBe(0);
});

test("rejects requests when the response type does not match", async () => {
  const { client, transport } = createClient();
  await client.connect();

  const promise = client.request(
    "room.join",
    { room_id: "room-1" },
    {
      expectedTypes: ["room.joined"],
    },
  );
  const requestId = transport.sent[0].request_id;

  transport.emitMessage({
    version: 1,
    type: "room.left",
    request_id: requestId,
    payload: { room_id: "room-1" },
  });

  await expect(promise).rejects.toBeInstanceOf(UnexpectedResponseError);
});

test("times out a request and clears its pending entry", async () => {
  const { client } = createClient();
  await client.connect();

  const promise = client.request(
    "room.join",
    { room_id: "room-1" },
    {
      expectedTypes: ["room.joined"],
      timeoutMs: 5,
    },
  );

  await expect(promise).rejects.toBeInstanceOf(RequestTimeoutError);
  expect(client.pendingRequestCount).toBe(0);
});

test("rejects operations while disconnected", async () => {
  const { client } = createClient();

  await expect(
    client.request(
      "room.join",
      { room_id: "room-1" },
      { expectedTypes: ["room.joined"] },
    ),
  ).rejects.toBeInstanceOf(ClientNotConnectedError);
});

test("turns server error messages into RemoteError", async () => {
  const { client, transport } = createClient();
  await client.connect();

  const promise = client.request(
    "ptt.request",
    { room_id: "room-1" },
    {
      expectedTypes: ["ptt.granted", "ptt.denied"],
    },
  );

  transport.emitMessage({
    version: 1,
    type: "error",
    request_id: transport.sent[0].request_id,
    payload: {
      code: "ROOM_NOT_FOUND",
      message: "Room does not exist",
      retryable: false,
    },
  });

  await expect(promise).rejects.toMatchObject({
    code: "ROOM_NOT_FOUND",
    message: "Room does not exist",
    retryable: false,
  });
});
