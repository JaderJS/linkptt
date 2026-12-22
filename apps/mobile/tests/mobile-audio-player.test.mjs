import { describe, expect, it } from "bun:test";

import { MobileAudioPlayer } from "../src/lib/mobile-audio-player.ts";

class FakeTransmission {
  listeners = new Set();

  on(_event, listener) {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  emit(frame) {
    for (const listener of this.listeners) {
      listener({ frame });
    }
  }
}

class FakeSessions {
  rooms = new Map();
  listeners = new Set();

  getRoom(roomId) {
    return this.rooms.get(roomId);
  }

  on(_event, listener) {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  setJoined(roomId) {
    const snapshot = {
      roomId,
      desired: true,
      status: "joined",
    };

    this.rooms.set(roomId, snapshot);

    for (const listener of this.listeners) {
      listener(snapshot);
    }
  }

  setLeft(roomId) {
    const snapshot = {
      roomId,
      desired: false,
      status: "desired",
    };

    this.rooms.set(roomId, snapshot);

    for (const listener of this.listeners) {
      listener(snapshot);
    }
  }
}

class FakeOutputStream {
  buffers = [];
  disposed = false;

  get queuedFrames() {
    return this.buffers.length;
  }

  enqueue(pcm) {
    this.buffers.push(pcm.slice());
  }

  dropOldest() {
    if (!this.buffers.length) return false;
    this.buffers.shift();
    return true;
  }

  clear() {
    this.buffers.length = 0;
  }

  pause() {}
  resume() {}

  dispose() {
    this.disposed = true;
    this.clear();
  }
}

class FakeOutput {
  streams = new Map();
  started = false;
  disposed = false;

  async start() {
    this.started = true;
  }

  createStream(roomId) {
    let stream = this.streams.get(roomId);

    if (!stream) {
      stream = new FakeOutputStream();
      this.streams.set(roomId, stream);
    }

    return stream;
  }

  async stop() {
    for (const stream of this.streams.values()) {
      stream.clear();
    }
  }

  async dispose() {
    this.disposed = true;

    for (const stream of this.streams.values()) {
      stream.dispose();
    }
  }
}

class FakeDecoderFactory {
  decoders = new Map();

