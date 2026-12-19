import {
  DEFAULT_AUDIO_FRAME_SIZE,
  DEFAULT_AUDIO_SAMPLE_RATE,
  DEFAULT_AUDIO_CHANNELS,
} from "./audio-format.js";

export const DEFAULT_OPUS_CHANNELS = DEFAULT_AUDIO_CHANNELS;
export const DEFAULT_OPUS_BITRATE = 32_000;
export const DEFAULT_OPUS_MAX_PACKET_BYTES = 1_500;

export interface PcmOpusEncoder {
  readonly sampleRate: number;
  readonly channels: number;
  readonly frameSize: number;
  encodeFrame(samples: Float32Array): Uint8Array;
  reset(): void | Promise<void>;
  dispose(): void;
}

export interface LibOpusEncoderOptions {
  readonly sampleRate?: number;
  readonly channels?: number;
  readonly frameSize?: number;
  readonly bitrate?: number;
  readonly complexity?: number;
  readonly dtx?: boolean;
  readonly maxPacketBytes?: number;
}

export class LibOpusEncoderDisposedError extends Error {
  readonly code = "OPUS_ENCODER_DISPOSED";

  constructor() {
    super("The Opus encoder has been disposed.");
    this.name = "LibOpusEncoderDisposedError";
  }
}

/**
 * Thin browser-safe adapter over libopus-wasm. Its defaults match the Go
 * terminal: 48 kHz, mono, 20 ms, VoIP application, 32 kbit/s and DTX.
 */
export class LibOpusEncoder implements PcmOpusEncoder {
  readonly sampleRate: number;
  readonly channels: number;
  readonly frameSize: number;

  private encoder: Awaited<
    ReturnType<typeof import("libopus-wasm").createEncoder>
  >;
  private readonly maxPacketBytes: number;
  private readonly options: Readonly<{
    sampleRate: 48_000;
    channels: 1;
    frameSize: number;
    bitrate: number;
    complexity: number;
    dtx: boolean;
  }>;
  private disposed = false;

  private constructor(
    encoder: Awaited<ReturnType<typeof import("libopus-wasm").createEncoder>>,
    maxPacketBytes: number,
    options: LibOpusEncoder["options"],
  ) {
    this.encoder = encoder;
    this.sampleRate = encoder.sampleRate;
    this.channels = encoder.channels;
    this.frameSize = encoder.frameSize;
    this.maxPacketBytes = maxPacketBytes;
    this.options = Object.freeze({ ...options });
  }

  static async create(
    options: LibOpusEncoderOptions = {},
  ): Promise<LibOpusEncoder> {
    const requestedSampleRate = options.sampleRate ?? DEFAULT_AUDIO_SAMPLE_RATE;
    const requestedChannels = options.channels ?? DEFAULT_OPUS_CHANNELS;
    const frameSize = options.frameSize ?? DEFAULT_AUDIO_FRAME_SIZE;
    const bitrate = options.bitrate ?? DEFAULT_OPUS_BITRATE;
    const complexity = options.complexity ?? 10;
    const dtx = options.dtx ?? true;
    const maxPacketBytes =
      options.maxPacketBytes ?? DEFAULT_OPUS_MAX_PACKET_BYTES;

    if (requestedSampleRate !== 48_000) {
      throw new RangeError(
        "LinkPTT browser audio currently requires a 48 kHz Opus encoder.",
      );
    }
    if (requestedChannels !== 1) {
      throw new RangeError(
        "LinkPTT browser audio currently requires mono Opus.",
      );
    }
    // Literal types satisfy libopus-wasm's SampleRate and ChannelCount unions.
    const sampleRate = 48_000 as const;
    const channels = 1 as const;
    if (frameSize !== 960) {
      throw new RangeError(
        "LinkPTT browser audio currently requires 20 ms (960 samples) frames.",
      );
    }
    if (!Number.isInteger(bitrate) || bitrate <= 0) {
      throw new RangeError("bitrate must be a positive integer.");
    }
    if (!Number.isInteger(complexity) || complexity < 0 || complexity > 10) {
      throw new RangeError("complexity must be an integer between 0 and 10.");
    }
    if (
      !Number.isInteger(maxPacketBytes) ||
      maxPacketBytes <= 0 ||
      maxPacketBytes > 0xffff
    ) {
      throw new RangeError(
        "maxPacketBytes must be an integer between 1 and 65535.",
      );
    }

    // Lazy loading keeps the WASM module out of control-only applications.
    const opus = await import("libopus-wasm");
    const encoder = await opus.createEncoder({
      sampleRate,
      channels,
      frameSize,
      application: opus.Application.Voip,
      bitrate,
      complexity,
      signal: opus.Signal.Voice,
      dtx,
    });

    if (
      encoder.sampleRate !== sampleRate ||
      encoder.channels !== channels ||
      encoder.frameSize !== frameSize
    ) {
      encoder.free();
      throw new Error(
        "libopus-wasm created an encoder with unexpected audio parameters.",
      );
    }

    return new LibOpusEncoder(encoder, maxPacketBytes, {
      sampleRate,
      channels,
      frameSize,
      bitrate,
      complexity,
      dtx,
    });
  }

  encodeFrame(samples: Float32Array): Uint8Array {
    this.assertActive();
    if (
      !(samples instanceof Float32Array) ||
      samples.length !== this.frameSize * this.channels
    ) {
      throw new RangeError(
        `Expected ${this.frameSize * this.channels} Float32 PCM samples, received ${samples?.length ?? "invalid input"}.`,
      );
    }

    const packet = this.encoder.encodeFloat(samples, {
      maxPacketBytes: this.maxPacketBytes,
    });
    if (!(packet instanceof Uint8Array)) {
      throw new TypeError("libopus-wasm returned an invalid Opus packet.");
    }
    // The WASM wrapper owns its output buffer; return an independently owned copy.
    return packet.slice();
  }

  /**
   * Starts a clean Opus stream. libopus-wasm handles are deliberately
   * recreated rather than calling reset(), which is not present in all
   * published OpusEncoderHandle type definitions.
   */
  async reset(): Promise<void> {
    this.assertActive();
    const opus = await import("libopus-wasm");
    const replacement = await opus.createEncoder({
      ...this.options,
      application: opus.Application.Voip,
      signal: opus.Signal.Voice,
    });

    if (
      replacement.sampleRate !== this.sampleRate ||
      replacement.channels !== this.channels ||
      replacement.frameSize !== this.frameSize
    ) {
      replacement.free();
      throw new Error(
        "libopus-wasm recreated an encoder with unexpected audio parameters.",
      );
    }

    if (this.disposed) {
      replacement.free();
      throw new LibOpusEncoderDisposedError();
    }

    const previous = this.encoder;
    this.encoder = replacement;
    previous.free();
  }

  dispose(): void {
    if (this.disposed) return;
    this.disposed = true;
    this.encoder.free();
  }

  private assertActive(): void {
    if (this.disposed) throw new LibOpusEncoderDisposedError();
  }
}

export function createLibOpusEncoder(
  options?: LibOpusEncoderOptions,
): Promise<LibOpusEncoder> {
  return LibOpusEncoder.create(options);
}
