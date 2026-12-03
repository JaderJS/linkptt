package application

import (
	"bytes"
	"errors"
	"sync"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

const (
	DefaultJitterBufferCapacity = 12
	DefaultJitterPrebuffer      = 3
	DefaultAudioFrameSamples    = 960
)

var (
	ErrInvalidJitterBufferConfig = errors.New(
		"invalid audio jitter buffer configuration",
	)

	ErrInvalidJitterBufferFrame = errors.New(
		"invalid audio frame for jitter buffer",
	)
)

type AudioJitterBufferConfig struct {
	CapacityFrames  int
	PrebufferFrames int
	FrameSamples    uint32
}

type AudioJitterBufferStats struct {
	FramesReceived      uint64
	FramesPlayed        uint64
	FramesDropped       uint64
	FramesLost          uint64
	DTXFrames           uint64
	SilenceFramesPlayed uint64
	DuplicateFrames     uint64
	OutOfOrderFrames    uint64
	BufferUnderruns     uint64
	BufferedFrames      int
}

type AudioJitterBuffer struct {
	mu sync.Mutex

	capacityFrames  int
	prebufferFrames int
	frameSamples    uint32

	queue  []protocol.AudioFrame
	primed bool

	lastSequence    uint32
	hasLastSequence bool

	lastTimestamp    uint32
	hasLastTimestamp bool

	stats AudioJitterBufferStats
}

func NewAudioJitterBuffer(
	config AudioJitterBufferConfig,
) (*AudioJitterBuffer, error) {
	if config.FrameSamples == 0 {
		config.FrameSamples = DefaultAudioFrameSamples
	}

	if config.CapacityFrames <= 0 ||
		config.PrebufferFrames <= 0 ||
		config.PrebufferFrames > config.CapacityFrames ||
		config.FrameSamples == 0 {
		return nil, ErrInvalidJitterBufferConfig
	}

	return &AudioJitterBuffer{
		capacityFrames:  config.CapacityFrames,
		prebufferFrames: config.PrebufferFrames,
		frameSamples:    config.FrameSamples,
		queue:           make([]protocol.AudioFrame, 0, config.CapacityFrames),
	}, nil
}

func NewDefaultAudioJitterBuffer() *AudioJitterBuffer {
	buffer, _ := NewAudioJitterBuffer(AudioJitterBufferConfig{
		CapacityFrames:  DefaultJitterBufferCapacity,
		PrebufferFrames: DefaultJitterPrebuffer,
		FrameSamples:    DefaultAudioFrameSamples,
	})

	return buffer
}

// Push adiciona um pacote recebido.
//
// Intervalos de timestamp sem pacotes são representados por frames locais
// de silêncio. Esses frames têm Payload vazio e nunca são enviados pela rede.
func (b *AudioJitterBuffer) Push(frame protocol.AudioFrame) error {
	if len(frame.Payload) == 0 {
		return ErrInvalidJitterBufferFrame
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	b.stats.FramesReceived++

	newTalkspurt := frame.Flags&protocol.AudioFlagTalkspurtStart != 0

	var sequenceGap uint32

	if newTalkspurt {
		b.hasLastSequence = false
	}

	if b.hasLastSequence {
		delta := frame.Sequence - b.lastSequence

		switch {
		case delta == 0:
			b.stats.DuplicateFrames++
			return nil

		case delta >= 1<<31:
			b.stats.OutOfOrderFrames++
			return nil

		case delta > 1:
			sequenceGap = delta - 1
			b.stats.FramesLost += uint64(sequenceGap)
		}
	}

	if b.hasLastTimestamp {
		expectedTimestamp := b.lastTimestamp + b.frameSamples
		timestampGap := frame.Timestamp - expectedTimestamp

		switch {
		case timestampGap == 0:
			// Frames consecutivos.

		case timestampGap < 1<<31:
			// Timestamp avançou. Verificamos quantos frames
			// PCM foram omitidos durante esse intervalo.
			if timestampGap%b.frameSamples == 0 {
				missingFrames := timestampGap / b.frameSamples

				if missingFrames > 0 {
					// Frames perdidos na sequência não são DTX.
					// Os demais representam frames intencionalmente omitidos.
					if missingFrames > sequenceGap {
						b.stats.DTXFrames += uint64(
							missingFrames - sequenceGap,
						)
					}

					b.enqueueSilenceLocked(
						expectedTimestamp,
						missingFrames,
					)
				}
			}

		default:
			// Timestamp retrocedeu. Isso é permitido quando
			// começa um novo talkspurt, por exemplo, com outro transmissor.
			if !newTalkspurt {
				b.stats.OutOfOrderFrames++
				return nil
			}
		}
	}

	b.lastSequence = frame.Sequence
	b.hasLastSequence = true

	b.lastTimestamp = frame.Timestamp
	b.hasLastTimestamp = true

	frame.Payload = bytes.Clone(frame.Payload)
	b.enqueueLocked(frame)

	if len(b.queue) >= b.prebufferFrames ||
		frame.Flags&protocol.AudioFlagTalkspurtEnd != 0 {
		b.primed = true
	}

	return nil
}

// enqueueSilenceLocked cria posições locais de silêncio na linha temporal.
func (b *AudioJitterBuffer) enqueueSilenceLocked(
	firstTimestamp uint32,
	count uint32,
) {
	// Limitamos a quantidade de silêncio enfileirada para nunca
	// acumular grandes intervalos de silêncio antigo.
	maxFrames := uint32(b.capacityFrames)

	if count > maxFrames {
		b.stats.FramesDropped += uint64(len(b.queue))

		clear(b.queue)
		b.queue = b.queue[:0]

		skippedFrames := count - maxFrames
		firstTimestamp += skippedFrames * b.frameSamples
		count = maxFrames
	}

	for i := uint32(0); i < count; i++ {
		frame := protocol.AudioFrame{
			Timestamp: firstTimestamp + i*b.frameSamples,
			Payload:   nil,
		}

		b.enqueueLocked(frame)
	}
}

func (b *AudioJitterBuffer) enqueueLocked(frame protocol.AudioFrame) {
	if len(b.queue) >= b.capacityFrames {
		b.queue[0] = protocol.AudioFrame{}
		b.queue = b.queue[1:]
		b.stats.FramesDropped++
	}

	b.queue = append(b.queue, frame)
}

// Pop entrega o próximo frame quando o buffer já atingiu o pré-buffer.
//
// Um frame com Payload vazio representa silêncio sintetizado localmente.
func (b *AudioJitterBuffer) Pop() (protocol.AudioFrame, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if !b.primed {
		return protocol.AudioFrame{}, false
	}

	if len(b.queue) == 0 {
		b.primed = false
		b.stats.BufferUnderruns++

		return protocol.AudioFrame{}, false
	}

	frame := b.queue[0]

	b.queue[0] = protocol.AudioFrame{}
	b.queue = b.queue[1:]

	if len(frame.Payload) == 0 {
		b.stats.SilenceFramesPlayed++
	} else {
		b.stats.FramesPlayed++
	}

	if frame.Flags&protocol.AudioFlagTalkspurtEnd != 0 &&
		len(b.queue) == 0 {
		b.primed = false
	}

	return frame, true
}

func (b *AudioJitterBuffer) Flush() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if len(b.queue) > 0 {
		b.primed = true
	}
}

func (b *AudioJitterBuffer) Ready() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	return b.primed
}

func (b *AudioJitterBuffer) Stats() AudioJitterBufferStats {
	b.mu.Lock()
	defer b.mu.Unlock()

	stats := b.stats
	stats.BufferedFrames = len(b.queue)

	return stats
}
