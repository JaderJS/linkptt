import {
  OPUS_AUDIO_FLAG_TALKSPURT_END,
  OPUS_AUDIO_FLAG_TALKSPURT_START,
  TypedEventEmitter,
  type OpusAudioFrame,
  type RoomSessionSnapshot,
  type Unsubscribe,
} from "@linkptt/sdk";

import type {
  MobileAudioOutputPort,
  MobileAudioOutputStream,
} from "@/lib/react-native-audio-output";

const SAMPLE_RATE = 48_000;
const FRAME_SAMPLES = 960;

const DEFAULT_PREBUFFER_FRAMES = 5;
const DEFAULT_CAPACITY_FRAMES = 25;

type BufferedFrame = OpusAudioFrame | null;

export type MobileAudioPlayerStatus =
  "locked" | "playing" | "stopped" | "disposed";

export interface MobileAudioPlayerSnapshot {
  readonly status: MobileAudioPlayerStatus;
  readonly receivedFrames: number;
  readonly playedFrames: number;
  readonly droppedFrames: number;
  readonly activeRooms: number;
  readonly bufferedFrames: number;
}

export interface MobileAudioPlayerEvents {
  state: MobileAudioPlayerSnapshot;
  error: {
    roomId?: string;
    error: unknown;
  };
}

export interface MobileOpusDecoder {
  decodeFrame(payload: Uint8Array): Promise<Float32Array> | Float32Array;
  reset(): Promise<void> | void;
  dispose(): Promise<void> | void;
}

export interface MobileOpusDecoderFactory {
  create(roomId: string): Promise<MobileOpusDecoder>;
}

interface AudioFrameSource {
  on(
    event: "audio.frame.received",
    listener: (event: { frame: OpusAudioFrame }) => void,
  ): Unsubscribe;
}

interface AudioSessionSource {
  getRoom(roomId: string): RoomSessionSnapshot | undefined;

  on(
    event: "room.state",
    listener: (snapshot: RoomSessionSnapshot) => void,
  ): Unsubscribe;
}

interface RoomStream {
  readonly roomId: string;
  readonly queue: BufferedFrame[];
  playedAtLeastOneFrame: boolean;

  decoder?: MobileOpusDecoder;
  output?: MobileAudioOutputStream;

  processingPromise?: Promise<void>;
  primed: boolean;

  lastSequence: number;
  hasLastSequence: boolean;

  lastTimestamp: number;
  hasLastTimestamp: boolean;
}

export interface MobileAudioPlayerOptions {
  transmission: AudioFrameSource;
  sessions: AudioSessionSource;
  decoderFactory: MobileOpusDecoderFactory;
  output: MobileAudioOutputPort;
  prebufferFrames?: number;
  capacityFrames?: number;
}

export class MobileAudioPlayer {
  private readonly transmission: AudioFrameSource;
  private readonly sessions: AudioSessionSource;
  private readonly decoderFactory: MobileOpusDecoderFactory;
  private readonly output: MobileAudioOutputPort;

  private readonly prebufferFrames: number;
  private readonly capacityFrames: number;

  private readonly events = new TypedEventEmitter<MobileAudioPlayerEvents>();

  private readonly streams = new Map<string, RoomStream>();

  private readonly unsubscribeAudio: Unsubscribe;
  private readonly unsubscribeSessions: Unsubscribe;

  private status: MobileAudioPlayerStatus = "locked";
  private disposed = false;

  private lifecycle: Promise<void> = Promise.resolve();
  private disposePromise: Promise<void> | undefined;

  private receivedFrames = 0;
  private playedFrames = 0;
  private droppedFrames = 0;

  constructor(options: MobileAudioPlayerOptions) {
    this.transmission = options.transmission;
    this.sessions = options.sessions;
    this.decoderFactory = options.decoderFactory;
    this.output = options.output;

    this.prebufferFrames = options.prebufferFrames ?? DEFAULT_PREBUFFER_FRAMES;

    this.capacityFrames = options.capacityFrames ?? DEFAULT_CAPACITY_FRAMES;

    if (
      this.prebufferFrames <= 0 ||
      this.capacityFrames < this.prebufferFrames
    ) {
      throw new RangeError("Configuração inválida dos buffers de áudio.");
    }

    this.unsubscribeAudio = this.transmission.on(
      "audio.frame.received",
      ({ frame }) => this.handleFrame(frame),
    );

    this.unsubscribeSessions = this.sessions.on("room.state", (snapshot) => {
      if (!snapshot.desired || snapshot.status !== "joined") {
        this.removeRoom(snapshot.roomId);
      }
    });
  }

