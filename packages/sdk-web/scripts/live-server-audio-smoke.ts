import {
  AudioTransmissionService,
  ConnectionSupervisor,
  FloorControlService,
  LinkPTTClient,
  SessionManager,
  OPUS_AUDIO_FLAG_TALKSPURT_START,
  type OpusAudioFrame,
} from "@linkptt/sdk";
import {
  createAudioFrameCodec,
  createControlMessageCodec,
  WebSocketControlTransport,
} from "../src/index.js";
import {
  CURRENT_PROTOCOL_VERSION,
  decodeAudioFrame,
  decodeControlMessage,
  encodeAudioFrame,
  encodeControlMessage,
} from "@linkptt/protocol";

interface CreateRoomResponse {
  readonly id: string;
  readonly status: string;
}

interface RecordingSummary {
  readonly id: string;
  readonly participant_id: string;
  readonly status: string;
  readonly audio_samples: number;
  readonly file_size_bytes: number;
}

interface RecordingListResponse {
  readonly recordings: readonly RecordingSummary[];
  readonly total: number;
}

interface LiveClient {
  readonly supervisor: ConnectionSupervisor;
  readonly sessions: SessionManager;
  readonly floor: FloorControlService;
  readonly audio: AudioTransmissionService;
  running: Promise<void>;
}

const apiBaseUrl = normalizeBaseUrl(process.env.LINKPTT_TEST_API_BASE_URL);
const websocketUrl = process.env.LINKPTT_TEST_WS_URL?.trim();

if (!apiBaseUrl || !websocketUrl) {
  console.error(
    [
      "Missing live audio integration configuration.",
      "Set LINKPTT_TEST_API_BASE_URL (for example http://127.0.0.1:8080)",
      "and LINKPTT_TEST_WS_URL (for example ws://127.0.0.1:8080/ws).",
    ].join("\n"),
  );
  process.exitCode = 2;
} else {
  await runAudioSmokeTest(apiBaseUrl, websocketUrl).catch((error: unknown) => {
    console.error("LinkPTT Go server audio smoke test failed:", error);
    process.exitCode = 1;
  });
}

