import type {
  WebSocketCloseEventLike,
  WebSocketErrorEventLike,
  WebSocketFactory,
  WebSocketLike,
  WebSocketMessageEventLike,
  WebSocketOpenEventLike,
} from "../src/transport/websocket-types.js";

export class FakeWebSocket implements WebSocketLike {
  readyState = 0;
  bufferedAmount = 0;
  binaryType: BinaryType = "blob";
  onopen: ((event: WebSocketOpenEventLike) => void) | null = null;
  onmessage: ((event: WebSocketMessageEventLike) => void) | null = null;
  onerror: ((event: WebSocketErrorEventLike) => void) | null = null;
  onclose: ((event: WebSocketCloseEventLike) => void) | null = null;
  readonly sent: Array<string | ArrayBuffer | ArrayBufferView> = [];
  closeArgs?: { code?: number; reason?: string };

  open(): void {
    this.readyState = 1;
    this.onopen?.({});
  }

  receive(data: unknown): void {
    this.onmessage?.({ data });
  }

  fail(message = "fake socket error"): void {
    this.onerror?.({ message });
  }

  send(data: string | ArrayBuffer | ArrayBufferView): void {
    if (this.readyState !== 1) throw new Error("not open");
    this.sent.push(data);
  }

  close(code?: number, reason?: string): void {
    this.closeArgs = {
      ...(code === undefined ? {} : { code }),
      ...(reason === undefined ? {} : { reason }),
    };
    this.readyState = 3;
    this.onclose?.({
      code: code ?? 1000,
      reason: reason ?? "",
      wasClean: (code ?? 1000) !== 1006,
    });
  }
}

export function fakeWebSocketFactory(): {
  readonly factory: WebSocketFactory;
  readonly sockets: FakeWebSocket[];
} {
  const sockets: FakeWebSocket[] = [];
  return {
    factory: () => {
      const socket = new FakeWebSocket();
      sockets.push(socket);
      return socket;
    },
    sockets,
  };
}
