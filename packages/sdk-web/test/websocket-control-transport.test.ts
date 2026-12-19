import { describe, expect, test } from "bun:test";
import type { ControlMessage } from "@linkptt/sdk";
import {
  createControlMessageCodec,
  type ControlMessageCodec,
} from "../src/contracts/control-message-codec.js";
import {
  InvalidWebSocketEndpointError,
  WebSocketConnectionError,
  WebSocketNotConnectedError,
  WebSocketControlTransport,
} from "../src/index.js";
import { fakeWebSocketFactory } from "./fake-websocket.js";

const codec: ControlMessageCodec = {
  protocolVersion: 1,
  encode: (message) => JSON.stringify(message),
  decode: (text) => JSON.parse(text) as ControlMessage,
};

function createTransport(
  overrides: Partial<
    ConstructorParameters<typeof WebSocketControlTransport>[0]
  > = {},
) {
  const fake = fakeWebSocketFactory();
  const transport = new WebSocketControlTransport({
    endpoint: "wss://linkptt.example/ws",
    codec,
    webSocketFactory: fake.factory,
    ...overrides,
  });
  return { transport, ...fake };
}

describe("WebSocketControlTransport", () => {
  test("adapts the shared protocol byte codec to WebSocket text messages", () => {
    const protocolCodec = createControlMessageCodec({
      protocolVersion: 1,
      encodeControlMessage: (message) =>
        new TextEncoder().encode(JSON.stringify(message)),
      decodeControlMessage: (data) =>
        JSON.parse(new TextDecoder().decode(data)) as ControlMessage,
    });
    const message: ControlMessage = {
      version: 1,
      type: "room.join",
      request_id: "r-1",
      payload: { room_id: "room-1" },
    };
    expect(protocolCodec.decode(protocolCodec.encode(message))).toEqual(
      message,
    );
  });
  test("validates endpoint and codec configuration", () => {
    expect(() =>
      createTransport({ endpoint: "https://example.com/ws" }),
    ).toThrow(InvalidWebSocketEndpointError);
    expect(() =>
      createTransport({ endpoint: "wss://user:pass@example.com/ws" }),
    ).toThrow(InvalidWebSocketEndpointError);
  });

  test("opens the socket and sends control messages as text frames", async () => {
    const { transport, sockets } = createTransport();
    const connecting = transport.connect();
    expect(sockets[0]?.binaryType).toBe("arraybuffer");
    sockets[0]?.open();
    await connecting;

    await transport.sendControl({
      version: 1,
      type: "room.join",
      request_id: "req-1",
      payload: { room_id: "room-1" },
    });

    expect(sockets[0]?.sent).toEqual([
      '{"version":1,"type":"room.join","request_id":"req-1","payload":{"room_id":"room-1"}}',
    ]);
    expect(transport.state).toBe("open");
  });

  test("decodes incoming text frames and exposes binary frames separately", async () => {
    const { transport, sockets } = createTransport();
    const messages: ControlMessage[] = [];
    const binary: Uint8Array[] = [];
    transport.onMessage((message) => messages.push(message));
    transport.onBinary((event) => binary.push(event.data));

    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    sockets[0]?.receive(
      '{"version":1,"type":"room.joined","request_id":"req-1","payload":{"room_id":"room-1","participant_id":"p-1"}}',
    );
    sockets[0]?.receive(new Uint8Array([1, 2, 3]).buffer);
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(messages).toHaveLength(1);
    expect(messages[0]?.type).toBe("room.joined");
    expect(binary[0]).toEqual(new Uint8Array([1, 2, 3]));
  });

  test("forwards close information exactly once", async () => {
    const { transport, sockets } = createTransport();
    const closes: unknown[] = [];
    transport.onClose((info) => closes.push(info));
    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    sockets[0]?.close(1006, "network lost");
    expect(closes).toEqual([
      { code: 1006, reason: "network lost", wasClean: false },
    ]);
    expect(transport.state).toBe("closed");
  });

  test("rejects a send while disconnected", async () => {
    const { transport } = createTransport();
    await expect(
      transport.sendControl({ version: 1, type: "room.join" }),
    ).rejects.toBeInstanceOf(WebSocketNotConnectedError);
  });

  test("rejects a connection attempt on socket error", async () => {
    const { transport, sockets } = createTransport();
    const connecting = transport.connect();
    sockets[0]?.fail("refused");
    await expect(connecting).rejects.toBeInstanceOf(WebSocketConnectionError);
  });

  test("rejects malformed inbound control messages and closes with protocol error", async () => {
    const { transport, sockets } = createTransport({
      codec: {
        protocolVersion: 1,
        encode: (message) => JSON.stringify(message),
        decode: () => {
          throw new Error("bad json");
        },
      },
    });
    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    sockets[0]?.receive("not-json");
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(sockets[0]?.closeArgs?.code).toBe(1002);
    expect(["closing", "closed"]).toContain(transport.state);
  });

  test("aborts an in-flight connection attempt", async () => {
    const { transport, sockets } = createTransport();
    const controller = new AbortController();
    const connecting = transport.connect(controller.signal);
    controller.abort(new Error("cancelled by test"));
    await expect(connecting).rejects.toThrow("cancelled by test");
    expect(sockets[0]?.closeArgs?.reason).toBe("connection aborted");
  });

  test("enforces the control message size limit", async () => {
    const { transport, sockets } = createTransport({
      maxControlMessageBytes: 8,
    });
    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    await expect(
      transport.sendControl({ version: 1, type: "room.join" }),
    ).rejects.toThrow("exceeds 8 bytes");
  });
});
