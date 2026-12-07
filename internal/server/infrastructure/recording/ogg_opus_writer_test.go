package recording

import (
	"bytes"
	"errors"
	"io"
	"math"
	"testing"

	"github.com/thesyncim/gopus"
	"github.com/thesyncim/gopus/container/ogg"
)

func TestOggOpusWriterRoundTripPreservesDuration(t *testing.T) {
	var output bytes.Buffer

	writer, err := NewOggOpusWriter(&output)
	if err != nil {
		t.Fatalf("NewOggOpusWriter() error = %v", err)
	}

	const frameCount = 5

	frameSamples := writer.FrameSamples()
	if frameSamples != 960 {
		t.Fatalf("frame samples = %d, want 960", frameSamples)
	}

	for frameIndex := range frameCount {
		pcm := make([]int16, frameSamples)

		for i := range pcm {
			position := float64(frameIndex*frameSamples+i) / defaultSampleRate
			sample := 12000 * math.Sin(2*math.Pi*440*position)
			pcm[i] = int16(sample)
		}

		if err := writer.WriteFrame(pcm); err != nil {
			t.Fatalf("WriteFrame(%d) error = %v", frameIndex, err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reader, err := ogg.NewReader(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatalf("ogg.NewReader() error = %v", err)
	}

	if reader.SampleRate() != defaultSampleRate {
		t.Fatalf(
			"sample rate = %d, want %d",
			reader.SampleRate(),
			defaultSampleRate,
		)
	}

	if reader.Channels() != defaultChannels {
		t.Fatalf(
			"channels = %d, want %d",
			reader.Channels(),
			defaultChannels,
		)
	}

	decoder, err := gopus.NewDecoder(
		gopus.DefaultDecoderConfig(
			defaultSampleRate,
			defaultChannels,
		),
	)
	if err != nil {
		t.Fatalf("NewDecoder() error = %v", err)
	}

	pcmBuffer := make([]int16, 5760)
	var (
		packetCount    int
		decodedSamples int64
		finalGranule   uint64
	)

	for {
		packet, granule, err := reader.ReadPacket()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("ReadPacket() error = %v", err)
		}

		samples, err := decoder.DecodeInt16(packet, pcmBuffer)
		if err != nil {
			t.Fatalf("DecodeInt16() error = %v", err)
		}

		if samples <= 0 {
			t.Fatalf("decoded samples = %d, want positive value", samples)
		}

		packetCount++
		decodedSamples += int64(samples)
		finalGranule = granule
	}

	if packetCount != frameCount+1 {
		t.Fatalf(
			"packet count = %d, want %d (including encoder flush)",
			packetCount,
			frameCount+1,
		)
	}

	expectedInputSamples := int64(frameCount * frameSamples)

	if got := finalGranule - uint64(reader.PreSkip()); got != uint64(expectedInputSamples) {
		t.Fatalf(
			"playback samples = %d, want %d",
			got,
			expectedInputSamples,
		)
	}

	if decodedSamples != int64((frameCount+1)*frameSamples) {
		t.Fatalf(
			"decoded samples including padding = %d, want %d",
			decodedSamples,
			(frameCount+1)*frameSamples,
		)
	}
}

func TestOggOpusWriterRejectsInvalidFrameSize(t *testing.T) {
	var output bytes.Buffer

	writer, err := NewOggOpusWriter(&output)
	if err != nil {
		t.Fatal(err)
	}

	err = writer.WriteFrame(make([]int16, writer.FrameSamples()-1))

	if !errors.Is(err, ErrInvalidPCMFrame) {
		t.Fatalf("error = %v, want ErrInvalidPCMFrame", err)
	}

	if closeErr := writer.Close(); closeErr == nil {
		t.Fatal("Close() should report the failed writer")
	}
}

func TestOggOpusWriterRejectsEmptyStream(t *testing.T) {
	var output bytes.Buffer

	writer, err := NewOggOpusWriter(&output)
	if err != nil {
		t.Fatal(err)
	}

	err = writer.Close()

	if !errors.Is(err, ErrOggOpusWriterNoFrames) {
		t.Fatalf(
			"error = %v, want ErrOggOpusWriterNoFrames",
			err,
		)
	}
}

func TestOggOpusWriterRejectsWriteAfterClose(t *testing.T) {
	var output bytes.Buffer

	writer, err := NewOggOpusWriter(&output)
	if err != nil {
		t.Fatal(err)
	}

	pcm := make([]int16, writer.FrameSamples())

	if err := writer.WriteFrame(pcm); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	err = writer.WriteFrame(pcm)

	if !errors.Is(err, ErrOggOpusWriterClosed) {
		t.Fatalf(
			"error = %v, want ErrOggOpusWriterClosed",
			err,
		)
	}
}

func TestOggOpusWriterCloseIsIdempotent(t *testing.T) {
	var output bytes.Buffer

	writer, err := NewOggOpusWriter(&output)
	if err != nil {
		t.Fatal(err)
	}

	if err := writer.WriteFrame(make([]int16, writer.FrameSamples())); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}
}

func TestNewOggOpusWriterRejectsNilDestination(t *testing.T) {
	_, err := NewOggOpusWriter(nil)

	if !errors.Is(err, ErrInvalidOggOpusWriter) {
		t.Fatalf(
			"error = %v, want ErrInvalidOggOpusWriter",
			err,
		)
	}
}
