/** Creates a globally unique request ID. Override this port in deterministic tests. */
export type RequestIdFactory = () => string;

export const secureRequestIdFactory: RequestIdFactory = () => {
  const randomUUID = globalThis.crypto?.randomUUID;

  if (typeof randomUUID !== 'function') {
    throw new Error(
      'Secure random UUID generation is unavailable; provide requestIdFactory explicitly.',
    );
  }

  return randomUUID.call(globalThis.crypto);
};