async function runAudioSmokeTest(
  apiBase: string,
  endpoint: string,
): Promise<void> {
  const controlCodec = createControlMessageCodec({
    protocolVersion: CURRENT_PROTOCOL_VERSION,
    encodeControlMessage,
    decodeControlMessage,
  });
  const audioCodec = createAudioFrameCodec({
    encodeAudioFrame,
    decodeAudioFrame,
  });

  let roomId: string | undefined;
  let sender: LiveClient | undefined;
  let receiver: LiveClient | undefined;
  let senderJoined = false;
  let receiverJoined = false;
  let floorGranted = false;

  try {
    const room = await createRoom(apiBase);
    roomId = room.id;
    console.log(`Created audio test room ${roomId}.`);

    sender = createLiveClient(endpoint, controlCodec, audioCodec);
    receiver = createLiveClient(endpoint, controlCodec, audioCodec);

    startClient(sender, "sender");
    startClient(receiver, "receiver");

    await Promise.all([
      waitUntilConnected(sender.supervisor, "sender"),
      waitUntilConnected(receiver.supervisor, "receiver"),
    ]);
    console.log("Both WebSocket clients connected to the Go gateway.");

    const [senderRoom, receiverRoom] = await Promise.all([
      sender.sessions.joinRoom(roomId),
      receiver.sessions.joinRoom(roomId),
    ]);
    senderJoined = true;
    receiverJoined = true;

    assertNonEmpty(senderRoom.participantId, "sender participant_id");
    assertNonEmpty(receiverRoom.participantId, "receiver participant_id");
    if (senderRoom.participantId === receiverRoom.participantId) {
      throw new Error(
        "The server returned the same participant ID to two separate sessions.",
      );
    }
    console.log(
      "Both clients joined the same room with distinct participant IDs.",
    );

    await sender.floor.requestFloor(roomId);
    floorGranted = true;
    console.log("Sender received the floor grant.");

    const frame = createOpusFixtureFrame(roomId);
    const frameWait = waitForAudioFrame(receiver.audio, roomId, 8_000);
    try {
      await sender.audio.sendFrame(frame);
      console.log(
        `Sent Opus V2 frame (${frame.payload.byteLength} payload bytes).`,
      );
    } catch (error) {
      frameWait.cancel();
      await frameWait.promise.catch(() => undefined);
      throw error;
    }

    const received = await frameWait.promise;
    assertEqual(received.roomId, roomId, "received room ID");
    assertEqual(received.flags, frame.flags, "received flags");
    assertEqual(received.sequence, frame.sequence, "received sequence");
    assertEqual(received.timestamp, frame.timestamp, "received timestamp");
    assertBytesEqual(received.payload, frame.payload, "received Opus payload");
    console.log("Receiver got the same V2 frame and Opus payload.");

    await sender.floor.releaseFloor(roomId);
    floorGranted = false;
    console.log("Sender released the floor.");

    await verifyCompletedRecording(apiBase, roomId, senderRoom.participantId);

    await Promise.all([
      sender.sessions.leaveRoom(roomId),
      receiver.sessions.leaveRoom(roomId),
    ]);
    senderJoined = false;
    receiverJoined = false;
    console.log("Both clients left the room.");

    console.log(
      "PASS: Go server audio round-trip and completed Ogg Opus recording.",
    );
  } finally {
    if (sender && roomId && floorGranted) {
      await sender.floor.releaseFloor(roomId).catch((error: unknown) => {
        console.error(
          "Could not release the sender floor during cleanup:",
          error,
        );
      });
    }

    if (sender && roomId && senderJoined) {
      await sender.sessions.leaveRoom(roomId).catch((error: unknown) => {
        console.error("Could not make sender leave during cleanup:", error);
      });
    }
    if (receiver && roomId && receiverJoined) {
      await receiver.sessions.leaveRoom(roomId).catch((error: unknown) => {
        console.error("Could not make receiver leave during cleanup:", error);
      });
    }

    await Promise.all([
      sender ? stopClient(sender) : Promise.resolve(),
      receiver ? stopClient(receiver) : Promise.resolve(),
    ]);

    if (roomId) {
      await closeRoom(apiBase, roomId).catch((error: unknown) => {
        console.error(`Could not close audio test room ${roomId}:`, error);
      });
    }
  }
}

function createLiveClient(
  endpoint: string,
  controlCodec: ReturnType<typeof createControlMessageCodec>,
  audioCodec: ReturnType<typeof createAudioFrameCodec>,
): LiveClient {
  const supervisor = new ConnectionSupervisor({
    createClient: () =>
      new LinkPTTClient({
        transport: new WebSocketControlTransport({
          endpoint,
          codec: controlCodec,
          audioCodec,
        }),
        requestTimeoutMs: 10_000,
      }),
    initialBackoffMs: 250,
    maxBackoffMs: 2_000,
    jitterRatio: 0.1,
  });
  const sessions = new SessionManager({ supervisor });
  const floor = new FloorControlService({
    supervisor,
    sessions,
    renewalLeadTimeMs: 10_000,
  });
  const audio = new AudioTransmissionService({
    supervisor,
    floorControl: floor,
    sessions,
  });

  return {
    supervisor,
    sessions,
    floor,
    audio,
    running: Promise.resolve(),
  };
}

function startClient(client: LiveClient, label: string): void {
  client.supervisor.on("state", (snapshot) => {
    if (snapshot.status === "connected") {
      console.log(`${label} WebSocket connected.`);
    } else if (snapshot.status === "reconnecting") {
      console.log(`${label} reconnecting (attempt ${snapshot.attempt}).`);
    }
  });
  const running = client.supervisor.start();
  client.running = running;
  void running.catch((error: unknown) => {
    console.error(
      `${label} connection supervisor stopped with an error:`,
      error,
    );
  });
}

