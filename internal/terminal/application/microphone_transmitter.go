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

type AudioTransmitPosition struct {
	Sequence         uint32
	Timestamp        uint32
	SuppressedFrames uint64
}

type MicrophoneTransmitter struct {
	input   ports.AudioInput
	encoder ports.AudioEncoder
	sender  ports.AudioFrameSender
	lease   ports.AudioLeaseGuard

	roomID       string
	frameSamples int

	sequence         uint32
	timestamp        uint32
	suppressedFrames uint64

	pendingPayload   []byte
	pendingTimestamp uint32
	talkspurtOpen    bool
	sentFrames       int
}

func NewMicrophoneTransmitter(
	input ports.AudioInput,
	encoder ports.AudioEncoder,
	sender ports.AudioFrameSender,
	lease ports.AudioLeaseGuard,
	roomID string,
	frameSamples int,
	initialSequence uint32,
	initialTimestamp uint32,
) (*MicrophoneTransmitter, error) {
	if input == nil ||
		encoder == nil ||
		sender == nil ||
		lease == nil ||
		roomID == "" ||
		frameSamples <= 0 {
		return nil, ErrInvalidTransmitter
	}

	return &MicrophoneTransmitter{
		input:        input,
		encoder:      encoder,
		sender:       sender,
		lease:        lease,
		roomID:       roomID,
		frameSamples: frameSamples,
		sequence:     initialSequence,
		timestamp:    initialTimestamp,
	}, nil
}

func (t *MicrophoneTransmitter) Position() AudioTransmitPosition {
	return AudioTransmitPosition{
		Sequence:         t.sequence,
		Timestamp:        t.timestamp,
		SuppressedFrames: t.suppressedFrames,
	}
}

func (t *MicrophoneTransmitter) Run(
	ctx context.Context,
	stop <-chan struct{},
) (AudioTransmitPosition, error) {
	if ctx == nil {
		return t.Position(), ErrInvalidContext
	}

	if stop == nil {
		return t.Position(), ErrInvalidTransmitter
	}

	if err := t.checkLease(); err != nil {
		return t.Position(), err
	}

	if err := t.input.Start(); err != nil {
		_ = t.input.Close()
		return t.Position(), fmt.Errorf("start microphone: %w", err)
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

	sendPending := func(end bool) error {
		if len(t.pendingPayload) == 0 {
			return nil
		}

		if err := ctx.Err(); err != nil {
			return err
		}

		if err := t.checkLease(); err != nil {
			return err
		}

		flags := protocol.AudioFlags(0)

		if !t.talkspurtOpen {
			flags |= protocol.AudioFlagTalkspurtStart
		}

		if end {
			flags |= protocol.AudioFlagTalkspurtEnd
		}

		nextSequence := t.sequence + 1

		packet, err := protocol.EncodeAudioFrame(protocol.AudioFrame{
			RoomID:    t.roomID,
			Flags:     flags,
			Sequence:  nextSequence,
			Timestamp: t.pendingTimestamp,
			Payload:   t.pendingPayload,
		})
		if err != nil {
			return fmt.Errorf("encode audio frame: %w", err)
		}

		if err := t.sender.SendAudio(ctx, packet); err != nil {
			return fmt.Errorf("send audio frame: %w", err)
		}

		t.sequence = nextSequence
		t.sentFrames++

		if end {
			t.talkspurtOpen = false
		} else {
			t.talkspurtOpen = true
		}

		t.pendingPayload = nil

		return nil
	}

	acceptFrame := func(pcm []int16) error {
		if err := t.checkLease(); err != nil {
			return err
		}

		// Capturamos o timestamp deste frame antes de avançar o relógio.
		frameTimestamp := t.timestamp

		// O relógio avança mesmo quando o Opus suprime o frame.
		t.timestamp += uint32(t.frameSamples)

		payload, err := t.encoder.Encode(pcm)
		if err != nil {
			return fmt.Errorf("encode microphone PCM: %w", err)
		}

		// DTX: não existe pacote para transmitir.
		// Finalizamos o talkspurt anterior, se houver.
		if len(payload) == 0 {
			t.suppressedFrames++

			if err := sendPending(true); err != nil {
				return err
			}

			t.talkspurtOpen = false

			return nil
		}

		// Mantemos um pacote pendente para poder identificar
		// corretamente o final de cada talkspurt.
		if len(t.pendingPayload) > 0 {
			if err := sendPending(false); err != nil {
				return err
			}
		}

		// Pacotes Opus curtos, inclusive pacotes CNG de 1 ou 2 bytes,
		// continuam válidos e devem ser transmitidos.
		t.pendingPayload = payload
		t.pendingTimestamp = frameTimestamp

		return nil
	}

	stopAndFlush := func() error {
		closeErr := closeInput()

		for pcm := range frames {
			if err := acceptFrame(pcm); err != nil {
				return errors.Join(closeErr, err)
			}
		}

		flushErr := sendPending(true)

		return errors.Join(closeErr, flushErr)
	}

	for {
		select {
		case <-ctx.Done():
			_ = closeInput()
			return t.Position(), ctx.Err()

		case <-stop:
			err := stopAndFlush()
			return t.Position(), err

		case <-t.lease.Done():
			_ = closeInput()

			if err := t.lease.Err(); err != nil {
				return t.Position(), fmt.Errorf(
					"%w: %v",
					ErrAudioLeaseInactive,
					err,
				)
			}

			return t.Position(), ErrAudioLeaseInactive

		case pcm, ok := <-frames:
			if !ok {
				err := stopAndFlush()
				return t.Position(), err
			}

			if err := acceptFrame(pcm); err != nil {
				_ = closeInput()
				return t.Position(), err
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