  async create(roomId) {
    const decoder = {
      resetCount: 0,
      disposeCount: 0,

      async decodeFrame() {
        return new Float32Array(960).fill(
          roomId === "room-a" ? 0.1 : 0.2,
        );
      },

      reset() {
        decoder.resetCount++;
      },

      dispose() {
        decoder.disposeCount++;
      },
    };

    this.decoders.set(roomId, decoder);
    return decoder;
  }
}

function makeFrame(roomId, sequence, timestamp, flags = 0) {
  return {
    roomId,
    sequence,
    timestamp,
    flags,
    payload: new Uint8Array([1, 2, 3]),
  };
}

async function flush() {
  for (let index = 0; index < 20; index++) {
    await Promise.resolve();
  }
}

function createPlayer(options = {}) {
  const transmission = new FakeTransmission();
  const sessions = new FakeSessions();
  const decoderFactory = new FakeDecoderFactory();
  const output = new FakeOutput();

  const player = new MobileAudioPlayer({
    transmission,
    sessions,
    decoderFactory,
    output,
    prebufferFrames: 1,
    capacityFrames: 25,
    ...options,
  });

  return {
    player,
    transmission,
    sessions,
    decoderFactory,
    output,
  };
}

function createDeferred() {
  let resolve;

  const promise = new Promise((resolvePromise) => {
    resolve = resolvePromise;
  });

  return {
    promise,
    resolve,
  };
}

function createBlockedPlayer() {
  const transmission = new FakeTransmission();
  const sessions = new FakeSessions();
  const output = new FakeOutput();

  const decodeStarted = createDeferred();
  const finishDecode = createDeferred();

  const decoder = {
    resetCount: 0,
    disposeCount: 0,

    async decodeFrame() {
      // Informa ao teste que a decodificação começou.
      decodeStarted.resolve();

      // Mantém o decode pendente até o teste liberá-lo.
      return finishDecode.promise;
    },

    reset() {
      decoder.resetCount++;
    },

    dispose() {
      decoder.disposeCount++;
    },
  };

  const decoderFactory = {
    async create() {
      return decoder;
    },
  };

  const player = new MobileAudioPlayer({
    transmission,
    sessions,
    decoderFactory,
    output,
    prebufferFrames: 1,
    capacityFrames: 25,
  });

  return {
    player,
    transmission,
    sessions,
    output,
    decoder,
    decodeStarted,
    finishDecode,
  };
}

describe("MobileAudioPlayer", () => {
  it("mantém decoders independentes por sala", async () => {
    const {
      player,
      transmission,
      sessions,
      decoderFactory,
      output,
    } = createPlayer();

    sessions.setJoined("room-a");
    sessions.setJoined("room-b");

    await player.start();

    transmission.emit(
      makeFrame("room-a", 1, 0, 1),
    );

    transmission.emit(
      makeFrame("room-b", 1, 0, 1),
    );

    await flush();

    expect(decoderFactory.decoders.size).toBe(2);
    expect(output.streams.get("room-a").buffers[0][0]).toBeCloseTo(0.1,6);
    expect(output.streams.get("room-b").buffers[0][0]).toBeCloseTo(0.2,6);

    await player.dispose();
  });

  it("ignora salas não ingressadas e pacotes V1 sem roomId", async () => {
    const { player, transmission, sessions, output } =
      createPlayer();

    sessions.setJoined("room-a");

    await player.start();

    transmission.emit(makeFrame("", 1, 0, 0));
    transmission.emit(makeFrame("room-b", 1, 0, 0));

    await flush();

    expect(output.streams.size).toBe(0);
    expect(player.state.droppedFrames).toBe(1);

    await player.dispose();
  });

  it("descarta sequência duplicada e insere silêncio em lacunas", async () => {
    const { player, transmission, sessions, output } =
      createPlayer();

    sessions.setJoined("room-a");

    await player.start();

    transmission.emit(makeFrame("room-a", 1, 0, 1));
    await flush();

    transmission.emit(makeFrame("room-a", 1, 0, 0));
    transmission.emit(makeFrame("room-a", 3, 1920, 0));

    await flush();

    const buffers = output.streams.get("room-a").buffers;

    expect(player.state.droppedFrames).toBe(1);
    expect(buffers.length).toBe(3);
    expect(buffers[1][0]).toBe(0);
    expect(buffers[2][0]).toBeCloseTo(0.1,6);

    await player.dispose();
  });

  it("encerra os recursos de uma sala ao sair dela", async () => {
    const {
      player,
      transmission,
      sessions,
      decoderFactory,
      output,
    } = createPlayer();

    sessions.setJoined("room-a");

    await player.start();

    transmission.emit(makeFrame("room-a", 1, 0, 1));
    await flush();

    sessions.setLeft("room-a");
    await flush();

    expect(decoderFactory.decoders.get("room-a").disposeCount).toBe(1);
    expect(output.streams.get("room-a").disposed).toBe(true);
    expect(player.state.activeRooms).toBe(0);

    await player.dispose();
  });

  it("limpa os buffers quando a reprodução é parada", async () => {
    const { player, transmission, sessions, output } =
      createPlayer();

    sessions.setJoined("room-a");

    await player.start();

    transmission.emit(makeFrame("room-a", 1, 0, 1));
    await flush();

    await player.stop();

    expect(player.state.status).toBe("stopped");
    expect(player.state.bufferedFrames).toBe(0);
    expect(output.streams.get("room-a").buffers.length).toBe(0);

    await player.dispose();
  });
});

it("aguarda decodeFrame antes de resetar o decoder no stop", async () => {
  const {
    player,
    transmission,
    sessions,
    output,
    decoder,
    decodeStarted,
    finishDecode,
  } = createBlockedPlayer();

  sessions.setJoined("room-a");

  await player.start();

  transmission.emit(makeFrame("room-a", 1, 0, 1));

  await decodeStarted.promise;

  const stopping = player.stop();

  await flush();

  // O decoder ainda está ocupado.
  expect(decoder.resetCount).toBe(0);
  expect(decoder.disposeCount).toBe(0);

  finishDecode.resolve(new Float32Array(960).fill(0.3));

  await stopping;

  expect(decoder.resetCount).toBe(1);
  expect(player.state.status).toBe("stopped");

  // O PCM concluído depois do stop não pode ser reproduzido.
  expect(output.streams.size).toBe(0);

  await player.dispose();
});

it("aguarda decodeFrame antes de destruir uma sala", async () => {
  const {
    player,
    transmission,
    sessions,
    decoder,
    decodeStarted,
    finishDecode,
  } = createBlockedPlayer();

  sessions.setJoined("room-a");

  await player.start();

  transmission.emit(makeFrame("room-a", 1, 0, 1));

  await decodeStarted.promise;

  sessions.setLeft("room-a");

  await flush();

  // A sala foi invalidada, mas o decoder ainda está ocupado.
  expect(player.state.activeRooms).toBe(0);
  expect(decoder.disposeCount).toBe(0);

  finishDecode.resolve(new Float32Array(960).fill(0.3));

  await flush();

  expect(decoder.disposeCount).toBe(1);

  await player.dispose();
});

it("aguarda os decoders antes de destruir o player", async () => {
  const {
    player,
    transmission,
    sessions,
    output,
    decoder,
    decodeStarted,
    finishDecode,
  } = createBlockedPlayer();

  sessions.setJoined("room-a");

  await player.start();

  transmission.emit(makeFrame("room-a", 1, 0, 1));

  await decodeStarted.promise;

  const disposing = player.dispose();

  await flush();

  expect(decoder.disposeCount).toBe(0);
  expect(output.disposed).toBe(false);

  finishDecode.resolve(new Float32Array(960).fill(0.3));

  await disposing;

  expect(decoder.disposeCount).toBe(1);
  expect(output.disposed).toBe(true);
  expect(player.state.status).toBe("disposed");
});