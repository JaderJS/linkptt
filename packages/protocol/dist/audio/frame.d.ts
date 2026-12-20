export declare const AUDIO_HEADER_SIZE = 18;
export declare const AUDIO_V2_HEADER_SIZE = 19;
export declare const MAX_AUDIO_PAYLOAD_SIZE = 65535;
export declare const MAX_AUDIO_ROOM_ID_LENGTH = 128;
export declare const MAX_AUDIO_MESSAGE_SIZE: number;
export declare const AUDIO_PROTOCOL_VERSION_V1: 1;
export declare const AUDIO_PROTOCOL_VERSION_V2: 2;
export declare const AUDIO_FLAG_TALKSPURT_START: number;
export declare const AUDIO_FLAG_TALKSPURT_END: number;
export declare const SUPPORTED_AUDIO_FLAGS: number;
export interface AudioFrame {
    /**
     * Empty/omitted selects the legacy V1 format. A non-empty ID selects V2.
     */
    roomId?: string;
    flags: number;
    sequence: number;
    timestamp: number;
    payload: Uint8Array;
}
/** Encodes an Opus frame using the LinkPTT binary V1 or V2 envelope. */
export declare function encodeAudioFrame(frame: AudioFrame): Uint8Array;
/** Decodes LinkPTT audio V1/V2 envelopes. The returned payload is copied. */
export declare function decodeAudioFrame(packet: Uint8Array): AudioFrame;
//# sourceMappingURL=frame.d.ts.map