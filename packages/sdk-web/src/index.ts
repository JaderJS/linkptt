export { createAudioFrameCodec, type AudioFrameCodec, type ProtocolAudioFrameCodecBindings } from './audio/audio-frame-codec.js';

export { createControlMessageCodec, type ControlMessageCodec, type ProtocolCodecBindings } from './contracts/control-message-codec.js';

export {
  WebSocketControlTransport,
  type WebSocketControlTransportOptions,
  type WebSocketTransportState,
} from './transport/websocket-control-transport.js';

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
} from './transport/errors.js';

export type {
  BinaryMessageEvent,
  WebSocketCloseEventLike,
  WebSocketErrorEventLike,
  WebSocketFactory,
  WebSocketLike,
  WebSocketMessageEventLike,
  WebSocketOpenEventLike,
} from './transport/websocket-types.js';
