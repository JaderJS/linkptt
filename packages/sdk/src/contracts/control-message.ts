/**
 * Structural representation of the Go protocol ControlMessage envelope.
 *
 * The platform transport adapter is responsible for validating and encoding
 * this envelope with @linkptt/protocol. Keeping the SDK port structural avoids
 * coupling the core to a runtime or transport implementation.
 */
export interface ControlMessage<TPayload = unknown> {
  readonly version: number;
  readonly type: string;
  readonly request_id?: string;
  readonly payload?: TPayload;
}

export interface ControlErrorPayload {
  readonly code?: string;
  readonly message?: string;
  readonly retryable?: boolean;
}

export const CONTROL_ERROR_TYPE = 'error';
