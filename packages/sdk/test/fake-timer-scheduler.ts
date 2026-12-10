import type { TimerScheduler } from '../src/index.js';

interface ScheduledTask {
  readonly callback: () => void;
  readonly delayMs: number;
  cancelled: boolean;
}

export class FakeTimerScheduler implements TimerScheduler {
  readonly tasks: ScheduledTask[] = [];

  schedule(callback: () => void, delayMs: number): () => void {
    const task: ScheduledTask = { callback, delayMs, cancelled: false };
    this.tasks.push(task);
    return () => {
      task.cancelled = true;
    };
  }

  get pending(): readonly ScheduledTask[] {
    return this.tasks.filter((task) => !task.cancelled);
  }

  runNext(): number {
    const task = this.tasks.find((candidate) => !candidate.cancelled);
    if (!task) throw new Error('No pending timer task.');
    task.cancelled = true;
    task.callback();
    return task.delayMs;
  }
}
