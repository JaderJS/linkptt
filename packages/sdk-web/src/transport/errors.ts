export class WebSocketTransportError extends Error {
  constructor(message: string, options?: ErrorOptions) {
    super(message, options);
    this.name = new.target.name;
  }
}

export class InvalidWebSocketEndpointError extends WebSocketTransportError {
  constructor(endpoint: string) {
    super(`Invalid LinkPTT WebSocket endpoint: ${endpoint}`);
  }
}

export class WebSocketTransportStateError extends WebSocketTransportError {
  constructor(state: string, operation: string) {
    super(`Cannot ${operation} while WebSocket transport is ${state}.`);
  }
}

export class WebSocketConnectionError extends WebSocketTransportError {
  constructor(
    message = "Could not establish the WebSocket connection.",
    cause?: unknown,
  ) {
    super(message, cause === undefined ? undefined : { cause });
  }
}

export class WebSocketNotConnectedError extends WebSocketTransportError {
  constructor() {
    super("The LinkPTT WebSocket is not connected.");
  }
}

export class WebSocketControlCodecError extends WebSocketTransportError {
  constructor(direction: "encode" | "decode", cause: unknown) {
    super(`Could not ${direction} a LinkPTT control message.`, { cause });
  }
}

export class WebSocketMessageTooLargeError extends WebSocketTransportError {
  constructor(maxBytes: number, actualBytes: number) {
    super(
      `WebSocket control message exceeds ${maxBytes} bytes (${actualBytes} received).`,
    );
  }
}

export class WebSocketUnsupportedMessageError extends WebSocketTransportError {
  constructor() {
    super("Unsupported WebSocket message data. Expected text or binary data.");
  }
}

export class WebSocketAudioFrameCodecError extends WebSocketTransportError {
  constructor(operation: "encode" | "decode", cause: unknown) {
    super(`Could not ${operation} a LinkPTT audio frame.`, { cause });
  }
}

export class WebSocketAudioBackpressureError extends WebSocketTransportError {
  constructor(limitBytes: number, bufferedBytes: number, frameBytes: number) {
    super(
      `Audio frame dropped: WebSocket buffered amount (${bufferedBytes} bytes) plus frame (${frameBytes} bytes) exceeds the ${limitBytes}-byte limit.`,
    );
  }
}

export class WebSocketAudioCodecRequiredError extends WebSocketTransportError {
  constructor() {
    super("An AudioFrameCodec is required for typed audio send/receive.");
  }
}
