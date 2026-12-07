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
