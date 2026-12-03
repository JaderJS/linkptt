package otoaudio

import (
	"encoding/binary"
	"fmt"
	"io"
	"sync"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	oto "github.com/ebitengine/oto/v3"
)

type Output struct {
	context *oto.Context
	player  *oto.Player
	writer  *io.PipeWriter

	channels int

	mu     sync.Mutex
	closed bool
}

func NewOutput(sampleRate, channels int) (*Output, error) {
	if sampleRate <= 0 {
		return nil, fmt.Errorf("invalid sample rate: %d", sampleRate)
	}

	if channels != 1 && channels != 2 {
		return nil, fmt.Errorf("invalid channel count: %d", channels)
	}

	ctx, ready, err := oto.NewContext(&oto.NewContextOptions{
		SampleRate:      sampleRate,
		ChannelCount:    channels,
		Format:          oto.FormatSignedInt16LE,
		ApplicationName: "@LinkPTT/terminal",
	})
	if err != nil {
		return nil, fmt.Errorf("create audio context: %w", err)
	}

	<-ready

	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("initialize audio device: %w", err)
	}

	reader, writer := io.Pipe()

	player := ctx.NewPlayer(reader)
	player.Play()

	return &Output{
		context:  ctx,
		player:   player,
		writer:   writer,
		channels: channels,
	}, nil
}

func (o *Output) WritePCM(samples []int16) error {
	if len(samples) == 0 {
		return nil
	}

	if len(samples)%o.channels != 0 {
		return fmt.Errorf(
			"invalid PCM sample count: %d samples for %d channels",
			len(samples),
			o.channels,
		)
	}

	buffer := make([]byte, len(samples)*2)

	for i, sample := range samples {
		binary.LittleEndian.PutUint16(
			buffer[i*2:],
			uint16(sample),
		)
	}

	o.mu.Lock()
	defer o.mu.Unlock()

	if o.closed {
		return io.ErrClosedPipe
	}

	if _, err := o.writer.Write(buffer); err != nil {
		if playerErr := o.player.Err(); playerErr != nil {
			return fmt.Errorf("audio playback failed: %w", playerErr)
		}

		return fmt.Errorf("write PCM audio: %w", err)
	}

	if err := o.player.Err(); err != nil {
		return fmt.Errorf("audio playback failed: %w", err)
	}

	return nil
}

func (o *Output) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()

	if o.closed {
		return nil
	}

	o.closed = true

	pipeErr := o.writer.Close()
	playerErr := o.player.Close()
	contextErr := o.context.Suspend()

	if pipeErr != nil {
		return pipeErr
	}

	if playerErr != nil {
		return playerErr
	}

	if contextErr != nil {
		return contextErr
	}

	return nil
}

var _ ports.AudioOutput = (*Output)(nil)
