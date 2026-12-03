package malgoaudio

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	miniaudio "github.com/gen2brain/malgo"
)

const (
	captureChunkBuffer = 8
	audioFrameBuffer   = 4
)

var (
	ErrInvalidConfig = errors.New("invalid audio capture configuration")
	ErrInputClosed   = errors.New("audio input is closed")
)

type Input struct {
	context *miniaudio.AllocatedContext
	device  *miniaudio.Device

	channels     int
	frameSamples int

	chunks chan []byte
	frames chan []int16

	stop       chan struct{}
	workerDone chan struct{}

	mu        sync.Mutex
	started   bool
	closed    bool
	closeOnce sync.Once
	closeErr  error
}

func NewInput(
	sampleRate int,
	channels int,
	frameSamples int,
) (*Input, error) {
	if sampleRate <= 0 || sampleRate > 384000 {
		return nil, fmt.Errorf("%w: sample rate %d", ErrInvalidConfig, sampleRate)
	}

	if channels != 1 && channels != 2 {
		return nil, fmt.Errorf("%w: channels must be 1 or 2", ErrInvalidConfig)
	}

	if frameSamples <= 0 {
		return nil, fmt.Errorf("%w: frame samples must be positive", ErrInvalidConfig)
	}

	audioContext, err := miniaudio.InitContext(
		nil,
		miniaudio.ContextConfig{},
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("initialize audio context: %w", err)
	}

	config := miniaudio.DefaultDeviceConfig(miniaudio.Capture)
	config.Capture.Format = miniaudio.FormatS16
	config.Capture.Channels = uint32(channels)
	config.SampleRate = uint32(sampleRate)
	config.PeriodSizeInMilliseconds = 10
	config.PerformanceProfile = miniaudio.LowLatency

	deviceCallbacks := miniaudio.DeviceCallbacks{
		Data: func(_, input []byte, frameCount uint32) {
			if len(input) == 0 {
				return
			}

			expectedBytes := int(frameCount) * channels * 2
			if expectedBytes <= 0 || expectedBytes > len(input) {
				return
			}

			// O buffer recebido pertence ao callback do dispositivo.
			// Precisamos copiá-lo antes de retornar.
			chunk := make([]byte, expectedBytes)
			copy(chunk, input[:expectedBytes])

			enqueueLatestChunk(nil, nil) // placeholder
			_ = chunk
		},
	}

	input := &Input{
		context:      audioContext,
		channels:     channels,
		frameSamples: frameSamples,
		chunks:       make(chan []byte, captureChunkBuffer),
		frames:       make(chan []int16, audioFrameBuffer),
		stop:         make(chan struct{}),
		workerDone:   make(chan struct{}),
	}

	deviceCallbacks.Data = func(_, captured []byte, frameCount uint32) {
		if len(captured) == 0 {
			return
		}

		expectedBytes := int(frameCount) * channels * 2
		if expectedBytes <= 0 || expectedBytes > len(captured) {
			return
		}

		chunk := make([]byte, expectedBytes)
		copy(chunk, captured[:expectedBytes])

		enqueueLatestChunk(input.chunks, chunk)
	}

	device, err := miniaudio.InitDevice(
		audioContext.Context,
		config,
		deviceCallbacks,
	)
	if err != nil {
		_ = audioContext.Uninit()
		audioContext.Free()

		return nil, fmt.Errorf("initialize capture device: %w", err)
	}

	input.device = device

	go input.processChunks()

	return input, nil
}

func (i *Input) Start() error {
	i.mu.Lock()
	defer i.mu.Unlock()

	if i.closed {
		return ErrInputClosed
	}

	if i.started {
		return nil
	}

	if err := i.device.Start(); err != nil {
		return fmt.Errorf("start microphone capture: %w", err)
	}

	i.started = true

	return nil
}

func (i *Input) Frames() <-chan []int16 {
	return i.frames
}

func (i *Input) Close() error {
	i.closeOnce.Do(func() {
		i.mu.Lock()
		i.closed = true
		i.mu.Unlock()

		// Interrompe os callbacks do dispositivo antes de encerrar
		// o consumidor dos blocos capturados.
		i.device.Uninit()

		close(i.stop)
		<-i.workerDone

		if err := i.context.Uninit(); err != nil {
			i.closeErr = fmt.Errorf("uninitialize audio context: %w", err)
		}

		i.context.Free()
	})

	return i.closeErr
}

func (i *Input) processChunks() {
	defer close(i.workerDone)
	defer close(i.frames)

	frameSize := i.frameSamples * i.channels
	pending := make([]int16, 0, frameSize*2)

	for {
		select {
		case <-i.stop:
			return

		case chunk := <-i.chunks:
			assemblePCMFrames(
				&pending,
				chunk,
				frameSize,
				i.frames,
			)
		}
	}
}

func enqueueLatestChunk(queue chan []byte, chunk []byte) {
	select {
	case queue <- chunk:
		return
	default:
	}

	// Descarta o bloco mais antigo para priorizar áudio recente.
	select {
	case <-queue:
	default:
	}

	select {
	case queue <- chunk:
	default:
	}
}

func assemblePCMFrames(
	pending *[]int16,
	chunk []byte,
	frameSize int,
	output chan []int16,
) {
	usableBytes := len(chunk) - len(chunk)%2

	for offset := 0; offset < usableBytes; offset += 2 {
		sample := int16(binary.LittleEndian.Uint16(chunk[offset : offset+2]))
		*pending = append(*pending, sample)
	}

	for len(*pending) >= frameSize {
		frame := make([]int16, frameSize)
		copy(frame, (*pending)[:frameSize])

		*pending = (*pending)[frameSize:]

		enqueueLatestFrame(output, frame)
	}

	if len(*pending) == 0 {
		*pending = (*pending)[:0]
	}
}

func enqueueLatestFrame(queue chan []int16, frame []int16) {
	select {
	case queue <- frame:
		return
	default:
	}

	select {
	case <-queue:
	default:
	}

	select {
	case queue <- frame:
	default:
	}
}

var _ ports.AudioInput = (*Input)(nil)
