export {
  createAudioFrameCodec,
  type AudioFrameCodec,
  type ProtocolAudioFrameCodecBindings,
} from "./audio/audio-frame-codec.js";
export {
  DEFAULT_AUDIO_SAMPLE_RATE,
  DEFAULT_AUDIO_CHANNELS,
  DEFAULT_AUDIO_FRAME_SIZE,
  DEFAULT_AUDIO_FRAME_DURATION_MS,
} from "./audio/audio-format.js";
export {
  BrowserMicrophoneCapture,
  MicrophoneCaptureError,
  MicrophoneCaptureUnsupportedError,
  MicrophoneCaptureDisposedError,
  DEFAULT_MICROPHONE_FRAME_SIZE,
  DEFAULT_MICROPHONE_SAMPLE_RATE,
  MICROPHONE_WORKLET_PROCESSOR_NAME,
  type BrowserMicrophoneCaptureOptions,
  type BrowserMicrophoneCaptureRuntime,
  type BrowserMicrophoneCaptureEvents,
  type CapturedPcmFrameEvent,
  type MicrophoneCapture,
  type MicrophoneCaptureSnapshot,
  type MicrophoneCaptureStatus,
} from "./audio/browser-microphone-capture.js";
export {
  LibOpusEncoder,
  LibOpusEncoderDisposedError,
  createLibOpusEncoder,
  DEFAULT_OPUS_BITRATE,
  DEFAULT_OPUS_CHANNELS,
  DEFAULT_OPUS_MAX_PACKET_BYTES,
  type LibOpusEncoderOptions,
  type PcmOpusEncoder,
} from "./audio/libopus-encoder.js";
export {
  AudioPublisher,
  AudioPublisherError,
  AudioPublisherNotAuthorizedError,
  AudioPublisherDisposedError,
  type AudioPublisherOptions,
  type AudioPublisherStopOptions,
  type AudioPublisherSnapshot,
  type AudioPublisherStatus,
  type AudioPublisherEvents,
  type AudioPublisherErrorEvent,
  type AudioTransmissionPublisherPort,
} from "./audio/audio-publisher.js";

export {
  createControlMessageCodec,
  type ControlMessageCodec,
  type ProtocolCodecBindings,
} from "./contracts/control-message-codec.js";

export {
  WebSocketControlTransport,
  type WebSocketControlTransportOptions,
  type WebSocketTransportState,
} from "./transport/websocket-control-transport.js";

export {
  InvalidWebSocketEndpointError,
  WebSocketConnectionError,
  WebSocketAudioBackpressureError,
  WebSocketAudioCodecRequiredError,
  WebSocketAudioFrameCodecError,
  WebSocketControlCodecError,
  WebSocketMessageTooLargeError,
  WebSocketNotConnectedError,
  WebSocketTransportError,
  WebSocketTransportStateError,
  WebSocketUnsupportedMessageError,
} from "./transport/errors.js";

export type {
  BinaryMessageEvent,
  WebSocketCloseEventLike,
  WebSocketErrorEventLike,
  WebSocketFactory,
  WebSocketLike,
  WebSocketMessageEventLike,
  WebSocketOpenEventLike,
} from "./transport/websocket-types.js";

export {
  LibOpusDecoder,
  createLibOpusDecoder,
  type LibOpusDecoderOptions,
} from "./audio/libopus-decoder.js";

export {
  BrowserAudioPlayer,
  type BrowserAudioPlayerOptions,
  type BrowserAudioPlayerSnapshot,
  type BrowserAudioPlayerStatus,
  type BrowserAudioPlayerEvents,
} from "./audio/browser-audio-player.js";
