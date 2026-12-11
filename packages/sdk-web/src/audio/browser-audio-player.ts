import {
  OPUS_AUDIO_FLAG_TALKSPURT_END,
  OPUS_AUDIO_FLAG_TALKSPURT_START,
  TypedEventEmitter,
  type OpusAudioFrame,
  type RoomSessionSnapshot,
  type Unsubscribe,
} from '@linkptt/sdk'

import {
  createLibOpusDecoder,
  type LibOpusDecoder,
} from './libopus-decoder.js'

const SAMPLE_RATE = 48_000
const FRAME_SAMPLES = 960
const FRAME_DURATION_MS = 20

const DEFAULT_PREBUFFER_FRAMES = 5
const DEFAULT_CAPACITY_FRAMES = 25
const SCHEDULER_LOOKAHEAD_SECONDS = 0.1
const PLAYBACK_LEAD_SECONDS = 0.025

interface AudioFrameSource {
  on(
    event: 'audio.frame.received',
    listener: (event: { frame: OpusAudioFrame }) => void,
  ): Unsubscribe
}

interface AudioRoomSource {
  getRoom(roomId: string): RoomSessionSnapshot | undefined
}

type BufferedFrame = OpusAudioFrame | null

interface RoomStream {
  readonly roomId: string
  readonly queue: BufferedFrame[]
  readonly sources: Set<AudioBufferSourceNode>

  decoder?: LibOpusDecoder | undefined
  gain?: GainNode | undefined
  timer?: ReturnType<typeof setInterval> | undefined

  nextPlaybackTime: number
  primed: boolean
  processing: boolean

  lastSequence: number
  hasLastSequence: boolean

  lastTimestamp: number
  hasLastTimestamp: boolean
}

export type BrowserAudioPlayerStatus =
  | 'locked'
  | 'playing'
  | 'stopped'
  | 'disposed'

export interface BrowserAudioPlayerSnapshot {
  readonly status: BrowserAudioPlayerStatus
  readonly receivedFrames: number
  readonly playedFrames: number
  readonly droppedFrames: number
  readonly activeRooms: number
  readonly bufferedFrames: number
}

export interface BrowserAudioPlayerEvents {
  state: BrowserAudioPlayerSnapshot
  error: {
    roomId?: string
    error: unknown
  }
}

export interface BrowserAudioPlayerOptions {
  transmission: AudioFrameSource
  sessions: AudioRoomSource
  prebufferFrames?: number
  capacityFrames?: number
  createAudioContext?: () => AudioContext
}

export class BrowserAudioPlayer {
  private readonly sessions: AudioRoomSource
  private readonly prebufferFrames: number
  private readonly capacityFrames: number
  private readonly createAudioContext: () => AudioContext

  private readonly events =
    new TypedEventEmitter<BrowserAudioPlayerEvents>()

  private readonly streams = new Map<string, RoomStream>()

  private readonly unsubscribeAudio: Unsubscribe

  private context: AudioContext | undefined
  private status: BrowserAudioPlayerStatus = 'locked'
  private disposed = false

  private receivedFrames = 0
  private playedFrames = 0
  private droppedFrames = 0

  constructor(options: BrowserAudioPlayerOptions) {
    this.sessions = options.sessions
    this.prebufferFrames =
      options.prebufferFrames ?? DEFAULT_PREBUFFER_FRAMES
    this.capacityFrames =
      options.capacityFrames ?? DEFAULT_CAPACITY_FRAMES

    if (
      this.prebufferFrames <= 0 ||
      this.capacityFrames < this.prebufferFrames
    ) {
      throw new RangeError('Invalid audio buffer configuration.')
    }

    this.createAudioContext =
      options.createAudioContext ??
      (() => new AudioContext({ latencyHint: 'interactive' }))

    this.unsubscribeAudio = options.transmission.on(
      'audio.frame.received',
      ({ frame }) => this.handleFrame(frame),
    )
  }

