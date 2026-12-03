package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

var (
	ErrAudioLeaseInactive = errors.New("audio lease is no longer active")
	ErrInvalidTransmitter = errors.New("invalid microphone transmitter configuration")
)

// MicrophoneTransmitter captura PCM, codifica em Opus e transmite os frames.
type MicrophoneTransmitter struct {
	input        ports.AudioInput
	encoder      ports.AudioEncoder
	sender       ports.AudioFrameSender
	lease        ports.AudioLeaseGuard
	frameSamples int
	sequence     uint32
}

func NewMicrophoneTransmitter(
	input ports.AudioInput,
	encoder ports.AudioEncoder,
	sender ports.AudioFrameSender,
	lease ports.AudioLeaseGuard,
	frameSamples int,
	initialSequence uint32,
) (*MicrophoneTransmitter, error) {
	if input == nil ||
		encoder == nil ||
		sender == nil ||
		lease == nil ||
		frameSamples <= 0 {
		return nil, ErrInvalidTransmitter
	}

	return &MicrophoneTransmitter{
		input:        input,
		encoder:      encoder,
		sender:       sender,
		lease:        lease,
		frameSamples: frameSamples,
		sequence:     initialSequence,
	}, nil
}

// Run começa a captura e permanece transmitindo até stop ser fechado,
// o contexto ser cancelado ou o lease deixar de ser válido.
//
// Retorna a última sequência enviada com sucesso.
func (t *MicrophoneTransmitter) Run(
	ctx context.Context,
	stop <-chan struct{},
) (uint32, error) {
	if ctx == nil {
		return t.sequence, ErrInvalidContext
	}

	if stop == nil {
		return t.sequence, ErrInvalidTransmitter
	}

	if err := t.checkLease(); err != nil {
		return t.sequence, err
	}

	if err := t.input.Start(); err != nil {
		_ = t.input.Close()
		return t.sequence, fmt.Errorf("start microphone: %w", err)
	}

	frames := t.input.Frames()

	inputClosed := false

	closeInput := func() error {
		if inputClosed {
			return nil
		}

		inputClosed = true
		return t.input.Close()
	}

	defer closeInput()

	var (
		pendingPayload []byte
		sentFrames     int
	)

	sendPending := func(end bool) error {
		if len(pendingPayload) == 0 {
			return nil
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if err := t.checkLease(); err != nil {
			return err
		}

		flags := protocol.AudioFlags(0)

		if sentFrames == 0 {
			flags |= protocol.AudioFlagTalkspurtStart
		}

		if end {
			flags |= protocol.AudioFlagTalkspurtEnd
		}

		nextSequence := t.sequence + 1

		packet, err := protocol.EncodeAudioFrame(protocol.AudioFrame{
			Flags:     flags,
			Sequence:  nextSequence,
			Timestamp: nextSequence * uint32(t.frameSamples),
			Payload:   pendingPayload,
		})
		if err != nil {
			return fmt.Errorf("encode audio frame: %w", err)
		}

		if err := t.sender.SendAudio(ctx, packet); err != nil {
			return fmt.Errorf("send audio frame: %w", err)
		}

		t.sequence = nextSequence
		sentFrames++
		pendingPayload = nil

		return nil
	}

	acceptFrame := func(pcm []int16) error {
		if err := t.checkLease(); err != nil {
			return err
		}

		payload, err := t.encoder.Encode(pcm)
		if err != nil {
			return fmt.Errorf("encode microphone PCM: %w", err)
		}

		// Conservamos um pacote para identificar corretamente
		// qual será o último frame da transmissão.
		if len(pendingPayload) > 0 {
			if err := sendPending(false); err != nil {
				return err
			}
		}

		pendingPayload = payload

		return nil
	}

	stopAndFlush := func() error {
		closeErr := closeInput()

		// Recupera os frames que já estavam na fila de captura.
		for pcm := range frames {
			if err := acceptFrame(pcm); err != nil {
				return errors.Join(closeErr, err)
			}
		}

		// Finaliza o último pacote com TalkspurtEnd.
		flushErr := sendPending(true)

		return errors.Join(closeErr, flushErr)
	}

	for {
		select {
		case <-ctx.Done():
			_ = closeInput()
			return t.sequence, ctx.Err()

		case <-stop:
			return t.sequence, stopAndFlush()

		case <-t.lease.Done():
			_ = closeInput()

			if err := t.lease.Err(); err != nil {
				return t.sequence, fmt.Errorf(
					"%w: %v",
					ErrAudioLeaseInactive,
					err,
				)
			}

			return t.sequence, ErrAudioLeaseInactive

		case pcm, ok := <-frames:
			if !ok {
				err := stopAndFlush()
				return t.sequence, err
			}

			if err := acceptFrame(pcm); err != nil {
				_ = closeInput()
				return t.sequence, err
			}
		}
	}
}

func (t *MicrophoneTransmitter) checkLease() error {
	select {
	case <-t.lease.Done():
		if err := t.lease.Err(); err != nil {
			return fmt.Errorf("%w: %v", ErrAudioLeaseInactive, err)
		}

		return ErrAudioLeaseInactive

	default:
		return nil
	}
}
