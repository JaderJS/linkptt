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

func TestVoiceEncoderHandlesSilenceAndResumesSpeech(t *testing.T) {
	encoder, err := NewVoiceEncoder()
	if err != nil {
		t.Fatalf("create voice encoder: %v", err)
	}

	if !encoder.codec.DTXEnabled() {
		t.Fatal("DTX should be enabled")
	}

	frameSamples := encoder.FrameSamples()

	// Simula 5 segundos de silêncio.
	silence := make([]int16, frameSamples)

	var (
		suppressedFrames int
		shortPackets     int
	)

	for i := 0; i < 250; i++ {
		packet, err := encoder.Encode(silence)
		if err != nil {
			t.Fatalf("encode silence frame %d: %v", i, err)
		}

		switch {
		case len(packet) == 0:
			suppressedFrames++

		case len(packet) <= 2:
			shortPackets++
		}
	}

	t.Logf(
		"Silence: suppressed=%d, short packets=%d",
		suppressedFrames,
		shortPackets,
	)

	// Agora simulamos o retorno da fala.
	speech := make([]int16, frameSamples)

	for i := range speech {
		value := 6000 * math.Sin(
			2*math.Pi*440*float64(i)/48000,
		)
		speech[i] = int16(value)
	}

	emittedPackets := 0

	for i := 0; i < 10; i++ {
		packet, err := encoder.Encode(speech)
		if err != nil {
			t.Fatalf("encode speech frame %d: %v", i, err)
		}

		if len(packet) > 0 {
			emittedPackets++
		}
	}

	if emittedPackets == 0 {
		t.Fatal("encoder did not resume audio transmission")
	}

	t.Logf("Speech: emitted=%d packets", emittedPackets)
}
