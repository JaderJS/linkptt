package application

import (
	"testing"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

func newTestAudioFrame(
	sequence uint32,
	flags protocol.AudioFlags,
) protocol.AudioFrame {
	return protocol.AudioFrame{
		Sequence:  sequence,
		Timestamp: sequence * DefaultAudioFrameSamples,
		Flags:     flags,
		Payload:   []byte{byte(sequence), 0x01},
	}
}

func TestJitterBufferWaitsForPrebuffer(t *testing.T) {
	buffer, err := NewAudioJitterBuffer(AudioJitterBufferConfig{
		CapacityFrames:  6,
		PrebufferFrames: 3,
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := buffer.Push(newTestAudioFrame(
		1,
		protocol.AudioFlagTalkspurtStart,
	)); err != nil {
		t.Fatal(err)
	}

	if err := buffer.Push(newTestAudioFrame(2, 0)); err != nil {
		t.Fatal(err)
	}

	if _, ok := buffer.Pop(); ok {
		t.Fatal("buffer should wait for three frames")
	}

	if err := buffer.Push(newTestAudioFrame(3, 0)); err != nil {
		t.Fatal(err)
	}

	if !buffer.Ready() {
		t.Fatal("buffer should be ready")
	}

	frame, ok := buffer.Pop()
	if !ok {
		t.Fatal("expected first frame")
	}

	if frame.Sequence != 1 {
		t.Fatalf("got sequence %d, want 1", frame.Sequence)
	}
}

func TestJitterBufferPreservesFrameOrder(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	frames := []protocol.AudioFrame{
		newTestAudioFrame(1, protocol.AudioFlagTalkspurtStart),
		newTestAudioFrame(2, 0),
		newTestAudioFrame(3, protocol.AudioFlagTalkspurtEnd),
	}

	for _, frame := range frames {
		if err := buffer.Push(frame); err != nil {
			t.Fatal(err)
		}
	}

	for expected := uint32(1); expected <= 3; expected++ {
		frame, ok := buffer.Pop()
		if !ok {
			t.Fatalf("expected frame %d", expected)
		}

		if frame.Sequence != expected {
			t.Fatalf(
				"got sequence %d, want %d",
				frame.Sequence,
				expected,
			)
		}
	}

	if buffer.Ready() {
		t.Fatal("buffer should stop after TalkspurtEnd")
	}
}

func TestJitterBufferDropsOldestWhenFull(t *testing.T) {
	buffer, err := NewAudioJitterBuffer(AudioJitterBufferConfig{
		CapacityFrames:  2,
		PrebufferFrames: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	for sequence := uint32(1); sequence <= 3; sequence++ {
		flags := protocol.AudioFlags(0)
		if sequence == 1 {
			flags = protocol.AudioFlagTalkspurtStart
		}

		if err := buffer.Push(newTestAudioFrame(sequence, flags)); err != nil {
			t.Fatal(err)
		}
	}

	frame, ok := buffer.Pop()
	if !ok {
		t.Fatal("expected a frame")
	}

	if frame.Sequence != 2 {
		t.Fatalf("got sequence %d, want 2", frame.Sequence)
	}

	stats := buffer.Stats()

	if stats.FramesDropped != 1 {
		t.Fatalf("dropped: got %d, want 1", stats.FramesDropped)
	}
}

func TestJitterBufferTracksLostFrames(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	frames := []protocol.AudioFrame{
		newTestAudioFrame(10, protocol.AudioFlagTalkspurtStart),
		newTestAudioFrame(12, 0),
		newTestAudioFrame(13, 0),
	}

	for _, frame := range frames {
		if err := buffer.Push(frame); err != nil {
			t.Fatal(err)
		}
	}

	stats := buffer.Stats()

	if stats.FramesLost != 1 {
		t.Fatalf("lost: got %d, want 1", stats.FramesLost)
	}
}

func TestJitterBufferDropsDuplicateAndOutOfOrderFrames(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	frames := []protocol.AudioFrame{
		newTestAudioFrame(10, protocol.AudioFlagTalkspurtStart),
		newTestAudioFrame(11, 0),
		newTestAudioFrame(11, 0),
		newTestAudioFrame(9, 0),
		newTestAudioFrame(12, protocol.AudioFlagTalkspurtEnd),
	}

	for _, frame := range frames {
		if err := buffer.Push(frame); err != nil {
			t.Fatal(err)
		}
	}

	stats := buffer.Stats()

	if stats.DuplicateFrames != 1 {
		t.Fatalf("duplicates: got %d, want 1", stats.DuplicateFrames)
	}

	if stats.OutOfOrderFrames != 1 {
		t.Fatalf("out of order: got %d, want 1", stats.OutOfOrderFrames)
	}

	if stats.BufferedFrames != 3 {
		t.Fatalf("buffered: got %d, want 3", stats.BufferedFrames)
	}
}

func TestJitterBufferResetsSequenceAtNewTalkspurt(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	frames := []protocol.AudioFrame{
		newTestAudioFrame(100, protocol.AudioFlagTalkspurtStart),
		newTestAudioFrame(101, protocol.AudioFlagTalkspurtEnd),
		newTestAudioFrame(1, protocol.AudioFlagTalkspurtStart),
		newTestAudioFrame(2, protocol.AudioFlagTalkspurtEnd),
	}

	for _, frame := range frames {
		if err := buffer.Push(frame); err != nil {
			t.Fatal(err)
		}
	}

	stats := buffer.Stats()

	if stats.OutOfOrderFrames != 0 {
		t.Fatalf("unexpected out of order frames: %d", stats.OutOfOrderFrames)
	}
}

func TestJitterBufferFlushesShortTalkspurt(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	if err := buffer.Push(newTestAudioFrame(
		1,
		protocol.AudioFlagTalkspurtStart,
	)); err != nil {
		t.Fatal(err)
	}

	if buffer.Ready() {
		t.Fatal("buffer should not be primed yet")
	}

	buffer.Flush()

	if !buffer.Ready() {
		t.Fatal("buffer should be ready after flush")
	}

	if _, ok := buffer.Pop(); !ok {
		t.Fatal("expected remaining frame after flush")
	}
}

func TestJitterBufferRejectsEmptyPayload(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	err := buffer.Push(protocol.AudioFrame{
		Sequence: 1,
	})

	if err == nil {
		t.Fatal("expected empty payload error")
	}
}

func TestJitterBufferHandlesSequenceWraparound(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	frames := []protocol.AudioFrame{
		newTestAudioFrame(^uint32(0), protocol.AudioFlagTalkspurtStart),
		newTestAudioFrame(0, 0),
		newTestAudioFrame(1, protocol.AudioFlagTalkspurtEnd),
	}

	for _, frame := range frames {
		if err := buffer.Push(frame); err != nil {
			t.Fatal(err)
		}
	}

	stats := buffer.Stats()

	if stats.FramesLost != 0 {
		t.Fatalf("unexpected lost frames: %d", stats.FramesLost)
	}

	if stats.OutOfOrderFrames != 0 {
		t.Fatalf("unexpected out of order frames: %d", stats.OutOfOrderFrames)
	}
}

func TestJitterBufferInsertsSilenceForDTXGap(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	first := protocol.AudioFrame{
		Sequence:  1,
		Timestamp: 960,
		Flags:     protocol.AudioFlagTalkspurtStart,
		Payload:   []byte{0x11},
	}

	second := protocol.AudioFrame{
		Sequence:  2,
		Timestamp: 3840,
		Flags:     protocol.AudioFlagTalkspurtStart,
		Payload:   []byte{0x22},
	}

	if err := buffer.Push(first); err != nil {
		t.Fatal(err)
	}

	if err := buffer.Push(second); err != nil {
		t.Fatal(err)
	}

	// Primeiro pacote real.
	frame, ok := buffer.Pop()
	if !ok || len(frame.Payload) == 0 {
		t.Fatal("expected first audio frame")
	}

	// Dois intervalos de 20 ms omitidos pelo DTX.
	for i, expectedTimestamp := range []uint32{1920, 2880} {
		frame, ok := buffer.Pop()
		if !ok {
			t.Fatalf("expected silence frame %d", i+1)
		}

		if len(frame.Payload) != 0 {
			t.Fatalf("frame %d should represent local silence", i+1)
		}

		if frame.Timestamp != expectedTimestamp {
			t.Fatalf(
				"silence timestamp: got %d, want %d",
				frame.Timestamp,
				expectedTimestamp,
			)
		}
	}

	// Próximo pacote real.
	frame, ok = buffer.Pop()
	if !ok || len(frame.Payload) == 0 {
		t.Fatal("expected second audio frame")
	}

	if frame.Timestamp != 3840 {
		t.Fatalf("timestamp: got %d, want 3840", frame.Timestamp)
	}

	stats := buffer.Stats()

	if stats.DTXFrames != 2 {
		t.Fatalf("DTX frames: got %d, want 2", stats.DTXFrames)
	}

	if stats.FramesLost != 0 {
		t.Fatalf("lost frames: got %d, want 0", stats.FramesLost)
	}

	if stats.SilenceFramesPlayed != 2 {
		t.Fatalf(
			"silence frames played: got %d, want 2",
			stats.SilenceFramesPlayed,
		)
	}
}

func TestJitterBufferSeparatesNetworkLossFromDTX(t *testing.T) {
	buffer := NewDefaultAudioJitterBuffer()

	first := protocol.AudioFrame{
		Sequence:  1,
		Timestamp: 960,
		Flags:     protocol.AudioFlagTalkspurtStart,
		Payload:   []byte{0x11},
	}

	second := protocol.AudioFrame{
		Sequence:  3,
		Timestamp: 3840,
		Payload:   []byte{0x22},
	}

	if err := buffer.Push(first); err != nil {
		t.Fatal(err)
	}

	if err := buffer.Push(second); err != nil {
		t.Fatal(err)
	}

	stats := buffer.Stats()

	// Um pacote enviado foi perdido na sequência.
	if stats.FramesLost != 1 {
		t.Fatalf("lost: got %d, want 1", stats.FramesLost)
	}

	// O intervalo tem dois frames, um perdido e outro suprimido pelo DTX.
	if stats.DTXFrames != 1 {
		t.Fatalf("DTX: got %d, want 1", stats.DTXFrames)
	}

	if stats.BufferedFrames != 4 {
		t.Fatalf("buffered: got %d, want 4", stats.BufferedFrames)
	}
}

func TestJitterBufferBoundsLongDTXGap(t *testing.T) {
	buffer, err := NewAudioJitterBuffer(AudioJitterBufferConfig{
		CapacityFrames:  4,
		PrebufferFrames: 1,
		FrameSamples:    960,
	})
	if err != nil {
		t.Fatal(err)
	}

	first := protocol.AudioFrame{
		Sequence:  1,
		Timestamp: 960,
		Flags:     protocol.AudioFlagTalkspurtStart,
		Payload:   []byte{0x11},
	}

	second := protocol.AudioFrame{
		Sequence:  2,
		Timestamp: 1920 + 1000*960,
		Flags:     protocol.AudioFlagTalkspurtStart,
		Payload:   []byte{0x22},
	}

	if err := buffer.Push(first); err != nil {
		t.Fatal(err)
	}

	if err := buffer.Push(second); err != nil {
		t.Fatal(err)
	}

	stats := buffer.Stats()

	if stats.BufferedFrames > 4 {
		t.Fatalf(
			"buffer exceeded capacity: got %d, maximum 4",
			stats.BufferedFrames,
		)
	}

	if stats.DTXFrames != 1000 {
		t.Fatalf("DTX frames: got %d, want 1000", stats.DTXFrames)
	}
}
