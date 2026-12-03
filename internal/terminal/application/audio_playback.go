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

func (p *AudioPlayback) PlayPacket(packet []byte) error {
	if len(packet) == 0 {
		return errors.New("audio packet cannot be empty")
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return errors.New("audio playback is closed")
	}

	samples, err := p.decoder.Decode(packet)
	if err != nil {
		return fmt.Errorf("decode audio packet: %w", err)
	}

	return p.output.WritePCM(samples)
}

// PlayPCM envia amostras PCM diretamente à saída.
// Utilizado também para preencher períodos sem áudio recebido.
func (p *AudioPlayback) PlayPCM(samples []int16) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.closed {
		return errors.New("audio playback is closed")
	}

	if len(samples) == 0 {
		return nil
	}

	if err := p.output.WritePCM(samples); err != nil {
		return fmt.Errorf("write PCM audio: %w", err)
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
