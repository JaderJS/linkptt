import { readFileSync } from "node:fs";
import { describe, expect, test } from "bun:test";
import {
  AUDIO_FLAG_TALKSPURT_START,
  ProtocolError,
  decodeAudioFrame,
  encodeAudioFrame,
} from "../src/index";

interface AudioFixture {
  hex: string;
  room_id: string;
  flags: number;
  sequence: number;
  timestamp: number;
  payload_hex: string;
}

interface CompatibilityFixture {
  audio_v1: AudioFixture;
  audio_v2: AudioFixture;
}

const fixture = JSON.parse(
  readFileSync(
    new URL(
      "../../../pkg/protocol/testdata/compatibility.json",
      import.meta.url,
    ),
    "utf8",
  ),
) as CompatibilityFixture;

function toHex(bytes: Uint8Array): string {
  return Array.from(bytes, (value) => value.toString(16).padStart(2, "0")).join(
    "",
  );
}

function fromHex(hex: string): Uint8Array {
  return Uint8Array.from(hex.match(/.{2}/g) ?? [], (byte) =>
    Number.parseInt(byte, 16),
  );
}

function assertFixture(frame: AudioFixture, includeRoomId: boolean): void {
  const payload = fromHex(frame.payload_hex);
  const packet = fromHex(frame.hex);
  const input = {
    ...(includeRoomId ? { roomId: frame.room_id } : {}),
    flags: frame.flags,
    sequence: frame.sequence,
    timestamp: frame.timestamp,
    payload,
  };

  expect(toHex(encodeAudioFrame(input))).toBe(frame.hex);
  expect(decodeAudioFrame(packet)).toEqual(input);
}

describe("audio frame codec", () => {
  const payload = new Uint8Array([0x01, 0x02, 0x03, 0x04]);

  test("matches the shared Go/TypeScript V1 fixture", () => {
    assertFixture(fixture.audio_v1, false);
  });

  test("matches the shared Go/TypeScript V2 fixture", () => {
    assertFixture(fixture.audio_v2, true);
  });

  test("rejects unsupported flags", () => {
    expect(() =>
      encodeAudioFrame({ flags: 4, sequence: 1, timestamp: 0, payload }),
    ).toThrow(ProtocolError);
  });

  test("rejects malformed binary data", () => {
    expect(() => decodeAudioFrame(new Uint8Array([0x00, 0x01]))).toThrow(
      ProtocolError,
    );
  });

  test("rejects invalid V2 room IDs", () => {
    expect(() =>
      encodeAudioFrame({
        roomId: " room-001",
        flags: 0,
        sequence: 0,
        timestamp: 0,
        payload,
      }),
    ).toThrow(ProtocolError);
  });

  test("uses the talkspurt flag bit defined by the Go protocol", () => {
    expect(AUDIO_FLAG_TALKSPURT_START).toBe(1);
  });
});