async function waitUntilConnected(
  supervisor: ConnectionSupervisor,
  label: string,
  timeoutMs = 10_000,
): Promise<void> {
  if (supervisor.currentClient) return;

  await new Promise<void>((resolve, reject) => {
    const timeout = setTimeout(() => {
      unsubscribe();
      reject(new Error(`${label} did not connect within ${timeoutMs} ms.`));
    }, timeoutMs);
    const unsubscribe = supervisor.on("state", (snapshot) => {
      if (snapshot.status !== "connected") return;
      clearTimeout(timeout);
      unsubscribe();
      resolve();
    });
  });
}

function waitForAudioFrame(
  audio: AudioTransmissionService,
  roomId: string,
  timeoutMs: number,
): { readonly promise: Promise<OpusAudioFrame>; cancel(): void } {
  let cancelWait = () => {};
  const promise = new Promise<OpusAudioFrame>((resolve, reject) => {
    let settled = false;
    let unsubscribe: () => void = () => {};
    const cleanup = () => {
      clearTimeout(timeout);
      unsubscribe();
    };
    const timeout = setTimeout(() => {
      if (settled) return;
      settled = true;
      cleanup();
      reject(
        new Error(
          `No audio frame for room ${roomId} arrived within ${timeoutMs} ms.`,
        ),
      );
    }, timeoutMs);
    unsubscribe = audio.on("audio.frame.received", ({ frame }) => {
      if (settled || frame.roomId !== roomId) return;
      settled = true;
      cleanup();
      resolve(frame);
    });
    cancelWait = () => {
      if (settled) return;
      settled = true;
      cleanup();
      reject(new Error("Audio frame wait cancelled because sending failed."));
    };
  });

  return { promise, cancel: () => cancelWait() };
}

function createOpusFixtureFrame(roomId: string): OpusAudioFrame {
  // A real 20 ms, 48 kHz, mono Opus packet generated with libopus.
  // It is valid input for the Go server's recording decoder as well as the audio hub.
  const payloadHex =
    "f8b4efb3dfaf8b4c3194b77d53f796ac92665b5fdc0e0c2ee447a35856c737f" +
    "971b5e6cbfcb356a3d8bfd5e21efd160ba6d96f40fb0cd9fc933474ecf66fc" +
    "969d01a0c871cc7fc74feaf37a8223cafe247b5dbc772502ad033df349e0cd" +
    "ed94971789b6aca7532a7f7a0ccced10e7d110e7d13f2af548956715f57244" +
    "a616fc9ef583c0f31578b19f149dfa6a3316955d2b4a74895396b8524eb90e" +
    "7bea61cb1842535102e486d50f4722f06fecfb161fc8b0690f11468ec47eda" +
    "e370b7a2a0c1b464832002d496d";
  const payload = hexToBytes(payloadHex);

  return Object.freeze({
    roomId,
    flags: OPUS_AUDIO_FLAG_TALKSPURT_START,
    sequence: 1,
    timestamp: 0,
    payload,
  });
}

function hexToBytes(value: string): Uint8Array {
  if (
    value.length === 0 ||
    value.length % 2 !== 0 ||
    !/^[0-9a-f]+$/i.test(value)
  ) {
    throw new Error("The embedded Opus fixture is malformed.");
  }
  const bytes = new Uint8Array(value.length / 2);
  for (let index = 0; index < bytes.length; index += 1) {
    bytes[index] = Number.parseInt(value.slice(index * 2, index * 2 + 2), 16);
  }
  return bytes;
}

