import type { Unsubscribe } from "../ports/unsubscribe.js";

export type EventListener<TPayload> = (payload: TPayload) => void;
export type ListenerErrorHandler = (error: unknown, event: PropertyKey) => void;

/** Framework-independent, typed event emitter. */
export class TypedEventEmitter<TEvents extends object> {
  private readonly listeners = new Map<
    keyof TEvents,
    Set<EventListener<unknown>>
  >();

  constructor(private readonly onListenerError?: ListenerErrorHandler) {}

  on<TKey extends keyof TEvents>(
    event: TKey,
    listener: EventListener<TEvents[TKey]>,
  ): Unsubscribe {
    let listeners = this.listeners.get(event);

    if (!listeners) {
      listeners = new Set<EventListener<unknown>>();
      this.listeners.set(event, listeners);
    }

    listeners.add(listener as EventListener<unknown>);

    return () => {
      const current = this.listeners.get(event);
      current?.delete(listener as EventListener<unknown>);

      if (current?.size === 0) {
        this.listeners.delete(event);
      }
    };
  }

  once<TKey extends keyof TEvents>(
    event: TKey,
    listener: EventListener<TEvents[TKey]>,
  ): Unsubscribe {
    let unsubscribe: Unsubscribe = () => undefined;

    unsubscribe = this.on(event, (payload) => {
      unsubscribe();
      listener(payload);
    });

    return unsubscribe;
  }

  emit<TKey extends keyof TEvents>(event: TKey, payload: TEvents[TKey]): void {
    const listeners = this.listeners.get(event);
    if (!listeners?.size) return;

    // Iterate over a snapshot so listeners can unsubscribe while being called.
    for (const listener of [...listeners]) {
      try {
        listener(payload);
      } catch (error) {
        this.onListenerError?.(error, event);
      }
    }
  }

  removeAllListeners<TKey extends keyof TEvents>(event?: TKey): void {
    if (event !== undefined) {
      this.listeners.delete(event);
      return;
    }

    this.listeners.clear();
  }
}