  get state(): BrowserAudioPlayerSnapshot {
    let bufferedFrames = 0

    for (const stream of this.streams.values()) {
      bufferedFrames += stream.queue.length
    }

    return Object.freeze({
      status: this.status,
      receivedFrames: this.receivedFrames,
      playedFrames: this.playedFrames,
      droppedFrames: this.droppedFrames,
      activeRooms: this.streams.size,
      bufferedFrames,
    })
  }

  on<TKey extends keyof BrowserAudioPlayerEvents>(
    event: TKey,
    listener: (payload: BrowserAudioPlayerEvents[TKey]) => void,
  ): Unsubscribe {
    return this.events.on(event, listener)
  }

  /**
   * Deve ser chamado a partir de uma interação do usuário,
   * como o clique no botão "Ativar áudio".
   */
  async start(): Promise<void> {
    this.assertActive()

    if (!this.context) {
      this.context = this.createAudioContext()
    }

    if (this.context.state === 'suspended') {
      await this.context.resume()
    }

    if (this.context.state !== 'running') {
      throw new Error('O navegador não conseguiu iniciar o áudio.')
    }

    this.status = 'playing'

    for (const stream of this.streams.values()) {
      this.ensureGain(stream)

      const hasTalkspurtEnd = stream.queue.some(
        (item) =>
          item !== null &&
          (item.flags & OPUS_AUDIO_FLAG_TALKSPURT_END) !== 0,
      )

      if (
        stream.queue.length >= this.prebufferFrames ||
        hasTalkspurtEnd
      ) {
        stream.primed = true
      }

      this.startPump(stream)
    }

    this.publishState()
  }

  async stop(): Promise<void> {
    if (this.disposed || this.status !== 'playing') return

    this.status = 'stopped'

    for (const stream of this.streams.values()) {
      this.stopPump(stream)
      this.stopSources(stream)
      stream.nextPlaybackTime = 0
      stream.primed = false
    }

    if (this.context?.state === 'running') {
      await this.context.suspend()
    }

    this.publishState()
  }

  async dispose(): Promise<void> {
    if (this.disposed) return

    await this.stop()

    this.unsubscribeAudio()

    for (const stream of this.streams.values()) {
      this.stopPump(stream)
      this.stopSources(stream)

      stream.decoder?.dispose()
      stream.gain?.disconnect()
    }

    this.streams.clear()

    const context = this.context
    this.context = undefined

    if (context && context.state !== 'closed') {
      await context.close()
    }

    this.disposed = true
    this.status = 'disposed'
    this.events.emit('state', this.state)
    this.events.removeAllListeners()
  }

  private handleFrame(frame: OpusAudioFrame): void {
    if (this.disposed) return

    // O formato V2 é obrigatório para áudio recebido por sala.
    if (!frame.roomId || frame.roomId.trim() !== frame.roomId) {
      this.droppedFrames++
      this.publishState()
      return
    }

    const membership = this.sessions.getRoom(frame.roomId)

    if (
      !membership ||
      !membership.desired ||
      membership.status !== 'joined'
    ) {
      return
    }

    if (!(frame.payload instanceof Uint8Array) || !frame.payload.length) {
      this.droppedFrames++
      this.publishState()
      return
    }

    const stream = this.getOrCreateStream(frame.roomId)

    this.receivedFrames++

    if (!this.enqueue(stream, frame)) {
      this.publishState()
      return
    }

    if (
      this.status === 'playing' &&
      (
        stream.primed ||
        stream.queue.length >= this.prebufferFrames ||
        (frame.flags & OPUS_AUDIO_FLAG_TALKSPURT_END) !== 0
      )
    ) {
      stream.primed = true
      this.startPump(stream)
    }

    this.publishState()
  }

