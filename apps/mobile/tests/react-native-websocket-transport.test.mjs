
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
} from "bun:test";

import {
  CURRENT_PROTOCOL_VERSION,
  decodeAudioFrame,
  encodeAudioFrame,
  encodeControlMessage,
} from "@linkptt/protocol";

import {
  ReactNativeWebSocketTransport,
} from "@/lib/react-native-websocket-transport.ts";

class FakeWebSocket {
  static instances = [];

  readyState = 0;
  bufferedAmount = 0;
  binaryType = "blob";

  onopen = null;
  onmessage = null;
  onerror = null;
  onclose = null;

  sentMessages = [];
  closeInfo = null;

  constructor(endpoint, protocols) {
    this.endpoint = endpoint;
    this.protocols = protocols;

    FakeWebSocket.instances.push(this);
  }

  open() {
    this.readyState = 1;
    this.onopen?.({});
  }

  receive(data) {
    this.onmessage?.({ data });
  }

  send(data) {
    if (this.readyState !== 1) {
      throw new Error("Socket is not open.");
    }

    this.sentMessages.push(data);
  }

  close(code = 1000, reason = "") {
    if (this.readyState === 3) return;

    this.readyState = 3;

    this.closeInfo = {
      code,
      reason,
      wasClean: code === 1000,
    };

    this.onclose?.(this.closeInfo);
  }
}

let originalWebSocket;

beforeEach(() => {
  originalWebSocket = globalThis.WebSocket;

  FakeWebSocket.instances = [];

  globalThis.WebSocket = FakeWebSocket;
});

afterEach(() => {
  globalThis.WebSocket = originalWebSocket;
});

function createAudioFrame(roomId = "room-42") {
  return {
    roomId,
    flags: 1,
    sequence: 7,
    timestamp: 960,
    payload: new Uint8Array([0x01, 0x02, 0x03]),
  };
}

function createAudioPacket(frame) {
  const packet = encodeAudioFrame(frame);

  return packet.buffer.slice(
    packet.byteOffset,
    packet.byteOffset + packet.byteLength,
  );
}

async function connectTransport() {
  const transport = new ReactNativeWebSocketTransport({
    endpoint: "wss://linkptt.example/ws",
    protocols: "linkptt-ticket.test-ticket",
  });

  const connecting = transport.connect();

  const socket = FakeWebSocket.instances.at(-1);

  if (!socket) {
    throw new Error("Fake WebSocket was not created.");
  }

  socket.open();

  await connecting;

  return { transport, socket };
}

describe("ReactNativeWebSocketTransport", () => {
  it("configures binaryType as arraybuffer", async () => {
    const { socket } = await connectTransport();

    expect(socket.binaryType).toBe("arraybuffer");
  });

  it("continues receiving control messages as text", async () => {
    const { transport, socket } = await connectTransport();

    const received = [];

    transport.onMessage((message) => {
      received.push(message);
    });

    const message = {
      version: CURRENT_PROTOCOL_VERSION,
      type: "test.event",
      request_id: "request-1",
      payload: {
        ok: true,
      },
    };

    socket.receive(encodeControlMessage(message));

    expect(received).toEqual([message]);
  });

  it("receives binary Opus frames and preserves the room ID", async () => {
    const { transport, socket } = await connectTransport();

    const received = [];

    transport.onAudio((frame) => {
      received.push(frame);
    });

    const frame = createAudioFrame();

    socket.receive(createAudioPacket(frame));

    expect(received).toEqual([frame]);
  });

  it("accepts binary messages received as Uint8Array views", async () => {
    const { transport, socket } = await connectTransport();

    const received = [];

    transport.onAudio((frame) => {
      received.push(frame);
    });

    const frame = createAudioFrame();
    const packet = encodeAudioFrame(frame);

    socket.receive(packet);

    expect(received).toEqual([frame]);
  });

  it("marks legacy V1 frames without a room ID", async () => {
    const { transport, socket } = await connectTransport();

    const received = [];

    transport.onAudio((frame) => {
      received.push(frame);
    });

    const legacyFrame = {
      flags: 0,
      sequence: 1,
      timestamp: 0,
      payload: new Uint8Array([0x10, 0x20]),
    };

    const packet = encodeAudioFrame(legacyFrame);

    socket.receive(packet);

    expect(received).toHaveLength(1);
    expect(received[0].roomId).toBe("");
    expect(received[0].sequence).toBe(1);
    expect(received[0].payload).toEqual(legacyFrame.payload);
  });

  it("sends audio as a binary V2 frame", async () => {
    const { transport, socket } = await connectTransport();

    const frame = createAudioFrame();

    await transport.sendAudio(frame);

    expect(socket.sentMessages).toHaveLength(1);
    expect(socket.sentMessages[0]).toBeInstanceOf(Uint8Array);

    const decoded = decodeAudioFrame(socket.sentMessages[0]);

    expect(decoded).toEqual(frame);
  });

  it("rejects audio without a room ID", async () => {
    const { transport, socket } = await connectTransport();

    const frame = createAudioFrame("");

    await expect(
      transport.sendAudio(frame),
    ).rejects.toThrow("roomId válido");

    expect(socket.sentMessages).toHaveLength(0);
  });

  it("does not send an aborted audio frame", async () => {
    const { transport, socket } = await connectTransport();

    const controller = new AbortController();

    controller.abort(new Error("cancelled"));

    await expect(
      transport.sendAudio(
        createAudioFrame(),
        controller.signal,
      ),
    ).rejects.toThrow("cancelled");

    expect(socket.sentMessages).toHaveLength(0);
  });

  it("rejects audio when the WebSocket buffer is congested", async () => {
    const { transport, socket } = await connectTransport();

    socket.bufferedAmount = 16 * 1024 + 1;

    await expect(
      transport.sendAudio(createAudioFrame()),
    ).rejects.toThrow("congestionado");

    expect(socket.sentMessages).toHaveLength(0);
  });

  it("closes the connection when an invalid audio frame arrives", async () => {
    const { transport, socket } = await connectTransport();

    const closeEvents = [];

    transport.onClose((info) => {
      closeEvents.push(info);
    });

    socket.receive(new Uint8Array([0x01, 0x02, 0x03]).buffer);

    expect(socket.closeInfo?.code).toBe(4002);
    expect(socket.closeInfo?.reason).toBe("invalid audio frame");
    expect(closeEvents).toHaveLength(1);
  });

  it("closes the connection when an unsupported binary payload arrives", async () => {
    const { transport, socket } = await connectTransport();

    socket.receive({ unsupported: true });

    expect(socket.closeInfo?.code).toBe(4002);
    expect(socket.closeInfo?.reason).toBe(
      "unsupported binary message",
    );
  });

  it("removes audio listeners when unsubscribed", async () => {
    const { transport, socket } = await connectTransport();

    const received = [];

    const unsubscribe = transport.onAudio((frame) => {
      received.push(frame);
    });

    unsubscribe();

    socket.receive(
      createAudioPacket(createAudioFrame()),
    );

    expect(received).toHaveLength(0);
  });
});
