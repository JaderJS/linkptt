import type { OpusAudioFrame } from '../audio/audio-types.js';
import type { Unsubscribe } from './unsubscribe.js';

/** Platform port for LinkPTT binary Opus frames. */
export interface AudioTransport {
  /** Whether this client transport has a configured binary audio codec. */
  readonly isAudioEnabled: boolean;
  /** Sends one already encoded Opus frame. Implementations must not queue stale audio. */
  sendAudio(frame: OpusAudioFrame, signal?: AbortSignal): Promise<void>;
  /** Receives decoded protocol frames from the platform transport. */
  onAudio(listener: (frame: OpusAudioFrame) => void): Unsubscribe;
}