  private enqueue(
    stream: RoomStream,
    frame: OpusAudioFrame,
  ): boolean {
    const newTalkspurt =
      (frame.flags & OPUS_AUDIO_FLAG_TALKSPURT_START) !== 0

    if (newTalkspurt) {
      stream.hasLastSequence = false
    }

    if (stream.hasLastSequence) {
      const delta = (frame.sequence - stream.lastSequence) >>> 0

      if (delta === 0 || delta >= 0x80000000) {
        this.droppedFrames++
        return false
      }
    }

    if (stream.hasLastTimestamp) {
      const expected = (stream.lastTimestamp + FRAME_SAMPLES) >>> 0
      const gap = (frame.timestamp - expected) >>> 0

      if (gap !== 0) {
        if (gap < 0x80000000) {
          if (gap % FRAME_SAMPLES === 0) {
            this.enqueueSilence(
              stream,
              expected,
              gap / FRAME_SAMPLES,
            )
          }
        } else if (!newTalkspurt) {
          this.droppedFrames++
          return false
        }
      }
    }

    stream.lastSequence = frame.sequence
    stream.hasLastSequence = true
    stream.lastTimestamp = frame.timestamp
    stream.hasLastTimestamp = true

    this.enqueueItem(stream, {
      ...frame,
      payload: frame.payload.slice(),
    })

    return true
  }

  private enqueueSilence(
    stream: RoomStream,
    firstTimestamp: number,
    count: number,
  ): void {
    if (count > this.capacityFrames) {
      this.droppedFrames += stream.queue.length
      stream.queue.length = 0

      const skipped = count - this.capacityFrames
      firstTimestamp =
        (firstTimestamp + skipped * FRAME_SAMPLES) >>> 0

      count = this.capacityFrames
    }

    for (let i = 0; i < count; i++) {
      this.enqueueItem(stream, null)
    }
  }

  private enqueueItem(
    stream: RoomStream,
    frame: BufferedFrame,
  ): void {
    if (stream.queue.length >= this.capacityFrames) {
      stream.queue.shift()
      this.droppedFrames++
    }

    stream.queue.push(frame)
  }

  private getOrCreateStream(roomId: string): RoomStream {
    let stream = this.streams.get(roomId)

    if (stream) return stream

    stream = {
      roomId,
      queue: [],
      sources: new Set(),
      nextPlaybackTime: 0,
      primed: false,
      processing: false,
      lastSequence: 0,
      hasLastSequence: false,
      lastTimestamp: 0,
      hasLastTimestamp: false,
    }

    this.streams.set(roomId, stream)

    if (this.context) {
      this.ensureGain(stream)
    }

    return stream
  }

  private ensureGain(stream: RoomStream): void {
    if (!this.context || stream.gain) return

    const gain = this.context.createGain()
    gain.gain.value = 1
    gain.connect(this.context.destination)

    stream.gain = gain
  }

  private startPump(stream: RoomStream): void {
    if (
      stream.timer ||
      this.status !== 'playing' ||
      !stream.queue.length
    ) {
      return
    }

    stream.timer = setInterval(
      () => void this.playTick(stream),
      FRAME_DURATION_MS,
    )

    // Não esperar os primeiros 20 ms para começar a processar.
    void this.playTick(stream)
  }

  private stopPump(stream: RoomStream): void {
    if (!stream.timer) return

    clearInterval(stream.timer)
    stream.timer = undefined
  }

