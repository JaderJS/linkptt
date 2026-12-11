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
	input     ports.AudioInput
	encoder   ports.AudioEncoder
	processor ports.AudioProcessor
	sender    ports.AudioFrameSender
	lease     ports.AudioLeaseGuard

	roomID       string
	frameSamples int

	sequence         uint32
	timestamp        uint32
	suppressedFrames uint64

	pendingPayload   []byte
	pendingTimestamp uint32
	talkspurtOpen    bool
	sentFrames       int

	processingTimestamps []uint32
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
	return NewMicrophoneTransmitterWithProcessor(
		input,
		encoder,
		nil,
		sender,
		lease,
		roomID,
		frameSamples,
		initialSequence,
		initialTimestamp,
	)
}

func NewMicrophoneTransmitterWithProcessor(
	input ports.AudioInput,
	encoder ports.AudioEncoder,
	processor ports.AudioProcessor,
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
		processor:    processor,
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

	// Reinicializa o estado do filtro para esta transmissão.
	if t.processor != nil {
		t.processor.Reset()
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

	// Guarda o último pacote Opus para identificar corretamente
	// qual será o último frame da transmissão.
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
		t.talkspurtOpen = !end
		t.pendingPayload = nil

		return nil
	}

	// Codifica um frame PCM que já está pronto para transmissão.
	// Esta função não conhece nem precisa conhecer o filtro.
	encodeFrame := func(pcm []int16, timestamp uint32) error {
		payload, err := t.encoder.Encode(pcm)
		if err != nil {
			return fmt.Errorf("encode microphone PCM: %w", err)
		}

		// O Opus DTX pode suprimir completamente um frame.
		if len(payload) == 0 {
			t.suppressedFrames++

			if err := sendPending(true); err != nil {
				return err
			}

			t.talkspurtOpen = false
			return nil
		}

		// O pacote anterior já pode ser enviado.
		if len(t.pendingPayload) > 0 {
			if err := sendPending(false); err != nil {
				return err
			}
		}

		// Guarda o pacote atual até receber o próximo.
		t.pendingPayload = payload
		t.pendingTimestamp = timestamp

		return nil
	}

	// Timestamps dos frames que entraram no filtro,
	// mas ainda não tiveram seu PCM processado devolvido.
	var pendingTimestamps []uint32

	takeTimestamp := func() (uint32, error) {
		if len(pendingTimestamps) == 0 {
			return 0, ErrAudioProcessorContract
		}

		timestamp := pendingTimestamps[0]

		pendingTimestamps = pendingTimestamps[1:]

		return timestamp, nil
	}

	// Recebe um frame capturado e encaminha para processamento.
	acceptFrame := func(pcm []int16) error {
		if err := t.checkLease(); err != nil {
			return err
		}

		// O timestamp pertence ao áudio original capturado.
		frameTimestamp := t.timestamp

		// Avança o relógio mesmo quando houver DTX.
		t.timestamp += uint32(t.frameSamples)

		// Sem filtro, mantém exatamente o fluxo anterior.
		if t.processor == nil {
			return encodeFrame(pcm, frameTimestamp)
		}

		// Registra o timestamp antes de entregar o frame ao filtro.
		pendingTimestamps = append(
			pendingTimestamps,
			frameTimestamp,
		)

		processed, ready, err := t.processor.ProcessFrame(pcm)
		if err != nil {
			return fmt.Errorf("process microphone PCM: %w", err)
		}

		// O filtro ainda está aguardando amostras para completar
		// seu processamento. Não há nada para codificar agora.
		if !ready {
			if len(processed) != 0 {
				return ErrAudioProcessorContract
			}

			return nil
		}

		// O PCM devolvido corresponde ao frame mais antigo pendente.
		processedTimestamp, err := takeTimestamp()
		if err != nil {
			return err
		}

		if len(processed) == 0 {
			return ErrAudioProcessorContract
		}

		return encodeFrame(processed, processedTimestamp)
	}

	// Recupera o último frame que ficou retido pela latência do filtro.
	flushProcessor := func() error {
		if t.processor == nil {
			return nil
		}

		processed, ready, err := t.processor.Flush()
		if err != nil {
			return fmt.Errorf("flush audio processor: %w", err)
		}

		if !ready {
			if len(processed) != 0 ||
				len(pendingTimestamps) != 0 {
				return ErrAudioProcessorContract
			}

			return nil
		}

		timestamp, err := takeTimestamp()
		if err != nil {
			return err
		}

		if len(processed) == 0 ||
			len(pendingTimestamps) != 0 {
			return ErrAudioProcessorContract
		}

		return encodeFrame(processed, timestamp)
	}

	// Encerramento normal:
	// 1. Para o microfone.
	// 2. Consome os frames que ainda estavam na fila.
	// 3. Recupera o frame retido pelo filtro.
	// 4. Envia o último pacote com TalkspurtEnd.
	stopAndFlush := func() error {
		closeErr := closeInput()

		for pcm := range frames {
			if err := acceptFrame(pcm); err != nil {
				return errors.Join(closeErr, err)
			}
		}

		if err := flushProcessor(); err != nil {
			return errors.Join(closeErr, err)
		}

		flushErr := sendPending(true)

		return errors.Join(closeErr, flushErr)
	}

	// Loop principal da transmissão.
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
