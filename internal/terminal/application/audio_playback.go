package application

import (
	"errors"
	"fmt"
	"sync"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
)

type AudioPlayback struct {
	decoder ports.AudioDecoder
	output  ports.AudioOutput

	mu     sync.Mutex
	closed bool
}

func NewAudioPlayback(
	decoder ports.AudioDecoder,
	output ports.AudioOutput,
) (*AudioPlayback, error) {
	if decoder == nil {
		return nil, errors.New("audio decoder is required")
	}

	if output == nil {
		return nil, errors.New("audio output is required")
	}

	return &AudioPlayback{
		decoder: decoder,
		output:  output,
	}, nil
}

// PlayPacket decodifica um pacote Opus e envia o PCM para a saída de áudio.
// As chamadas são serializadas porque o decoder mantém estado entre frames.
func (p *AudioPlayback) PlayPacket(packet []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return errors.New("audio playback is closed")
	}

	if len(packet) == 0 {
		return errors.New("audio packet cannot be empty")
	}

	samples, err := p.decoder.Decode(packet)
	if err != nil {
		return fmt.Errorf("decode audio packet: %w", err)
	}

	if err := p.output.WritePCM(samples); err != nil {
		return fmt.Errorf("play decoded audio: %w", err)
	}

	return nil
}

func (p *AudioPlayback) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return nil
	}

	p.closed = true

	if err := p.output.Close(); err != nil {
		return fmt.Errorf("close audio output: %w", err)
	}

	return nil
}
