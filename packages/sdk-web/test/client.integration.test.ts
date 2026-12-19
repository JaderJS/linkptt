import { describe, expect, test } from "bun:test";
import { LinkPTTClient, type ControlMessage } from "@linkptt/sdk";
import { WebSocketControlTransport } from "../src/index.js";
import { fakeWebSocketFactory } from "./fake-websocket.js";

const codec = {
  protocolVersion: 1,
  encode: (message: ControlMessage) => JSON.stringify(message),
  decode: (text: string) => JSON.parse(text) as ControlMessage,
};

describe("SDK + WebSocket adapter integration", () => {
  test("correlates a Go-compatible room.join response over a WebSocket text frame", async () => {
    const fake = fakeWebSocketFactory();
    const transport = new WebSocketControlTransport({
      endpoint: "wss://linkptt.example/ws",
      codec,
      webSocketFactory: fake.factory,
    });
    const client = new LinkPTTClient({
      transport,
      requestIdFactory: () => "request-1",
    });

    const connecting = client.connect();
    fake.sockets[0]?.open();
    await connecting;

    const pending = client.request<{ room_id: string; participant_id: string }>(
      "room.join",
      { room_id: "room-1" },
      { expectedTypes: ["room.joined"] },
    );

    const sentControl = fake.sockets[0]?.sent[0];
    expect(
      JSON.parse(typeof sentControl === "string" ? sentControl : "{}"),
    ).toEqual({
      version: 1,
      type: "room.join",
      request_id: "request-1",
      payload: { room_id: "room-1" },
    });

    fake.sockets[0]?.receive(
      JSON.stringify({
        version: 1,
        type: "room.joined",
        request_id: "request-1",
        payload: { room_id: "room-1", participant_id: "participant-1" },
      }),
    );

    const response = await pending;
    expect(response.payload).toEqual({
      room_id: "room-1",
      participant_id: "participant-1",
    });
    await client.disconnect();
  });
});