  get state(): MobileAudioPlayerSnapshot {
    let bufferedFrames = 0;

    for (const stream of this.streams.values()) {
      bufferedFrames += stream.queue.length;
      bufferedFrames += stream.output?.queuedFrames ?? 0;
    }

    return Object.freeze({
      status: this.status,
      receivedFrames: this.receivedFrames,
      playedFrames: this.playedFrames,
      droppedFrames: this.droppedFrames,
      activeRooms: this.streams.size,
      bufferedFrames,
    });
  }

  on<TKey extends keyof MobileAudioPlayerEvents>(
    event: TKey,
    listener: (payload: MobileAudioPlayerEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.on(event, listener);
  }

  /**
   * Deve ser chamado por uma ação explícita do usuário.
   * Exemplo: botão "Ativar áudio".
   */
  start(): Promise<void> {
    this.assertActive();

    return this.enqueueLifecycle(async () => {
      if (this.disposed || this.status === "playing") return;

      await this.output.start();

      if (this.disposed) return;

      this.status = "playing";

      for (const stream of this.streams.values()) {
        if (stream.queue.length >= this.prebufferFrames) {
          stream.primed = true;
        }

        if (stream.primed) {
          void this.drain(stream);
        }
      }

      this.publishState();
    });
  }

  stop(): Promise<void> {
    return this.enqueueLifecycle(async () => {
      if (this.disposed || this.status === "stopped") return;

      this.status = "stopped";

      const streams = [...this.streams.values()];

      for (const stream of streams) {
        stream.queue.length = 0;
        stream.primed = false;

        stream.hasLastSequence = false;
        stream.hasLastTimestamp = false;

        stream.output?.clear();
      }

      this.publishState();

      // Aguarda todas as decodificações em andamento.
      await Promise.all(
        streams.map((stream) => stream.processingPromise ?? Promise.resolve()),
      );

      if (this.disposed) return;

      // Nenhum decoder será resetado durante decodeFrame().
      await Promise.all(
        streams.map(async (stream) => {
          if (!stream.decoder) return;

          try {
            await stream.decoder.reset();
            stream.playedAtLeastOneFrame = false;
          } catch (error) {
            this.events.emit("error", {
              roomId: stream.roomId,
              error,
            });
          }
        }),
      );

      if (this.disposed) return;

      await this.output.stop();

      this.publishState();
    });
  }

  dispose(): Promise<void> {
    if (this.disposePromise) {
      return this.disposePromise;
    }

    this.disposed = true;
    this.status = "disposed";

    this.unsubscribeAudio();
    this.unsubscribeSessions();

    const streams = [...this.streams.values()];

    this.streams.clear();

    for (const stream of streams) {
      stream.queue.length = 0;
      stream.primed = false;
      stream.output?.clear();
    }

    this.disposePromise = this.enqueueLifecycle(async () => {
      // Espera qualquer processamento pendente antes de destruir os decoders.
      await Promise.all(
        streams.map((stream) => stream.processingPromise ?? Promise.resolve()),
      );

      for (const stream of streams) {
        try {
          await stream.decoder?.dispose();
        } catch (error) {
          this.events.emit("error", {
            roomId: stream.roomId,
            error,
          });
        }
      }

      await this.output.dispose();

      this.events.emit("state", this.state);
      this.events.removeAllListeners();
    });

    return this.disposePromise;
  }

  private handleFrame(frame: OpusAudioFrame): void {
    if (this.disposed) return;

    // V1 não possui roomId e não pode ser associado a uma sala.
    if (!frame.roomId || frame.roomId.trim() !== frame.roomId) {
      this.droppedFrames++;
      this.publishState();
      return;
    }

    const membership = this.sessions.getRoom(frame.roomId);

    if (!membership || !membership.desired || membership.status !== "joined") {
      return;
    }

    if (!(frame.payload instanceof Uint8Array) || frame.payload.length === 0) {
      this.droppedFrames++;
      this.publishState();
      return;
    }

    this.receivedFrames++;

    // Não acumula áudio enquanto a reprodução ainda não foi ativada.
    if (this.status !== "playing") return;

    const stream = this.getOrCreateStream(frame.roomId);

    if (!this.enqueueFrame(stream, frame)) {
      this.publishState();
      return;
    }

    const talkspurtEnded = (frame.flags & OPUS_AUDIO_FLAG_TALKSPURT_END) !== 0;

    if (
      stream.primed ||
      stream.queue.length >= this.prebufferFrames ||
      talkspurtEnded
    ) {
      stream.primed = true;
      void this.drain(stream);
    }

    this.publishState();
  }

  private enqueueFrame(stream: RoomStream, frame: OpusAudioFrame): boolean {
    const newTalkspurt = (frame.flags & OPUS_AUDIO_FLAG_TALKSPURT_START) !== 0;

    if (newTalkspurt) {
      stream.hasLastSequence = false;
    }

    if (stream.hasLastSequence) {
      const delta = (frame.sequence - stream.lastSequence) >>> 0;

      if (delta === 0 || delta >= 0x80000000) {
        this.droppedFrames++;
        return false;
      }
    }

    if (stream.hasLastTimestamp) {
      const expected = (stream.lastTimestamp + FRAME_SAMPLES) >>> 0;
      const gap = (frame.timestamp - expected) >>> 0;

      if (gap !== 0 && gap < 0x80000000) {
        if (gap % FRAME_SAMPLES === 0) {
          this.enqueueSilence(stream, gap / FRAME_SAMPLES);
        }
      } else if (gap >= 0x80000000 && !newTalkspurt) {
        this.droppedFrames++;
        return false;
      }
    }

    stream.lastSequence = frame.sequence;
    stream.hasLastSequence = true;

    stream.lastTimestamp = frame.timestamp;
    stream.hasLastTimestamp = true;

    return this.enqueueItem(stream, {
      ...frame,
      payload: frame.payload.slice(),
    });
  }

  private enqueueSilence(stream: RoomStream, count: number): void {
    if (count > this.capacityFrames) {
      this.droppedFrames += this.getBufferedFrames(stream);
      this.clearBuffered(stream);
      count = this.capacityFrames;
    }

    for (let index = 0; index < count; index++) {
      this.enqueueItem(stream, null);
    }
  }

  private enqueueItem(stream: RoomStream, frame: BufferedFrame): boolean {
    while (this.getBufferedFrames(stream) >= this.capacityFrames) {
      if (stream.queue.length > 0) {
        stream.queue.shift();
        this.droppedFrames++;
        continue;
      }

      if (stream.output?.dropOldest()) {
        this.droppedFrames++;
        continue;
      }

      this.droppedFrames++;
      return false;
    }

    stream.queue.push(frame);
    return true;
  }

  private drain(stream: RoomStream): Promise<void> {
    if (
      this.disposed ||
      this.status !== "playing" ||
      !stream.primed ||
      !this.isCurrentStream(stream)
    ) {
      return Promise.resolve();
    }

    // Uma sala nunca pode processar dois frames em paralelo.
    if (stream.processingPromise) {
      return stream.processingPromise;
    }

    let tracked: Promise<void>;

    tracked = this.processQueue(stream).finally(() => {
      if (stream.processingPromise === tracked) {
        stream.processingPromise = undefined;
      }

      this.publishState();

      // Continua caso tenham chegado novos pacotes durante o processamento.
      if (
        this.status === "playing" &&
        this.isCurrentStream(stream) &&
        stream.primed &&
        stream.queue.length > 0
      ) {
        void this.drain(stream);
      }
    });

    stream.processingPromise = tracked;

    return tracked;
  }

  private async processQueue(stream: RoomStream): Promise<void> {
    try {
      while (
        this.status === "playing" &&
        this.isCurrentStream(stream) &&
        stream.queue.length > 0
      ) {
        const item = stream.queue.shift();

        if (item === undefined) break;

        if (item === null) {
          this.enqueuePcm(stream, new Float32Array(FRAME_SAMPLES));
          continue;
        }

        const decoder = await this.getDecoder(stream);

        if (
          !decoder ||
          this.status !== "playing" ||
          !this.isCurrentStream(stream)
        ) {
          break;
        }

        const isNewTalkspurt =
          (item.flags & OPUS_AUDIO_FLAG_TALKSPURT_START) !== 0;

        if (isNewTalkspurt && stream.playedAtLeastOneFrame) {
          await decoder.reset();
        }

        if (this.status !== "playing" || !this.isCurrentStream(stream)) {
          break;
        }

        const pcm = await decoder.decodeFrame(item.payload);

        if (!(pcm instanceof Float32Array) || pcm.length === 0) {
          throw new Error("O decoder retornou um bloco PCM inválido.");
        }

        // O canal pode ter sido removido ou a reprodução interrompida
        // enquanto o decoder processava o pacote.
        if (this.status !== "playing" || !this.isCurrentStream(stream)) {
          break;
        }

        this.enqueuePcm(stream, pcm);

        this.playedFrames++;
        stream.playedAtLeastOneFrame = true;

        const talkspurtEnded =
          (item.flags & OPUS_AUDIO_FLAG_TALKSPURT_END) !== 0;

        if (talkspurtEnded && stream.queue.length === 0) {
          stream.primed = false;
        }
      }
    } catch (error) {
      if (this.isCurrentStream(stream)) {
        this.droppedFrames += stream.queue.length + 1;
        stream.queue.length = 0;
        stream.primed = false;

        this.events.emit("error", {
          roomId: stream.roomId,
          error,
        });
      }
    }
  }

  private async getDecoder(
    stream: RoomStream,
  ): Promise<MobileOpusDecoder | undefined> {
    if (stream.decoder) return stream.decoder;

    const decoder = await this.decoderFactory.create(stream.roomId);

    if (!this.isCurrentStream(stream)) {
      await decoder.dispose();
      return undefined;
    }

    stream.decoder = decoder;
    return decoder;
  }

  private enqueuePcm(stream: RoomStream, pcm: Float32Array): void {
    if (!stream.output) {
      stream.output = this.output.createStream(stream.roomId);
    }

    stream.output.enqueue(pcm);
  }

  private getOrCreateStream(roomId: string): RoomStream {
    const existing = this.streams.get(roomId);

    if (existing) return existing;

    const stream: RoomStream = {
      roomId,
      queue: [],
      primed: false,
      lastSequence: 0,
      hasLastSequence: false,
      lastTimestamp: 0,
      hasLastTimestamp: false,
      playedAtLeastOneFrame: false,
    };

    this.streams.set(roomId, stream);

    return stream;
  }

  private getBufferedFrames(stream: RoomStream): number {
    return stream.queue.length + (stream.output?.queuedFrames ?? 0);
  }

  private clearBuffered(stream: RoomStream): void {
    stream.queue.length = 0;
    stream.output?.clear();
  }

  private isCurrentStream(stream: RoomStream): boolean {
    return !this.disposed && this.streams.get(stream.roomId) === stream;
  }

  private removeRoom(roomId: string): void {
    const stream = this.streams.get(roomId);

    if (!stream) return;

    // Invalida imediatamente o stream.
    // Um decodeFrame pendente não poderá publicar PCM depois disso.
    this.streams.delete(roomId);

    stream.queue.length = 0;
    stream.primed = false;

    stream.output?.clear();

    this.publishState();

    // A destruição é serializada com start(), stop() e dispose().
    void this.enqueueLifecycle(async () => {
      await stream.processingPromise;

      stream.queue.length = 0;

      stream.output?.dispose();

      await stream.decoder?.dispose();
    }).catch((error: unknown) => {
      if (!this.disposed) {
        this.events.emit("error", {
          roomId,
          error,
        });
      }
    });
  }

  private enqueueLifecycle<T>(operation: () => Promise<T> | T): Promise<T> {
    const next = this.lifecycle.then(operation);

    // Uma falha em uma operação não deve bloquear as próximas.
    this.lifecycle = next.then(
      () => undefined,
      () => undefined,
    );

    return next;
  }

  private publishState(): void {
    if (!this.disposed) {
      this.events.emit("state", this.state);
    }
  }

  private assertActive(): void {
    if (this.disposed) {
      throw new Error("O player mobile já foi encerrado.");
    }
  }
}
