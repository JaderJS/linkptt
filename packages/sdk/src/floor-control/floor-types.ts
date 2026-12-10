export type FloorControlStatus =
  | 'idle'
  | 'requesting'
  | 'granted'
  | 'renewing'
  | 'releasing'
  | 'denied'
  | 'expired'
  | 'failed'
  | 'lost';

/** A floor lease granted by the LinkPTT server for the current connection. */
export interface FloorLease {
  readonly roomId: string;
  readonly participantId: string;
  readonly leaseId: string;
  /** ISO-8601 timestamp supplied by the Go server. */
  readonly expiresAt: string;
}

export interface FloorDenial {
  readonly roomId: string;
  readonly code: string;
  readonly message: string;
}

export interface FloorControlSnapshot {
  readonly status: FloorControlStatus;
  readonly roomId?: string;
  readonly participantId?: string;
  readonly leaseId?: string;
  readonly expiresAt?: string;
  readonly denial?: FloorDenial;
  readonly error?: unknown;
}

export interface FloorRequestOptions {
  /** Overrides the LinkPTTClient request timeout for this operation. */
  readonly timeoutMs?: number;
  /**
   * Aborting after the request has been sent means "release as soon as a grant
   * arrives". The SDK deliberately does not cancel the wire request because
   * the server may already have granted a lease that would otherwise be lost.
   */
  readonly signal?: AbortSignal;
}

export interface FloorReleaseOptions {
  readonly timeoutMs?: number;
}

export interface FloorRemoteLeaseEvent {
  readonly roomId: string;
  readonly participantId: string;
  readonly leaseId: string;
  readonly expiresAt?: string;
}

export interface FloorReleasedEvent {
  readonly lease: FloorLease;
  /** False means the local connection disappeared before confirmation. */
  readonly confirmed: boolean;
}

export interface FloorErrorEvent {
  readonly roomId: string;
  readonly operation: 'request' | 'renew' | 'release';
  readonly error: unknown;
}
