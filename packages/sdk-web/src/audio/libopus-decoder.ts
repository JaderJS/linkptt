import type { ChannelCount, SampleRate } from "libopus-wasm";

const DEFAULT_SAMPLE_RATE = 48_000;
const DEFAULT_CHANNELS = 1;

type DecoderHandle = Awaited<
  ReturnType<typeof import("libopus-wasm").createDecoder>
>;

export interface LibOpusDecoderOptions {
  sampleRate?: SampleRate;
  channels?: ChannelCount;
}

export class LibOpusDecoder {
  private readonly sampleRate: SampleRate;
  private readonly channels: ChannelCount;

  private decoder: DecoderHandle;
  private disposed = false;

  private constructor(
    decoder: DecoderHandle,
    sampleRate: number,
    channels: number,
  ) {
    this.decoder = decoder;
    this.sampleRate = (sampleRate as SampleRate) ?? 48_000;
    this.channels = (channels as ChannelCount) ?? 1;
  }

  static async create(
    options: LibOpusDecoderOptions = {},
  ): Promise<LibOpusDecoder> {
    const sampleRate = options.sampleRate ?? DEFAULT_SAMPLE_RATE;
    const channels = options.channels ?? DEFAULT_CHANNELS;

    if (sampleRate !== DEFAULT_SAMPLE_RATE) {
      throw new RangeError("LinkPTT requires a 48 kHz Opus decoder.");
    }

    if (channels !== DEFAULT_CHANNELS) {
      throw new RangeError("LinkPTT currently requires mono Opus.");
    }

    const opus = await import("libopus-wasm");

    const decoder = await opus.createDecoder({
      sampleRate,
      channels,
    });

    return new LibOpusDecoder(decoder, sampleRate, channels);
  }

  decodeFrame(packet: Uint8Array): Float32Array {
    this.assertActive();

    if (!(packet instanceof Uint8Array) || packet.length === 0) {
      throw new TypeError("A non-empty Opus packet is required.");
    }

    return this.decoder.decodeFloat(packet.slice()).slice();
  }

  async reset(): Promise<void> {
    this.assertActive();

    const opus = await import("libopus-wasm");

    const replacement = await opus.createDecoder({
      sampleRate: this.sampleRate,
      channels: this.channels,
    });

    if (this.disposed) {
      replacement.free();
      throw new Error("The Opus decoder has been disposed.");
    }

    const previous = this.decoder;
    this.decoder = replacement;
    previous.free();
  }

  dispose(): void {
    if (this.disposed) return;

    this.disposed = true;
    this.decoder.free();
  }

  private assertActive(): void {
    if (this.disposed) {
      throw new Error("The Opus decoder has been disposed.");
    }
  }
}

export function createLibOpusDecoder(
  options?: LibOpusDecoderOptions,
): Promise<LibOpusDecoder> {
  return LibOpusDecoder.create(options);
}
