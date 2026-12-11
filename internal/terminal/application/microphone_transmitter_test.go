package application

import (
	"context"
	"encoding/binary"
	"errors"
	"testing"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

type fakeMicrophoneInput struct {
	frames  chan []int16
	started bool
	closed  bool
}

func newFakeMicrophoneInput(frames ...[]int16) *fakeMicrophoneInput {
	ch := make(chan []int16, len(frames))

	for _, frame := range frames {
		ch <- frame
	}

	return &fakeMicrophoneInput{frames: ch}
}

func (f *fakeMicrophoneInput) Start() error {
	f.started = true
	return nil
}

func (f *fakeMicrophoneInput) Frames() <-chan []int16 {
	return f.frames
}

func (f *fakeMicrophoneInput) Close() error {
	if !f.closed {
		f.closed = true
		close(f.frames)
	}

	return nil
}

type fakeMicrophoneEncoder struct{}

func (fakeMicrophoneEncoder) Encode(samples []int16) ([]byte, error) {
	if len(samples) == 0 {
		return nil, errors.New("empty PCM")
	}

	payload := make([]byte, 2)
	binary.LittleEndian.PutUint16(payload, uint16(samples[0]))

	return payload, nil
}

type fakeMicrophoneLease struct {
	done chan struct{}
	err  error
}

func newFakeMicrophoneLease() *fakeMicrophoneLease {
	return &fakeMicrophoneLease{
		done: make(chan struct{}),
	}
}

func (f *fakeMicrophoneLease) Done() <-chan struct{} {
	return f.done
}

func (f *fakeMicrophoneLease) Err() error {
	return f.err
}

type fakeMicrophoneSender struct {
	packets [][]byte
}

func (f *fakeMicrophoneSender) SendAudio(
	ctx context.Context,
	packet []byte,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	f.packets = append(f.packets, append([]byte(nil), packet...))
	return nil
}

func TestMicrophoneTransmitterStopsAndFlushes(t *testing.T) {
	input := newFakeMicrophoneInput(
		[]int16{100, 200, 300},
		[]int16{400, 500, 600},
	)

	lease := newFakeMicrophoneLease()
	sender := &fakeMicrophoneSender{}

	transmitter, err := NewMicrophoneTransmitter(
		input,
		fakeMicrophoneEncoder{},
		sender,
		lease,
		"room-test-001",
		960,
		0, // initialSequence
		0, // initialTimestamp
	)
	if err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	close(stop)

	position, err := transmitter.Run(context.Background(), stop)
	if position.Sequence != 2 {
		t.Fatalf("sequence: got %d, want 2", position.Sequence)
	}

	if position.Timestamp != 1920 {
		t.Fatalf("timestamp: got %d, want 1920", position.Timestamp)
	}
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	if !input.started || !input.closed {
		t.Fatal("microphone was not started and closed correctly")
	}

	if len(sender.packets) != 2 {
		t.Fatalf("sent packets: got %d, want 2", len(sender.packets))
	}

	first, err := protocol.DecodeAudioFrame(sender.packets[0])
	if err != nil {
		t.Fatal(err)
	}

	second, err := protocol.DecodeAudioFrame(sender.packets[1])
	if err != nil {
		t.Fatal(err)
	}

	if first.RoomID != "room-test-001" {
		t.Fatalf("first RoomID = %q, want room-test-001", first.RoomID)
	}

	if second.RoomID != "room-test-001" {
		t.Fatalf("second RoomID = %q, want room-test-001", second.RoomID)
	}

	if first.Flags&protocol.AudioFlagTalkspurtStart == 0 {
		t.Fatal("first packet is missing TalkspurtStart")
	}

	if first.Flags&protocol.AudioFlagTalkspurtEnd != 0 {
		t.Fatal("first packet should not have TalkspurtEnd")
	}

	if second.Flags&protocol.AudioFlagTalkspurtEnd == 0 {
		t.Fatal("last packet is missing TalkspurtEnd")
	}

	if second.Sequence != 2 {
		t.Fatalf("last sequence: got %d, want 2", second.Sequence)
	}
}

func TestMicrophoneTransmitterRejectsInactiveLease(t *testing.T) {
	input := newFakeMicrophoneInput()
	lease := newFakeMicrophoneLease()

	lease.err = ErrPTTLeaseExpired
	close(lease.done)

	transmitter, err := NewMicrophoneTransmitter(
		input,
		fakeMicrophoneEncoder{},
		&fakeMicrophoneSender{},
		lease,
		"room-test-001",
		960,
		0, // initialSequence
		0, // initialTimestamp
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = transmitter.Run(context.Background(), make(chan struct{}))
	if !errors.Is(err, ErrAudioLeaseInactive) {
		t.Fatalf("got %v, want ErrAudioLeaseInactive", err)
	}

	if input.started {
		t.Fatal("microphone should not start without an active lease")
	}
}

type fakeDTXEncoder struct {
	packets [][]byte
	index   int
}

func (f *fakeDTXEncoder) Encode(samples []int16) ([]byte, error) {
	if f.index >= len(f.packets) {
		return nil, nil
	}

	packet := f.packets[f.index]
	f.index++

	return append([]byte(nil), packet...), nil
}

func TestMicrophoneTransmitterAdvancesTimestampDuringDTX(t *testing.T) {
	input := newFakeMicrophoneInput(
		[]int16{100, 200},
		[]int16{0, 0},
		[]int16{300, 400},
	)

	lease := newFakeMicrophoneLease()
	sender := &fakeMicrophoneSender{}

	encoder := &fakeDTXEncoder{
		packets: [][]byte{
			{0x11},
			nil, // Frame suprimido pelo DTX.
			{0x22},
		},
	}

	transmitter, err := NewMicrophoneTransmitter(
		input,
		encoder,
		sender,
		lease,
		"room-test-001",
		960,
		0,
		0,
	)
	if err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	close(stop)

	position, err := transmitter.Run(context.Background(), stop)
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	if position.Sequence != 2 {
		t.Fatalf("sequence: got %d, want 2", position.Sequence)
	}

	if position.Timestamp != 2880 {
		t.Fatalf("timestamp: got %d, want 2880", position.Timestamp)
	}

	if position.SuppressedFrames != 1 {
		t.Fatalf(
			"suppressed frames: got %d, want 1",
			position.SuppressedFrames,
		)
	}

	if len(sender.packets) != 2 {
		t.Fatalf("sent packets: got %d, want 2", len(sender.packets))
	}

	first, err := protocol.DecodeAudioFrame(sender.packets[0])
	if err != nil {
		t.Fatal(err)
	}

	second, err := protocol.DecodeAudioFrame(sender.packets[1])
	if err != nil {
		t.Fatal(err)
	}

	if first.Sequence != 1 || second.Sequence != 2 {
		t.Fatalf(
			"unexpected sequences: %d, %d",
			first.Sequence,
			second.Sequence,
		)
	}

	if first.Timestamp != 0 {
		t.Fatalf("first timestamp: got %d, want 0", first.Timestamp)
	}

	if second.Timestamp != 1920 {
		t.Fatalf("second timestamp: got %d, want 1920", second.Timestamp)
	}

	if first.Flags&protocol.AudioFlagTalkspurtStart == 0 ||
		first.Flags&protocol.AudioFlagTalkspurtEnd == 0 {
		t.Fatal("first talkspurt should have start and end flags")
	}

	if second.Flags&protocol.AudioFlagTalkspurtStart == 0 ||
		second.Flags&protocol.AudioFlagTalkspurtEnd == 0 {
		t.Fatal("second talkspurt should have start and end flags")
	}
}

func TestMicrophoneTransmitterSendsShortDTXPackets(t *testing.T) {
	input := newFakeMicrophoneInput(
		[]int16{100},
		[]int16{0},
		[]int16{200},
	)

	lease := newFakeMicrophoneLease()
	sender := &fakeMicrophoneSender{}

	encoder := &fakeDTXEncoder{
		packets: [][]byte{
			{0x11},
			{0x00}, // Pacote CNG de um byte: não deve ser suprimido.
			{0x22},
		},
	}

	transmitter, err := NewMicrophoneTransmitter(
		input,
		encoder,
		sender,
		lease,
		"room-test-001",
		960,
		0,
		0,
	)
	if err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	close(stop)

	position, err := transmitter.Run(context.Background(), stop)
	if err != nil {
		t.Fatal(err)
	}

	if position.Sequence != 3 {
		t.Fatalf("sequence: got %d, want 3", position.Sequence)
	}

	if position.Timestamp != 2880 {
		t.Fatalf("timestamp: got %d, want 2880", position.Timestamp)
	}

	if position.SuppressedFrames != 0 {
		t.Fatalf(
			"suppressed frames: got %d, want 0",
			position.SuppressedFrames,
		)
	}

	if len(sender.packets) != 3 {
		t.Fatalf("sent packets: got %d, want 3", len(sender.packets))
	}

	second, err := protocol.DecodeAudioFrame(sender.packets[1])
	if err != nil {
		t.Fatal(err)
	}

	if len(second.Payload) != 1 {
		t.Fatalf("short packet payload: got %d bytes, want 1", len(second.Payload))
	}

	if second.Timestamp != 960 {
		t.Fatalf("second timestamp: got %d, want 960", second.Timestamp)
	}
}

type fakeDelayedAudioProcessor struct {
	pending [][]int16

	resetCount int
	flushCount int
}

func (f *fakeDelayedAudioProcessor) ProcessFrame(
	input []int16,
) ([]int16, bool, error) {
	// Copia o PCM para não depender da memória do chamador.
	current := append([]int16(nil), input...)

	// Primeiro frame: fica retido.
	if len(f.pending) == 0 {
		f.pending = append(f.pending, current)
		return nil, false, nil
	}

	// Devolve o frame anterior.
	output := f.pending[0]
	f.pending = f.pending[1:]

	// Guarda o frame atual para a próxima chamada.
	f.pending = append(f.pending, current)

	return output, true, nil
}

func (f *fakeDelayedAudioProcessor) Flush() (
	[]int16,
	bool,
	error,
) {
	f.flushCount++

	if len(f.pending) == 0 {
		return nil, false, nil
	}

	output := f.pending[0]
	f.pending = f.pending[1:]

	return output, true, nil
}

func (f *fakeDelayedAudioProcessor) Reset() {
	f.resetCount++
	f.pending = nil
}

func TestMicrophoneTransmitterProcessesDelayedFrames(t *testing.T) {
	input := newFakeMicrophoneInput(
		[]int16{100, 101},
		[]int16{200, 201},
		[]int16{300, 301},
	)

	lease := newFakeMicrophoneLease()
	sender := &fakeMicrophoneSender{}
	processor := &fakeDelayedAudioProcessor{}

	transmitter, err := NewMicrophoneTransmitterWithProcessor(
		input,
		fakeMicrophoneEncoder{},
		processor,
		sender,
		lease,
		"room-test-001",
		960,
		0,
		0,
	)
	if err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	close(stop)

	position, err := transmitter.Run(context.Background(), stop)
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}

	// Os três frames devem ter sido transmitidos.
	if position.Sequence != 3 {
		t.Fatalf("sequence: got %d, want 3", position.Sequence)
	}

	if position.Timestamp != 2880 {
		t.Fatalf("timestamp: got %d, want 2880", position.Timestamp)
	}

	if len(sender.packets) != 3 {
		t.Fatalf("sent packets: got %d, want 3", len(sender.packets))
	}

	// Confirma que o filtro foi inicializado e finalizado.
	if processor.resetCount != 1 {
		t.Fatalf("reset calls: got %d, want 1", processor.resetCount)
	}

	if processor.flushCount != 1 {
		t.Fatalf("flush calls: got %d, want 1", processor.flushCount)
	}

	// Confirma ordem, timestamp, sequência e conteúdo.
	expectedSamples := []int16{100, 200, 300}

	for i, packet := range sender.packets {
		frame, err := protocol.DecodeAudioFrame(packet)
		if err != nil {
			t.Fatalf("decode packet %d: %v", i, err)
		}

		expectedSequence := uint32(i + 1)
		expectedTimestamp := uint32(i * 960)

		if frame.Sequence != expectedSequence {
			t.Errorf(
				"packet %d sequence: got %d, want %d",
				i,
				frame.Sequence,
				expectedSequence,
			)
		}

		if frame.Timestamp != expectedTimestamp {
			t.Errorf(
				"packet %d timestamp: got %d, want %d",
				i,
				frame.Timestamp,
				expectedTimestamp,
			)
		}

		gotSample := int16(binary.LittleEndian.Uint16(frame.Payload))

		if gotSample != expectedSamples[i] {
			t.Errorf(
				"packet %d sample: got %d, want %d",
				i,
				gotSample,
				expectedSamples[i],
			)
		}

		// Somente o primeiro pacote inicia o talkspurt.
		hasStart := frame.Flags&protocol.AudioFlagTalkspurtStart != 0
		if hasStart != (i == 0) {
			t.Errorf("packet %d: unexpected TalkspurtStart", i)
		}

		// Somente o último pacote encerra o talkspurt.
		hasEnd := frame.Flags&protocol.AudioFlagTalkspurtEnd != 0
		if hasEnd != (i == 2) {
			t.Errorf("packet %d: unexpected TalkspurtEnd", i)
		}
	}
}

type fakeConfigurableAudioProcessor struct {
	processOutput []int16
	processReady  bool
	processErr    error

	flushOutput []int16
	flushReady  bool
	flushErr    error
}

func (f *fakeConfigurableAudioProcessor) ProcessFrame(
	input []int16,
) ([]int16, bool, error) {
	output := append([]int16(nil), f.processOutput...)
	return output, f.processReady, f.processErr
}

func (f *fakeConfigurableAudioProcessor) Flush() (
	[]int16,
	bool,
	error,
) {
	output := append([]int16(nil), f.flushOutput...)
	return output, f.flushReady, f.flushErr
}

func (f *fakeConfigurableAudioProcessor) Reset() {}

func TestMicrophoneTransmitterHandlesProcessorFailures(t *testing.T) {
	processErr := errors.New("processor failed")
	flushErr := errors.New("processor flush failed")

	tests := []struct {
		name      string
		processor *fakeConfigurableAudioProcessor
		wantErr   error
	}{
		{
			name: "process error",
			processor: &fakeConfigurableAudioProcessor{
				processErr: processErr,
			},
			wantErr: processErr,
		},
		{
			name: "flush error",
			processor: &fakeConfigurableAudioProcessor{
				flushErr: flushErr,
			},
			wantErr: flushErr,
		},
		{
			name: "output without ready",
			processor: &fakeConfigurableAudioProcessor{
				processOutput: []int16{100, 200},
				processReady:  false,
			},
			wantErr: ErrAudioProcessorContract,
		},
		{
			name: "empty output when ready",
			processor: &fakeConfigurableAudioProcessor{
				processReady: true,
			},
			wantErr: ErrAudioProcessorContract,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := newFakeMicrophoneInput(
				[]int16{100, 200, 300},
			)

			lease := newFakeMicrophoneLease()
			sender := &fakeMicrophoneSender{}

			transmitter, err := NewMicrophoneTransmitterWithProcessor(
				input,
				fakeMicrophoneEncoder{},
				tt.processor,
				sender,
				lease,
				"room-test-001",
				960,
				0,
				0,
			)
			if err != nil {
				t.Fatal(err)
			}

			stop := make(chan struct{})
			close(stop)

			_, err = transmitter.Run(context.Background(), stop)

			if !errors.Is(err, tt.wantErr) {
				t.Fatalf(
					"Run error: got %v, want %v",
					err,
					tt.wantErr,
				)
			}

			if !input.closed {
				t.Fatal("microphone was not closed")
			}

			if len(sender.packets) != 0 {
				t.Fatalf(
					"unexpected packets sent: got %d, want 0",
					len(sender.packets),
				)
			}
		})
	}
}
