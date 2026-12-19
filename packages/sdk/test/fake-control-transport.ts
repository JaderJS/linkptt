import type {
  ControlMessage,
  ControlTransport,
  TransportCloseInfo,
} from "../src/index.js";

export class FakeControlTransport implements ControlTransport {
  readonly protocolVersion = 1;
  readonly sent: ControlMessage[] = [];
  connected = false;
  closed = false;

  private readonly messageListeners = new Set<
    (message: ControlMessage) => void
  >();
  private readonly closeListeners = new Set<
    (info: TransportCloseInfo) => void
  >();

  async connect(signal?: AbortSignal): Promise<void> {
    if (signal?.aborted) throw signal.reason;
    this.connected = true;
  }

  async sendControl(
    message: ControlMessage,
    signal?: AbortSignal,
  ): Promise<void> {
    if (!this.connected || this.closed)
      throw new Error("transport is not connected");
    if (signal?.aborted) throw signal.reason;
    this.sent.push(message);
  }

  async close(): Promise<void> {
    this.closed = true;
    this.connected = false;
  }

  onMessage(listener: (message: ControlMessage) => void): () => void {
    this.messageListeners.add(listener);
    return () => this.messageListeners.delete(listener);
  }

  onClose(listener: (info: TransportCloseInfo) => void): () => void {
    this.closeListeners.add(listener);
    return () => this.closeListeners.delete(listener);
  }

  emitMessage(message: ControlMessage): void {
    for (const listener of [...this.messageListeners]) listener(message);
  }

  emitClose(info: TransportCloseInfo = {}): void {
    this.connected = false;
    this.closed = true;
    for (const listener of [...this.closeListeners]) listener(info);
  }
}
