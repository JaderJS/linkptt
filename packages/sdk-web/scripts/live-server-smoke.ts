import { LinkPTTClient } from "@linkptt/sdk";
import {
  createControlMessageCodec,
  WebSocketControlTransport,
} from "../src/index.js";
import {
  CURRENT_PROTOCOL_VERSION,
  decodeControlMessage,
  encodeControlMessage,
} from "@linkptt/protocol";

interface CreateRoomResponse {
  readonly id: string;
  readonly status: string;
}

interface RoomJoinedPayload {
  readonly room_id: string;
  readonly participant_id: string;
}

interface RoomLeftPayload {
  readonly room_id: string;
}

interface PTTGrantedPayload {
  readonly room_id: string;
  readonly participant_id: string;
  readonly lease_id: string;
  readonly expires_at: string;
}

interface PTTDeniedPayload {
  readonly room_id: string;
  readonly code: string;
  readonly message: string;
}

interface PTTReleasedPayload {
  readonly room_id: string;
  readonly participant_id: string;
  readonly lease_id: string;
}

interface PTTExpiredPayload {
  readonly room_id: string;
  readonly participant_id: string;
  readonly lease_id: string;
}

const apiBaseUrl = normalizeBaseUrl(process.env.LINKPTT_TEST_API_BASE_URL);
const websocketUrl = process.env.LINKPTT_TEST_WS_URL?.trim();

if (!apiBaseUrl || !websocketUrl) {
  console.error(
    [
      "Missing live integration configuration.",
      "Set LINKPTT_TEST_API_BASE_URL (for example http://127.0.0.1:8080)",
      "and LINKPTT_TEST_WS_URL (for example ws://127.0.0.1:8080/ws).",
    ].join("\n"),
  );
  process.exitCode = 2;
} else {
  await runSmokeTest(apiBaseUrl, websocketUrl).catch((error: unknown) => {
    console.error("LinkPTT Go server smoke test failed:", error);
    process.exitCode = 1;
  });
}

async function runSmokeTest(apiBase: string, endpoint: string): Promise<void> {
  const codec = createControlMessageCodec({
    protocolVersion: CURRENT_PROTOCOL_VERSION,
    encodeControlMessage,
    decodeControlMessage,
  });

  let roomId: string | undefined;
  let joined = false;
  let activeLeaseId: string | undefined;
  let client: LinkPTTClient | undefined;

  try {
    const createdRoom = await createRoom(apiBase);
    roomId = createdRoom.id;
    console.log(`Created room ${roomId}.`);

    const transport = new WebSocketControlTransport({ endpoint, codec });
    client = new LinkPTTClient({ transport, requestTimeoutMs: 10_000 });

    client.on("connection.state", ({ current }) => {
      console.log(`WebSocket connection: ${current}.`);
    });

    await client.connect();
    console.log("Connected to Go WebSocket gateway.");

    const joinResponse = await client.request<RoomJoinedPayload>(
      "room.join",
      { room_id: roomId },
      { expectedTypes: ["room.joined"] },
    );
    const participant = requirePayload(joinResponse.payload, "room.joined");
    assertEqual(participant.room_id, roomId, "joined room ID");
    assertNonEmpty(participant.participant_id, "participant_id");
    joined = true;
    console.log(`Joined room as participant ${participant.participant_id}.`);

    const floorResponse = await client.request<
      PTTGrantedPayload | PTTDeniedPayload
    >(
      "ptt.request",
      { room_id: roomId },
      { expectedTypes: ["ptt.granted", "ptt.denied"] },
    );

    if (floorResponse.type === "ptt.denied") {
      const denial = requirePayload(floorResponse.payload, "ptt.denied");
      throw new Error(`Server denied PTT (${denial.code}): ${denial.message}`);
    }

    const grant = requirePayload(
      floorResponse.payload as PTTGrantedPayload | undefined,
      "ptt.granted",
    );
    assertEqual(grant.room_id, roomId, "floor room ID");
    assertEqual(
      grant.participant_id,
      participant.participant_id,
      "floor participant ID",
    );
    assertNonEmpty(grant.lease_id, "lease_id");
    activeLeaseId = grant.lease_id;
    console.log(`Floor granted until ${grant.expires_at}.`);

    const releaseResponse = await client.request<
      PTTReleasedPayload | PTTExpiredPayload
    >(
      "ptt.release",
      { room_id: roomId, lease_id: activeLeaseId },
      { expectedTypes: ["ptt.released", "ptt.expired"] },
    );
    const release = requirePayload(
      releaseResponse.payload as
        | PTTReleasedPayload
        | PTTExpiredPayload
        | undefined,
      releaseResponse.type,
    );
    assertEqual(release.room_id, roomId, "released room ID");
    assertEqual(release.lease_id, activeLeaseId, "released lease ID");
    activeLeaseId = undefined;
    console.log(
      `Floor ${releaseResponse.type === "ptt.released" ? "released" : "expired"}.`,
    );

    const leaveResponse = await client.request<RoomLeftPayload>(
      "room.leave",
      { room_id: roomId },
      { expectedTypes: ["room.left"] },
    );
    const left = requirePayload(leaveResponse.payload, "room.left");
    assertEqual(left.room_id, roomId, "left room ID");
    joined = false;
    console.log("Left room.");

    console.log(
      "PASS: real Go server control flow (join → PTT request → release → leave).",
    );
  } finally {
    if (client && roomId && joined && client.connectionState === "connected") {
      try {
        if (activeLeaseId) {
          await client.request(
            "ptt.release",
            { room_id: roomId, lease_id: activeLeaseId },
            {
              expectedTypes: ["ptt.released", "ptt.expired"],
              timeoutMs: 5_000,
            },
          );
        }
        await client.request(
          "room.leave",
          { room_id: roomId },
          { expectedTypes: ["room.left"], timeoutMs: 5_000 },
        );
        joined = false;
      } catch (cleanupError) {
        console.error("Could not leave the test room cleanly:", cleanupError);
      }
    }

    await client?.disconnect().catch((error: unknown) => {
      console.error("Could not close the WebSocket cleanly:", error);
    });

    if (roomId) {
      await closeRoom(apiBase, roomId).catch((error: unknown) => {
        console.error(`Could not close test room ${roomId}:`, error);
      });
    }
  }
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

function normalizeBaseUrl(value: string | undefined): string | undefined {
  const trimmed = value?.trim();
  return trimmed ? trimmed.replace(/\/+$/, "") : undefined;
}

function requirePayload<T>(value: T | undefined, messageType: string): T {
  if (value === undefined || value === null) {
    throw new Error(`${messageType} response did not contain a payload.`);
  }
  return value;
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
