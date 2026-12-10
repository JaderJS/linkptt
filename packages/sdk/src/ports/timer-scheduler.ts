export type CancelTimer = () => void;

/** Small timer port so request timeouts can be deterministic in tests. */
export interface TimerScheduler {
  schedule(callback: () => void, delayMs: number): CancelTimer;
}

export const systemTimerScheduler: TimerScheduler = {
  schedule(callback, delayMs) {
    const handle = setTimeout(callback, delayMs);
    return () => clearTimeout(handle);
  },
};
