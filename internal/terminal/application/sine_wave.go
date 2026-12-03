package application

import (
	"errors"
	"fmt"
	"math"
)

type SineWaveGenerator struct {
	frequencyHz  float64
	sampleRate   int
	frameSamples int
	amplitude    float64
	nextSample   uint64
}

func NewSineWaveGenerator(
	frequencyHz float64,
	sampleRate int,
	frameSamples int,
	amplitude float64,
) (*SineWaveGenerator, error) {
	if sampleRate <= 0 {
		return nil, errors.New("sample rate must be positive")
	}

	if frameSamples <= 0 {
		return nil, errors.New("frame sample count must be positive")
	}

	if math.IsNaN(frequencyHz) ||
		math.IsInf(frequencyHz, 0) ||
		frequencyHz <= 0 ||
		frequencyHz >= float64(sampleRate)/2 {
		return nil, fmt.Errorf(
			"frequency must be greater than 0 and below %.0f Hz",
			float64(sampleRate)/2,
		)
	}

	if math.IsNaN(amplitude) ||
		math.IsInf(amplitude, 0) ||
		amplitude <= 0 ||
		amplitude > 1 {
		return nil, errors.New("amplitude must be greater than 0 and at most 1")
	}

	return &SineWaveGenerator{
		frequencyHz:  frequencyHz,
		sampleRate:   sampleRate,
		frameSamples: frameSamples,
		amplitude:    amplitude,
	}, nil
}

// NextFrame gera o próximo bloco PCM mantendo a continuidade de fase
// entre os frames.
func (g *SineWaveGenerator) NextFrame() []int16 {
	samples := make([]int16, g.frameSamples)

	const maxInt16Amplitude = 32767.0

	for i := range samples {
		samplePosition := g.nextSample + uint64(i)

		phase := 2 * math.Pi *
			g.frequencyHz *
			float64(samplePosition) /
			float64(g.sampleRate)

		value := math.Sin(phase) *
			maxInt16Amplitude *
			g.amplitude

		samples[i] = int16(math.Round(value))
	}

	g.nextSample += uint64(g.frameSamples)

	return samples
}
