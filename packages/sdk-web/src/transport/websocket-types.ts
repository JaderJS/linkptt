export interface WebSocketOpenEventLike {}

export interface WebSocketMessageEventLike {
  readonly data: unknown;
}

export interface WebSocketErrorEventLike {
  readonly error?: unknown;
  readonly message?: string;
}

export interface WebSocketCloseEventLike {
  readonly code: number;
  readonly reason: string;
  readonly wasClean: boolean;
}

/** Minimal WebSocket surface, injectable for tests and non-browser hosts. */
export interface WebSocketLike {
  readonly readyState: number;
  /** Bytes queued by the browser for network transmission, when available. */
  readonly bufferedAmount?: number;
  binaryType: BinaryType;
  onopen: ((event: WebSocketOpenEventLike) => void) | null;
  onmessage: ((event: WebSocketMessageEventLike) => void) | null;
  onerror: ((event: WebSocketErrorEventLike) => void) | null;
  onclose: ((event: WebSocketCloseEventLike) => void) | null;
  send(data: string | ArrayBuffer | ArrayBufferView): void;
  close(code?: number, reason?: string): void;
}

export type WebSocketFactory = (
  endpoint: string,
  protocols?: string | string[],
) => WebSocketLike;

export interface BinaryMessageEvent {
  readonly data: Uint8Array;
}
