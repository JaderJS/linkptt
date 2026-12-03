package opusaudio

import (
	"math"
	"testing"
)

func TestCodecRoundTripSineWave(t *testing.T) {
	encoder, err := NewDefaultEncoder()
	if err != nil {
		t.Fatalf("create encoder: %v", err)
	}

	decoder, err := NewDefaultDecoder()
	if err != nil {
		t.Fatalf("create decoder: %v", err)
	}

	const (
		frequency = 1000.0
		amplitude = 12000.0
	)

	frameSamples := encoder.FrameSamples()
	pcm := make([]int16, frameSamples)

	for i := range pcm {
		value := amplitude * math.Sin(
			2*math.Pi*frequency*float64(i)/DefaultSampleRate,
		)

		pcm[i] = int16(value)
	}

	packet, err := encoder.Encode(pcm)
	if err != nil {
		t.Fatalf("encode PCM: %v", err)
	}

	if len(packet) == 0 {
		t.Fatal("encoder returned an empty packet")
	}

	decoded, err := decoder.Decode(packet)
	if err != nil {
		t.Fatalf("decode Opus packet: %v", err)
	}

	if len(decoded) != frameSamples {
		t.Fatalf(
			"unexpected decoded sample count: got %d, expected %d",
			len(decoded),
			frameSamples,
		)
	}

	var peak int16

	for _, sample := range decoded {
		abs := sample
		if abs < 0 {
			abs = -abs
		}

		if abs > peak {
			peak = abs
		}
	}

	if peak < 1000 {
		t.Fatalf("decoded signal amplitude too low: peak=%d", peak)
	}

	t.Logf(
		"Opus round-trip successful: %d PCM samples, %d packet bytes, peak=%d",
		len(decoded),
		len(packet),
		peak,
	)
}

func TestEncoderRejectsInvalidFrameSize(t *testing.T) {
	encoder, err := NewDefaultEncoder()
	if err != nil {
		t.Fatal(err)
	}

	pcm := make([]int16, encoder.FrameSamples()-1)

	if _, err := encoder.Encode(pcm); err == nil {
		t.Fatal("expected invalid frame size error")
	}
}

func TestDecoderRejectsEmptyPacket(t *testing.T) {
	decoder, err := NewDefaultDecoder()
	if err != nil {
		t.Fatal(err)
	}

	if _, err := decoder.Decode(nil); err == nil {
		t.Fatal("expected empty packet error")
	}
}
