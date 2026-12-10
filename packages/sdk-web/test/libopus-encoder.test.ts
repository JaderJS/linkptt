import { expect, test } from 'bun:test';
import { createLibOpusEncoder } from '../src/index.js';

test('creates a Go-compatible 48 kHz mono voice encoder and emits a raw Opus packet', async () => {
  const encoder = await createLibOpusEncoder({ dtx: false });
  try {
    expect(encoder.sampleRate).toBe(48_000);
    expect(encoder.channels).toBe(1);
    expect(encoder.frameSize).toBe(960);

    const pcm = new Float32Array(960);
    for (let index = 0; index < pcm.length; index += 1) {
      pcm[index] = Math.sin((2 * Math.PI * 440 * index) / 48_000) * 0.2;
    }
    const packet = encoder.encodeFrame(pcm);

    expect(packet).toBeInstanceOf(Uint8Array);
    expect(packet.byteLength).toBeGreaterThan(0);
    expect(packet.byteLength).toBeLessThanOrEqual(1_500);
  } finally {
    encoder.dispose();
  }
});

test('validates PCM frame lengths and rejects use after dispose', async () => {
  const encoder = await createLibOpusEncoder({ dtx: false });
  expect(() => encoder.encodeFrame(new Float32Array(120))).toThrow(RangeError);
  encoder.dispose();
  expect(() => encoder.encodeFrame(new Float32Array(960))).toThrow();
});
