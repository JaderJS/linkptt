import Opuslib from "opuslib";

import type { MobileOpusDecoderFactory } from "@/lib/mobile-audio-player";

const SAMPLE_RATE = 48_000;
const CHANNELS = 1;

export const opuslibDecoderFactory: MobileOpusDecoderFactory = {
  async create(roomId) {
    await Opuslib.createDecoder(roomId, SAMPLE_RATE, CHANNELS);

    let disposed = false;
    let disposePromise: Promise<void> | undefined;

    return {
      decodeFrame(payload) {
        if (disposed) {
          throw new Error(
            `O decoder da sala ${roomId} já foi encerrado.`,
          );
        }

        return Opuslib.decodeFrame(roomId, payload);
      },

      reset() {
        if (disposed) return;

        return Opuslib.resetDecoder(roomId);
      },

      dispose() {
        if (!disposePromise) {
          disposed = true;
          disposePromise = Opuslib.destroyDecoder(roomId);
        }

        return disposePromise;
      },
    };
  },
};
