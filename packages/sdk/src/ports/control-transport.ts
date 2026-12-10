import type { ControlMessage } from '../contracts/control-message.js';
import type { Unsubscribe } from './unsubscribe.js';

export interface TransportCloseInfo {
  readonly code?: number;
  readonly reason?: string;
  readonly wasClean?: boolean;
  readonly error?: unknown;
}

/**
 * Platform port for the LinkPTT control channel.
 *
 * An adapter implements this port using WebSocket, a native socket wrapper,
 * or a deterministic fake in tests. Messages crossing this boundary are
 * already decoded/validated by the platform adapter.
 */
export interface ControlTransport {
  /** Protocol version supported by this adapter, sourced from @linkptt/protocol. */
  readonly protocolVersion: number;

  connect(signal?: AbortSignal): Promise<void>;
  sendControl(message: ControlMessage, signal?: AbortSignal): Promise<void>;
  close(): Promise<void>;

  onMessage(listener: (message: ControlMessage) => void): Unsubscribe;
  onClose(listener: (info: TransportCloseInfo) => void): Unsubscribe;
}
