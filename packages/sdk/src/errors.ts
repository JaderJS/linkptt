import type { ControlErrorPayload } from "./contracts/control-message.js";

export class LinkPTTError extends Error {
  readonly code: string;

  constructor(code: string, message: string, options?: ErrorOptions) {
    super(message, options);
    this.name = new.target.name;
    this.code = code;
  }
}

export class InvalidClientStateError extends LinkPTTError {
  constructor(state: string, operation: string) {
    super(
      "INVALID_CLIENT_STATE",
      `Cannot ${operation} while the client is in state "${state}".`,
    );
  }
}

export class ClientNotConnectedError extends LinkPTTError {
  constructor() {
    super("CLIENT_NOT_CONNECTED", "The LinkPTT client is not connected.");
  }
}

export class ClientDisconnectedError extends LinkPTTError {
  constructor() {
    super("CLIENT_DISCONNECTED", "The LinkPTT client was disconnected.");
  }
}

export class RequestTimeoutError extends LinkPTTError {
  readonly requestId: string;
  readonly timeoutMs: number;

  constructor(requestId: string, timeoutMs: number) {
    super(
      "REQUEST_TIMEOUT",
      `Request "${requestId}" did not receive a response within ${timeoutMs} ms.`,
    );
    this.requestId = requestId;
    this.timeoutMs = timeoutMs;
  }
}

export class RequestAbortedError extends LinkPTTError {
  readonly requestId: string;

  constructor(requestId: string, reason?: unknown) {
    super(
      "REQUEST_ABORTED",
      `Request "${requestId}" was aborted.`,
      reason === undefined ? undefined : { cause: reason },
    );
    this.requestId = requestId;
  }
}

export class UnexpectedResponseError extends LinkPTTError {
  readonly requestId: string;
  readonly receivedType: string;
  readonly expectedTypes: readonly string[];

  constructor(
    requestId: string,
    receivedType: string,
    expectedTypes: readonly string[],
  ) {
    super(
      "UNEXPECTED_RESPONSE",
      `Request "${requestId}" expected ${expectedTypes.join(" or ")}, received "${receivedType}".`,
    );
    this.requestId = requestId;
    this.receivedType = receivedType;
    this.expectedTypes = [...expectedTypes];
  }
}

export class RemoteError extends LinkPTTError {
  readonly retryable: boolean;
  readonly requestId?: string;

  constructor(payload: ControlErrorPayload, requestId?: string) {
    super(
      payload.code?.trim() || "REMOTE_ERROR",
      payload.message?.trim() || "The LinkPTT server returned an error.",
    );
    this.retryable = payload.retryable ?? false;
    this.requestId = requestId;
  }
}

export class TransportClosedError extends LinkPTTError {
  readonly closeCode?: number;
  readonly reason?: string;

  constructor(closeCode?: number, reason?: string, cause?: unknown) {
    super(
      "TRANSPORT_CLOSED",
      reason?.trim() || "The LinkPTT transport was closed.",
      cause === undefined ? undefined : { cause },
    );
    this.closeCode = closeCode;
    this.reason = reason;
  }
}

export class InvalidSupervisorOptionsError extends LinkPTTError {
  constructor(message: string) {
    super("INVALID_SUPERVISOR_OPTIONS", message);
  }
}

export class SupervisorAlreadyStoppedError extends LinkPTTError {
  constructor() {
    super(
      "SUPERVISOR_ALREADY_STOPPED",
      "A stopped connection supervisor cannot be restarted.",
    );
  }
}
