package application

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

var ErrInvalidRoomAudioPlayback = errors.New(
	"invalid room audio playback configuration",
)

type RoomAudioDecoderFactory func() (ports.AudioDecoder, error)

// RoomAudioPlayback decodifica e mistura os fluxos de áudio das salas.
type RoomAudioPlayback struct {
	mu sync.Mutex

	decoderFactory RoomAudioDecoderFactory
	output         ports.AudioOutput

	decoders map[string]ports.AudioDecoder
	closed   bool
}

func NewRoomAudioPlayback(
	decoderFactory RoomAudioDecoderFactory,
	output ports.AudioOutput,
) (*RoomAudioPlayback, error) {
	if decoderFactory == nil || output == nil {
		return nil, ErrInvalidRoomAudioPlayback
	}

	return &RoomAudioPlayback{
		decoderFactory: decoderFactory,
		output:         output,
		decoders:       make(map[string]ports.AudioDecoder),
	}, nil
}

// PlayTick decodifica os frames disponíveis, mistura os sinais e escreve
// um único bloco PCM. Quando nenhuma sala possui áudio, escreve silêncio.
func (p *RoomAudioPlayback) PlayTick(
	frames []protocol.AudioFrame,
	silenceSamples int,
) error {
	if p == nil {
		return ErrInvalidRoomAudioPlayback
	}

	if silenceSamples <= 0 {
		return ErrInvalidRoomAudioPlayback
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return errors.New("room audio playback is closed")
	}

	mixed := make([]int64, silenceSamples)
	var playbackErrors []error

	for _, frame := range frames {
		roomID := strings.TrimSpace(frame.RoomID)

		if roomID == "" || roomID != frame.RoomID {
			playbackErrors = append(
				playbackErrors,
				ErrAudioRoomIDRequired,
			)
			continue
		}

		if len(frame.Payload) == 0 {
			// Frame local de silêncio, produzido pelo jitter buffer.
			continue
		}

		// Um novo talkspurt pode pertencer a outro transmissor.
		// Nesse caso, reinicializamos o estado do decoder Opus.
		if frame.Flags&protocol.AudioFlagTalkspurtStart != 0 {
			if err := p.resetDecoderLocked(roomID); err != nil {
				playbackErrors = append(playbackErrors, err)
				continue
			}
		}

		decoder := p.decoders[roomID]

		if decoder == nil {
			if err := p.resetDecoderLocked(roomID); err != nil {
				playbackErrors = append(playbackErrors, err)
				continue
			}

			decoder = p.decoders[roomID]
		}

		samples, err := decoder.Decode(frame.Payload)
		if err != nil {
			playbackErrors = append(
				playbackErrors,
				fmt.Errorf(
					"decode audio from room %s: %w",
					roomID,
					err,
				),
			)
			continue
		}

		if len(samples) > len(mixed) {
			mixed = append(
				mixed,
				make([]int64, len(samples)-len(mixed))...,
			)
		}

		for i, sample := range samples {
			mixed[i] += int64(sample)
		}
	}

	pcm := make([]int16, len(mixed))

	for i, sample := range mixed {
		switch {
		case sample > 32767:
			pcm[i] = 32767

		case sample < -32768:
			pcm[i] = -32768

		default:
			pcm[i] = int16(sample)
		}
	}

	if err := p.output.WritePCM(pcm); err != nil {
		playbackErrors = append(
			playbackErrors,
			fmt.Errorf("write mixed PCM audio: %w", err),
		)
	}

	return errors.Join(playbackErrors...)
}

func (p *RoomAudioPlayback) resetDecoderLocked(roomID string) error {
	decoder, err := p.decoderFactory()
	if err != nil {
		return fmt.Errorf(
			"create Opus decoder for room %s: %w",
			roomID,
			err,
		)
	}

	if decoder == nil {
		return fmt.Errorf(
			"decoder factory returned nil for room %s",
			roomID,
		)
	}

	p.decoders[roomID] = decoder

	return nil
}

// RemoveRoom descarta o estado do decoder de uma sala.
func (p *RoomAudioPlayback) RemoveRoom(roomID string) bool {
	if p == nil {
		return false
	}

	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return false
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if _, exists := p.decoders[roomID]; !exists {
		return false
	}

	delete(p.decoders, roomID)

	return true
}

func (p *RoomAudioPlayback) Close() error {
	if p == nil {
		return nil
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return nil
	}

	p.closed = true
	clear(p.decoders)

	if err := p.output.Close(); err != nil {
		return fmt.Errorf("close room audio output: %w", err)
	}

	return nil
}