  private async playTick(stream: RoomStream): Promise<void> {
    if (
      this.status !== 'playing' ||
      !this.context ||
      stream.processing
    ) {
      return
    }

    const membership = this.sessions.getRoom(stream.roomId)

    if (
      !membership ||
      !membership.desired ||
      membership.status !== 'joined'
    ) {
      this.removeRoom(stream.roomId)
      return
    }

    if (!stream.primed) {
      if (stream.queue.length < this.prebufferFrames) {
        return
      }

      stream.primed = true
    }

    stream.processing = true

    try {
      // Em vez de processar apenas um frame por tick,
      // preenchemos antecipadamente a linha temporal do áudio.
      while (
        this.status === 'playing' &&
        this.context &&
        this.streams.get(stream.roomId) === stream &&
        stream.queue.length > 0
      ) {
        const scheduleUntil =
          this.context.currentTime + SCHEDULER_LOOKAHEAD_SECONDS

        // Já temos áudio suficiente agendado.
        if (stream.nextPlaybackTime >= scheduleUntil) {
          break
        }

        const item = stream.queue.shift()

        if (item === undefined) {
          break
        }

        // Frames de silêncio representam intervalos DTX ou perdas.
        if (item === null) {
          this.scheduleSilence(stream)
          continue
        }

        // Inicializa o decoder apenas quando necessário.
        if (!stream.decoder) {
          const decoder = await createLibOpusDecoder()

          // O stream pode ter sido removido durante a inicialização.
          if (
            this.disposed ||
            this.status !== 'playing' ||
            this.streams.get(stream.roomId) !== stream
          ) {
            decoder.dispose()
            break
          }

          stream.decoder = decoder
        } else if (
          (item.flags & OPUS_AUDIO_FLAG_TALKSPURT_START) !== 0
        ) {
          // Reinicializa o estado Opus ao começar uma nova transmissão.
          await stream.decoder.reset()

          if (
            this.status !== 'playing' ||
            this.streams.get(stream.roomId) !== stream
          ) {
            break
          }
        }

        const pcm = stream.decoder.decodeFrame(item.payload)

        this.schedulePcm(stream, pcm)
        this.playedFrames++

        if (
          (item.flags & OPUS_AUDIO_FLAG_TALKSPURT_END) !== 0 &&
          stream.queue.length === 0
        ) {
          stream.primed = false
          break
        }
      }
    } catch (error) {
      this.droppedFrames++

      this.events.emit('error', {
        roomId: stream.roomId,
        error,
      })
    } finally {
      stream.processing = false
      this.publishState()

      // Durante um talkspurt, mantenha o scheduler ativo,
      // mesmo quando a fila estiver momentaneamente vazia.
      // Ele só deve parar quando a transmissão terminar.
      if (!stream.queue.length && !stream.primed) {
        this.stopPump(stream)
      }
    }
  }

  private schedulePcm(
    stream: RoomStream,
    pcm: Float32Array,
  ): void {
    if (!this.context || !stream.gain || pcm.length === 0) return

    const buffer = this.context.createBuffer(
      1,
      pcm.length,
      SAMPLE_RATE,
    )

    const channelData = new Float32Array(pcm.length)
    channelData.set(pcm)

    buffer.copyToChannel(channelData, 0)

    const source = this.context.createBufferSource()
    source.buffer = buffer
    source.connect(stream.gain)

    const startAt = Math.max(
      stream.nextPlaybackTime,
      this.context.currentTime + PLAYBACK_LEAD_SECONDS,
    )

    source.start(startAt)

    stream.nextPlaybackTime =
      startAt + pcm.length / SAMPLE_RATE

    stream.sources.add(source)

    source.onended = () => {
      source.disconnect()
      stream.sources.delete(source)
    }
  }

  private scheduleSilence(stream: RoomStream): void {
    if (!this.context) return

    const startAt = Math.max(
      stream.nextPlaybackTime,
      this.context.currentTime + PLAYBACK_LEAD_SECONDS,
    )

    stream.nextPlaybackTime =
      startAt + FRAME_SAMPLES / SAMPLE_RATE
  }

  private stopSources(stream: RoomStream): void {
    for (const source of stream.sources) {
      try {
        source.stop()
        source.disconnect()
      } catch {
        // Fonte já encerrada.
      }
    }

    stream.sources.clear()
  }

  private removeRoom(roomId: string): void {
    const stream = this.streams.get(roomId)
    if (!stream) return

    this.stopPump(stream)
    this.stopSources(stream)

    stream.decoder?.dispose()
    stream.gain?.disconnect()

    this.streams.delete(roomId)
    this.publishState()
  }

  private publishState(): void {
    if (!this.disposed) {
      this.events.emit('state', this.state)
    }
  }

  private assertActive(): void {
    if (this.disposed) {
      throw new Error('The browser audio player has been disposed.')
    }
  }
}