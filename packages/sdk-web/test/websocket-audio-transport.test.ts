import { describe, expect, test } from "bun:test";
import type { ControlMessage, OpusAudioFrame } from "@linkptt/sdk";
import {
  createAudioFrameCodec,
  type AudioFrameCodec,
  type ControlMessageCodec,
  WebSocketAudioBackpressureError,
  WebSocketAudioCodecRequiredError,
  WebSocketControlTransport,
} from "../src/index.js";
import { fakeWebSocketFactory } from "./fake-websocket.js";

const controlCodec: ControlMessageCodec = {
  protocolVersion: 1,
  encode: (message) => JSON.stringify(message),
  decode: (text) => JSON.parse(text) as ControlMessage,
};

const opusFrame: OpusAudioFrame = {
  roomId: "room-1",
  flags: 1,
  sequence: 42,
  timestamp: 2_016,
  payload: new Uint8Array([0xf8, 0xff, 0xfe]),
};

function createFrameCodec(): AudioFrameCodec {
  return createAudioFrameCodec({
    encodeAudioFrame: (frame) =>
      new Uint8Array([
        frame.roomId.length,
        frame.flags & 0xff,
        frame.sequence & 0xff,
        frame.timestamp & 0xff,
        ...frame.payload,
      ]),
    decodeAudioFrame: (packet) => ({
      roomId: packet[0] === 0 ? "" : "room-1",
      flags: packet[1] ?? 0,
      sequence: packet[2] ?? 0,
      timestamp: packet[3] ?? 0,
      payload: packet.slice(4),
    }),
  });
}

function createTransport(
  overrides: Partial<
    ConstructorParameters<typeof WebSocketControlTransport>[0]
  > = {},
) {
  const fake = fakeWebSocketFactory();
  const transport = new WebSocketControlTransport({
    endpoint: "wss://linkptt.example/ws",
    codec: controlCodec,
    webSocketFactory: fake.factory,
    audioCodec: createFrameCodec(),
    ...overrides,
  });
  return { transport, ...fake };
}

describe("WebSocketControlTransport audio channel", () => {
  test("sends encoded Opus frames as binary WebSocket messages", async () => {
    const { transport, sockets } = createTransport();
    expect(transport.isAudioEnabled).toBe(true);
    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;

    await transport.sendAudio(opusFrame);

    const sent = sockets[0]?.sent[0];
    expect(sent).toBeInstanceOf(Uint8Array);
    expect(new Uint8Array(sent as Uint8Array)).toEqual(
      new Uint8Array([6, 1, 42, 224, 0xf8, 0xff, 0xfe]),
    );
  });

  test("decodes binary messages into audio frames and preserves the raw binary hook", async () => {
    const { transport, sockets } = createTransport();
    const received: OpusAudioFrame[] = [];
    const raw: Uint8Array[] = [];
    transport.onAudio((frame) => received.push(frame));
    transport.onBinary(({ data }) => raw.push(data));

    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    sockets[0]?.receive(
      new Uint8Array([6, 1, 42, 224, 0xf8, 0xff, 0xfe]).buffer,
    );
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(received).toHaveLength(1);
    expect(received[0]?.roomId).toBe("room-1");
    expect(received[0]?.payload).toEqual(new Uint8Array([0xf8, 0xff, 0xfe]));
    expect(raw).toHaveLength(1);
  });

  test("drops frames instead of queueing when bufferedAmount exceeds the limit", async () => {
    const { transport, sockets } = createTransport({
      maxAudioBufferedBytes: 16,
    });
    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    if (sockets[0]) sockets[0].bufferedAmount = 12;

    await expect(transport.sendAudio(opusFrame)).rejects.toBeInstanceOf(
      WebSocketAudioBackpressureError,
    );
    expect(sockets[0]?.sent).toHaveLength(0);
  });

  test("requires an audio codec before using typed audio methods", async () => {
    const fake = fakeWebSocketFactory();
    const transport = new WebSocketControlTransport({
      endpoint: "wss://linkptt.example/ws",
      codec: controlCodec,
      webSocketFactory: fake.factory,
    });
    const sockets = fake.sockets;
    expect(transport.isAudioEnabled).toBe(false);
    expect(() => transport.onAudio(() => undefined)).toThrow(
      WebSocketAudioCodecRequiredError,
    );
    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    await expect(transport.sendAudio(opusFrame)).rejects.toBeInstanceOf(
      WebSocketAudioCodecRequiredError,
    );
  });

  test("closes with protocol error when a binary frame cannot be decoded", async () => {
    const badCodec: AudioFrameCodec = {
      encode: () => new Uint8Array([1]),
      decode: () => {
        throw new Error("invalid audio frame");
      },
    };
    const { transport, sockets } = createTransport({ audioCodec: badCodec });
    const connecting = transport.connect();
    sockets[0]?.open();
    await connecting;
    sockets[0]?.receive(new Uint8Array([1]).buffer);
    await new Promise((resolve) => setTimeout(resolve, 0));
    expect(sockets[0]?.closeArgs?.code).toBe(1002);
  });
});
