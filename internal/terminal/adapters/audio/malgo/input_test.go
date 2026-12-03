package malgoaudio

import (
	"encoding/binary"
	"reflect"
	"testing"
)

func encodeSamples(samples ...int16) []byte {
	data := make([]byte, len(samples)*2)

	for i, sample := range samples {
		binary.LittleEndian.PutUint16(
			data[i*2:],
			uint16(sample),
		)
	}

	return data
}

func TestAssemblePCMFramesAcrossChunks(t *testing.T) {
	output := make(chan []int16, 4)
	pending := make([]int16, 0, 8)

	assemblePCMFrames(
		&pending,
		encodeSamples(1, 2, 3),
		4,
		output,
	)

	if len(output) != 0 {
		t.Fatal("unexpected frame before enough samples")
	}

	assemblePCMFrames(
		&pending,
		encodeSamples(4, 5, 6),
		4,
		output,
	)

	first := <-output

	if !reflect.DeepEqual(first, []int16{1, 2, 3, 4}) {
		t.Fatalf("first frame: got %v", first)
	}

	assemblePCMFrames(
		&pending,
		encodeSamples(7, 8),
		4,
		output,
	)

	second := <-output

	if !reflect.DeepEqual(second, []int16{5, 6, 7, 8}) {
		t.Fatalf("second frame: got %v", second)
	}
}

func TestAssemblePCMFramesPreservesStereoInterleaving(t *testing.T) {
	output := make(chan []int16, 1)
	pending := make([]int16, 0, 8)

	assemblePCMFrames(
		&pending,
		encodeSamples(10, 20, 30, 40),
		4,
		output,
	)

	frame := <-output

	expected := []int16{10, 20, 30, 40}

	if !reflect.DeepEqual(frame, expected) {
		t.Fatalf("got %v, want %v", frame, expected)
	}
}

func TestEnqueueLatestFrameDropsOldest(t *testing.T) {
	queue := make(chan []int16, 1)

	enqueueLatestFrame(queue, []int16{1})
	enqueueLatestFrame(queue, []int16{2})

	frame := <-queue

	if !reflect.DeepEqual(frame, []int16{2}) {
		t.Fatalf("got %v, want newest frame [2]", frame)
	}
}

func TestNewInputRejectsInvalidConfiguration(t *testing.T) {
	tests := []struct {
		name         string
		sampleRate   int
		channels     int
		frameSamples int
	}{
		{name: "invalid rate", sampleRate: 0, channels: 1, frameSamples: 960},
		{name: "invalid channels", sampleRate: 48000, channels: 3, frameSamples: 960},
		{name: "invalid frame size", sampleRate: 48000, channels: 1, frameSamples: 0},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewInput(
				test.sampleRate,
				test.channels,
				test.frameSamples,
			)

			if err == nil {
				t.Fatal("expected invalid configuration error")
			}
		})
	}
}