async function verifyCompletedRecording(
  apiBase: string,
  roomId: string,
  participantId: string,
): Promise<void> {
  const listResponse = await fetch(
    `${apiBase}/api/v1/rooms/${encodeURIComponent(roomId)}/recordings?limit=100`,
  );
  if (!listResponse.ok) {
    throw new Error(
      `GET room recordings returned ${listResponse.status}: ${await listResponse.text()}`,
    );
  }

  const result = (await listResponse.json()) as Partial<RecordingListResponse>;
  const recording = result.recordings?.find(
    (item) => item.participant_id === participantId,
  );
  if (!recording) {
    throw new Error(
      "The Go server did not create a recording for the sender participant.",
    );
  }
  if (recording.status !== "completed") {
    throw new Error(
      `Expected recording status "completed", received "${recording.status}".`,
    );
  }
  if (
    !Number.isFinite(recording.audio_samples) ||
    recording.audio_samples <= 0
  ) {
    throw new Error(
      `Recording has no decoded audio samples: ${recording.audio_samples}.`,
    );
  }
  if (
    !Number.isFinite(recording.file_size_bytes) ||
    recording.file_size_bytes <= 0
  ) {
    throw new Error(
      `Recording has an invalid file size: ${recording.file_size_bytes}.`,
    );
  }

  const audioResponse = await fetch(
    `${apiBase}/api/v1/recordings/${encodeURIComponent(recording.id)}/audio`,
  );
  if (!audioResponse.ok) {
    throw new Error(
      `GET recording audio returned ${audioResponse.status}: ${await audioResponse.text()}`,
    );
  }
  const bytes = new Uint8Array(await audioResponse.arrayBuffer());
  if (
    bytes.byteLength < 4 ||
    String.fromCharCode(...bytes.slice(0, 4)) !== "OggS"
  ) {
    throw new Error("The finalized recording is not a valid Ogg container.");
  }

  console.log(
    `Server finalized recording ${recording.id} (${recording.audio_samples} samples, ${recording.file_size_bytes} bytes).`,
  );
}

async function createRoom(apiBase: string): Promise<CreateRoomResponse> {
  const response = await fetch(`${apiBase}/api/v1/rooms`, { method: "POST" });
  if (response.status !== 201) {
    throw new Error(
      `POST /api/v1/rooms returned ${response.status}: ${await response.text()}`,
    );
  }
  const payload = (await response.json()) as Partial<CreateRoomResponse>;
  if (typeof payload.id !== "string" || payload.id.length === 0) {
    throw new Error("POST /api/v1/rooms did not return a room ID.");
  }
  return { id: payload.id, status: payload.status ?? "unknown" };
}

async function closeRoom(apiBase: string, roomId: string): Promise<void> {
  const response = await fetch(
    `${apiBase}/api/v1/rooms/${encodeURIComponent(roomId)}`,
    {
      method: "DELETE",
    },
  );
  if (response.status !== 204 && response.status !== 404) {
    throw new Error(
      `DELETE room returned ${response.status}: ${await response.text()}`,
    );
  }
}

async function stopClient(client: LiveClient): Promise<void> {
  client.audio.dispose();
  await client.floor.dispose().catch((error: unknown) => {
    console.error("Could not dispose floor control cleanly:", error);
  });
  client.sessions.dispose();
  await client.supervisor.stop();
  await client.running.catch(() => undefined);
}

function normalizeBaseUrl(value: string | undefined): string | undefined {
  const trimmed = value?.trim();
  return trimmed ? trimmed.replace(/\/+$/, "") : undefined;
}

function assertEqual(actual: unknown, expected: unknown, label: string): void {
  if (actual !== expected) {
    throw new Error(
      `${label}: expected ${String(expected)}, received ${String(actual)}.`,
    );
  }
}

function assertNonEmpty(
  value: unknown,
  label: string,
): asserts value is string {
  if (typeof value !== "string" || value.trim().length === 0) {
    throw new Error(`${label} must be a non-empty string.`);
  }
}

function assertBytesEqual(
  actual: Uint8Array,
  expected: Uint8Array,
  label: string,
): void {
  if (actual.byteLength !== expected.byteLength) {
    throw new Error(
      `${label}: expected ${expected.byteLength} bytes, received ${actual.byteLength}.`,
    );
  }
  for (let index = 0; index < expected.byteLength; index += 1) {
    if (actual[index] !== expected[index]) {
      throw new Error(`${label}: mismatch at byte ${index}.`);
    }
  }
}
