package application

import (
	"math"
	"testing"
)

func TestSineWaveGeneratorProducesExpectedFrame(t *testing.T) {
	generator, err := NewSineWaveGenerator(
		1000,
		48000,
		960,
		0.25,
	)
	if err != nil {
		t.Fatal(err)
	}

	frame := generator.NextFrame()

	if len(frame) != 960 {
		t.Fatalf("got %d samples, want 960", len(frame))
	}

	var peak int32

	for _, sample := range frame {
		value := int32(sample)

		if value < 0 {
			value = -value
		}

		if value > peak {
			peak = value
		}
	}

	if peak < 8000 || peak > 8200 {
		t.Fatalf("unexpected signal peak: %d", peak)
	}
}

func TestSineWaveGeneratorMaintainsPhaseBetweenFrames(t *testing.T) {
	const (
		frequency    = 440.0
		sampleRate   = 48000
		frameSamples = 960
		amplitude    = 0.5
	)

	generator, err := NewSineWaveGenerator(
		frequency,
		sampleRate,
		frameSamples,
		amplitude,
	)
	if err != nil {
		t.Fatal(err)
	}

	first := generator.NextFrame()
	second := generator.NextFrame()

	expectedPhase := 2 * math.Pi *
		frequency *
		float64(frameSamples) /
		sampleRate

	expected := int16(math.Round(
		math.Sin(expectedPhase) * 32767 * amplitude,
	))

	if second[0] != expected {
		t.Fatalf(
			"phase discontinuity: got %d, want %d",
			second[0],
			expected,
		)
	}

	if len(first) != len(second) {
		t.Fatal("frame sizes differ")
	}
}

func TestSineWaveGeneratorRejectsInvalidFrequency(t *testing.T) {
	tests := []struct {
		name      string
		frequency float64
	}{
		{name: "zero", frequency: 0},
		{name: "negative", frequency: -100},
		{name: "nyquist", frequency: 24000},
		{name: "above nyquist", frequency: 25000},
		{name: "nan", frequency: math.NaN()},
		{name: "infinity", frequency: math.Inf(1)},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := NewSineWaveGenerator(
				test.frequency,
				48000,
				960,
				0.25,
			)

			if err == nil {
				t.Fatal("expected invalid frequency error")
			}
		})
	}
}
