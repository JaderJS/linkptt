/**
 * One Opus packet carried by the LinkPTT binary audio protocol.
 *
 * An empty roomId represents a legacy V1 packet, because V1 does not contain
 * a room identifier. Outbound transmission always requires a non-empty ID
 * and therefore uses protocol V2.
 */
export const OPUS_AUDIO_FLAG_TALKSPURT_START = 1 << 0;
export const OPUS_AUDIO_FLAG_TALKSPURT_END = 1 << 1;

export interface OpusAudioFrame {
  readonly roomId: string;
  readonly flags: number;
  readonly sequence: number;
  readonly timestamp: number;
  readonly payload: Uint8Array;
}

export interface AudioTransmissionSnapshot {
  readonly canTransmit: boolean;
  readonly roomId?: string;
  readonly leaseExpiresAt?: string;
  readonly disposed: boolean;
}

export interface AudioFrameReceivedEvent {
  readonly frame: OpusAudioFrame;
}

export interface AudioFrameSentEvent {
  readonly frame: OpusAudioFrame;
}

export interface AudioTransmissionErrorEvent {
  readonly direction: 'send';
  readonly roomId: string;
  readonly error: unknown;
}

export interface AudioTransmissionEvents {
  state: AudioTransmissionSnapshot;
  'audio.frame.received': AudioFrameReceivedEvent;
  'audio.frame.sent': AudioFrameSentEvent;
  'audio.error': AudioTransmissionErrorEvent;
}
