import {
  AudioContext,
  type AudioBufferQueueSourceNode,
  type GainNode,
} from "react-native-audio-api";

const SAMPLE_RATE = 48_000;

export interface MobileAudioOutputStream {
  readonly queuedFrames: number;

  enqueue(pcm: Float32Array): void;
  dropOldest(): boolean;
  clear(): void;
  pause(): void;
  resume(): void;
  dispose(): void;
}

export interface MobileAudioOutputPort {
  start(): Promise<void>;
  createStream(roomId: string): MobileAudioOutputStream;
  stop(): Promise<void>;
  dispose(): Promise<void>;
}

class ReactNativeAudioOutputStream implements MobileAudioOutputStream {
  private readonly bufferIds: string[] = [];

  private started = false;
  private paused = false;
  private disposed = false;

  constructor(
    private readonly context: AudioContext,
    private readonly queue: AudioBufferQueueSourceNode,
    private readonly gain: GainNode,
    private readonly onDispose: () => void,
  ) {
    this.queue.onbufferended = ({ bufferId }) => {
      const index = this.bufferIds.indexOf(bufferId);

      if (index >= 0) {
        this.bufferIds.splice(index, 1);
      }
    };
  }

  get queuedFrames(): number {
    return this.bufferIds.length;
  }

  enqueue(pcm: Float32Array): void {
    this.assertActive();

    if (pcm.length === 0) return;

    const buffer = this.context.createBuffer(1, pcm.length, SAMPLE_RATE);

    buffer.getChannelData(0).set(pcm);

    const bufferId = this.queue.enqueueBuffer(buffer);
    this.bufferIds.push(bufferId);

    // A fila é iniciada somente uma vez.
    // Depois disso, ela permanece disponível para novos blocos.
    if (!this.started) {
      this.queue.start(this.context.currentTime);
      this.started = true;
    }
  }

  dropOldest(): boolean {
    this.assertActive();

    const bufferId = this.bufferIds.shift();

    if (!bufferId) return false;

    this.queue.dequeueBuffer(bufferId);
    return true;
  }

  clear(): void {
    if (this.disposed) return;

    this.queue.clearBuffers();
    this.bufferIds.length = 0;
  }

  pause(): void {
    if (this.disposed || !this.started || this.paused) return;

    this.queue.pause();
    this.paused = true;
  }

  resume(): void {
    if (this.disposed || !this.started || !this.paused) return;

    this.queue.resume();
    this.paused = false;
  }

  dispose(): void {
    if (this.disposed) return;

    this.disposed = true;
    this.queue.onbufferended = null;
    this.bufferIds.length = 0;

    if (this.started) {
      try {
        this.queue.stop();
      } catch {
        // A fila pode já ter sido encerrada.
      }
    }

    this.queue.disconnect();
    this.gain.disconnect();

    this.onDispose();
  }

  private assertActive(): void {
    if (this.disposed) {
      throw new Error("A saída de áudio desta sala foi encerrada.");
    }
  }
}

export class ReactNativeAudioOutput implements MobileAudioOutputPort {
  private context: AudioContext | undefined;
  private readonly streams = new Map<string, ReactNativeAudioOutputStream>();

  private disposed = false;

  async start(): Promise<void> {
    this.assertActive();

    if (!this.context) {
      this.context = new AudioContext({
        sampleRate: SAMPLE_RATE,
        latencyHint: "interactive",
      });
    }

    if (this.context.state === "closed") {
      throw new Error("O contexto de áudio foi encerrado.");
    }

    if (this.context.state === "suspended") {
      await this.context.resume();
    }

    for (const stream of this.streams.values()) {
      stream.resume();
    }
  }

  createStream(roomId: string): MobileAudioOutputStream {
    this.assertActive();

    if (!this.context || this.context.state !== "running") {
      throw new Error("Ative a reprodução de áudio antes de criar uma fila.");
    }

    const existing = this.streams.get(roomId);

    if (existing) return existing;

    const queue = this.context.createBufferQueueSource();
    const gain = this.context.createGain();

    // Ganho individual por sala.
    queue.connect(gain);
    gain.connect(this.context.destination);

    const stream = new ReactNativeAudioOutputStream(
      this.context,
      queue,
      gain,
      () => {
        if (this.streams.get(roomId) === stream) {
          this.streams.delete(roomId);
        }
      },
    );

    this.streams.set(roomId, stream);

    return stream;
  }

  async stop(): Promise<void> {
    if (this.disposed) return;

    for (const stream of this.streams.values()) {
      stream.pause();
      stream.clear();
    }

    if (this.context?.state === "running") {
      await this.context.suspend();
    }
  }

  async dispose(): Promise<void> {
    if (this.disposed) return;

    this.disposed = true;

    for (const stream of [...this.streams.values()]) {
      stream.dispose();
    }

    this.streams.clear();

    const context = this.context;
    this.context = undefined;

    if (context && context.state !== "closed") {
      await context.close();
    }
  }

  private assertActive(): void {
    if (this.disposed) {
      throw new Error("A saída global de áudio foi encerrada.");
    }
  }
}
