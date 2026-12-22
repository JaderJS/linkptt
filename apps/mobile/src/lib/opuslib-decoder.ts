import Opuslib from "opuslib";

import type {
  MobileOpusDecoder,
  MobileOpusDecoderFactory,
} from "@/lib/mobile-audio-player";

const SAMPLE_RATE = 48_000;
const CHANNELS = 1;

class OpuslibMobileDecoder implements MobileOpusDecoder {
  constructor(private readonly roomId: string) {}

  decodeFrame(payload: Uint8Array): Promise<Float32Array> {
    return Opuslib.decodeFrame(this.roomId, payload);
  }

  reset(): Promise<void> {
    return Opuslib.resetDecoder(this.roomId);
  }

  dispose(): Promise<void> {
    return Opuslib.destroyDecoder(this.roomId);
  }
}

export const opuslibDecoderFactory: MobileOpusDecoderFactory = {
  async create(roomId: string): Promise<MobileOpusDecoder> {
    await Opuslib.createDecoder(roomId, SAMPLE_RATE, CHANNELS);

    return new OpuslibMobileDecoder(roomId);
  },
};
