package application

import (
	"errors"
	"reflect"
	"testing"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

type roomPlaybackTestDecoder struct {
	sample int16
	calls  int
	err    error
}

func (d *roomPlaybackTestDecoder) Decode(
	packet []byte,
) ([]int16, error) {
	d.calls++

	if d.err != nil {
		return nil, d.err
	}

	return []int16{d.sample, d.sample}, nil
}

type roomPlaybackTestOutput struct {
	writes     [][]int16
	err        error
	closeCalls int
}

func (o *roomPlaybackTestOutput) WritePCM(samples []int16) error {
	if o.err != nil {
		return o.err
	}

	o.writes = append(
		o.writes,
		append([]int16(nil), samples...),
	)

	return nil
}

func (o *roomPlaybackTestOutput) Close() error {
	o.closeCalls++
	return o.err
}

func newRoomPlaybackFrame(
	roomID string,
	flags protocol.AudioFlags,
) protocol.AudioFrame {
	return protocol.AudioFrame{
		RoomID: roomID,
		Flags:  flags,
		Payload: []byte{
			0x01,
			0x02,
		},
	}
}

func TestRoomAudioPlaybackMixesRooms(t *testing.T) {
	output := &roomPlaybackTestOutput{}

	decoderValues := []int16{1000, 2000}
	created := 0

	factory := func() (ports.AudioDecoder, error) {
		value := decoderValues[created]
		created++

		return &roomPlaybackTestDecoder{
			sample: value,
		}, nil
	}

	playback, err := NewRoomAudioPlayback(factory, output)
	if err != nil {
		t.Fatal(err)
	}

	frames := []protocol.AudioFrame{
		newRoomPlaybackFrame(
			"room-a",
			protocol.AudioFlagTalkspurtStart,
		),
		newRoomPlaybackFrame(
			"room-b",
			protocol.AudioFlagTalkspurtStart,
		),
	}

	if err := playback.PlayTick(frames, 2); err != nil {
		t.Fatal(err)
	}

	if created != 2 {
		t.Fatalf("decoders created: got %d, want 2", created)
	}

	expected := []int16{3000, 3000}

	if len(output.writes) != 1 {
		t.Fatalf("writes: got %d, want 1", len(output.writes))
	}

	if !reflect.DeepEqual(output.writes[0], expected) {
		t.Fatalf("mixed PCM: got %v, want %v", output.writes[0], expected)
	}
}

func TestRoomAudioPlaybackClipsMixedSamples(t *testing.T) {
	output := &roomPlaybackTestOutput{}

	factory := func() (ports.AudioDecoder, error) {
		return &roomPlaybackTestDecoder{
			sample: 20000,
		}, nil
	}

	playback, err := NewRoomAudioPlayback(factory, output)
	if err != nil {
		t.Fatal(err)
	}

	frames := []protocol.AudioFrame{
		newRoomPlaybackFrame("room-a", protocol.AudioFlagTalkspurtStart),
		newRoomPlaybackFrame("room-b", protocol.AudioFlagTalkspurtStart),
	}

	if err := playback.PlayTick(frames, 2); err != nil {
		t.Fatal(err)
	}

	expected := []int16{32767, 32767}

	if !reflect.DeepEqual(output.writes[0], expected) {
		t.Fatalf("PCM: got %v, want %v", output.writes[0], expected)
	}
}

func TestRoomAudioPlaybackResetsDecoderAtTalkspurtStart(t *testing.T) {
	output := &roomPlaybackTestOutput{}

	created := 0

	factory := func() (ports.AudioDecoder, error) {
		created++

		return &roomPlaybackTestDecoder{
			sample: 1000,
		}, nil
	}

	playback, err := NewRoomAudioPlayback(factory, output)
	if err != nil {
		t.Fatal(err)
	}

	frames := []protocol.AudioFrame{
		newRoomPlaybackFrame("room-a", protocol.AudioFlagTalkspurtStart),
	}

	if err := playback.PlayTick(frames, 2); err != nil {
		t.Fatal(err)
	}

	// Mesmo fluxo, sem início de talkspurt: reutiliza o decoder.
	frames[0].Flags = 0

	if err := playback.PlayTick(frames, 2); err != nil {
		t.Fatal(err)
	}

	if created != 1 {
		t.Fatalf("decoders created: got %d, want 1", created)
	}

	// Novo talkspurt: cria outro decoder.
	frames[0].Flags = protocol.AudioFlagTalkspurtStart

	if err := playback.PlayTick(frames, 2); err != nil {
		t.Fatal(err)
	}

	if created != 2 {
		t.Fatalf("decoders created: got %d, want 2", created)
	}
}

func TestRoomAudioPlaybackSkipsSilenceFrames(t *testing.T) {
	output := &roomPlaybackTestOutput{}

	created := 0

	factory := func() (ports.AudioDecoder, error) {
		created++
		return &roomPlaybackTestDecoder{sample: 1000}, nil
	}

	playback, err := NewRoomAudioPlayback(factory, output)
	if err != nil {
		t.Fatal(err)
	}

	frame := protocol.AudioFrame{
		RoomID: "room-a",
		// Payload vazio representa silêncio DTX.
	}

	if err := playback.PlayTick([]protocol.AudioFrame{frame}, 2); err != nil {
		t.Fatal(err)
	}

	if created != 0 {
		t.Fatalf("decoders created: got %d, want 0", created)
	}

	expected := []int16{0, 0}

	if !reflect.DeepEqual(output.writes[0], expected) {
		t.Fatalf("PCM: got %v, want %v", output.writes[0], expected)
	}
}

func TestRoomAudioPlaybackRemoveRoom(t *testing.T) {
	output := &roomPlaybackTestOutput{}

	created := 0

	factory := func() (ports.AudioDecoder, error) {
		created++
		return &roomPlaybackTestDecoder{sample: 1000}, nil
	}

	playback, err := NewRoomAudioPlayback(factory, output)
	if err != nil {
		t.Fatal(err)
	}

	frame := newRoomPlaybackFrame(
		"room-a",
		protocol.AudioFlagTalkspurtStart,
	)

	if err := playback.PlayTick([]protocol.AudioFrame{frame}, 2); err != nil {
		t.Fatal(err)
	}

	if !playback.RemoveRoom("room-a") {
		t.Fatal("expected room-a decoder to be removed")
	}

	frame.Flags = 0

	if err := playback.PlayTick([]protocol.AudioFrame{frame}, 2); err != nil {
		t.Fatal(err)
	}

	if created != 2 {
		t.Fatalf("decoders created: got %d, want 2", created)
	}
}

func TestRoomAudioPlaybackPropagatesDecoderError(t *testing.T) {
	expectedErr := errors.New("decoder failure")
	output := &roomPlaybackTestOutput{}

	factory := func() (ports.AudioDecoder, error) {
		return &roomPlaybackTestDecoder{
			err: expectedErr,
		}, nil
	}

	playback, err := NewRoomAudioPlayback(factory, output)
	if err != nil {
		t.Fatal(err)
	}

	frame := newRoomPlaybackFrame(
		"room-a",
		protocol.AudioFlagTalkspurtStart,
	)

	err = playback.PlayTick([]protocol.AudioFrame{frame}, 2)

	if !errors.Is(err, expectedErr) {
		t.Fatalf("got %v, want %v", err, expectedErr)
	}

	// Mesmo com erro em uma sala, o mixer mantém a saída alimentada.
	if len(output.writes) != 1 {
		t.Fatalf("writes: got %d, want 1", len(output.writes))
	}
}

func TestRoomAudioPlaybackCloseIsIdempotent(t *testing.T) {
	output := &roomPlaybackTestOutput{}

	factory := func() (ports.AudioDecoder, error) {
		return &roomPlaybackTestDecoder{}, nil
	}

	playback, err := NewRoomAudioPlayback(factory, output)
	if err != nil {
		t.Fatal(err)
	}

	if err := playback.Close(); err != nil {
		t.Fatal(err)
	}

	if err := playback.Close(); err != nil {
		t.Fatal(err)
	}

	if output.closeCalls != 1 {
		t.Fatalf("close calls: got %d, want 1", output.closeCalls)
	}

	if err := playback.PlayTick(nil, 960); err == nil {
		t.Fatal("expected error after close")
	}
}
