package recording

import (
	"bytes"
	"errors"
	"io"
	"math"
	"testing"

	"github.com/JaderJS/linkptt/pkg/protocol"
	"github.com/thesyncim/gopus"
	"github.com/thesyncim/gopus/container/ogg"
)

func newTestOpusEncoder(t *testing.T) *gopus.Encoder {
	t.Helper()

	encoder, err := gopus.NewEncoder(
		gopus.EncoderConfig{
			SampleRate:  recordingSampleRate,
			Channels:    recordingChannels,
			Application: gopus.ApplicationVoIP,
		},
	)
	if err != nil {
		t.Fatalf("NewEncoder() error = %v", err)
	}

	encoder.SetDTX(false)

	return encoder
}

func encodeTestOpusFrame(
	t *testing.T,
	encoder *gopus.Encoder,
	frequency float64,
) []byte {
	t.Helper()

	frameSamples := encoder.FrameSize()
	pcm := make([]int16, frameSamples)

	for i := range pcm {
		value := 12000 * math.Sin(
			2*math.Pi*frequency*float64(i)/recordingSampleRate,
		)
		pcm[i] = int16(value)
	}

	buffer := make([]byte, 1500)

	n, err := encoder.EncodeInt16(pcm, buffer)
	if err != nil {
		t.Fatalf("EncodeInt16() error = %v", err)
	}

	if n <= 0 {
		t.Fatal("encoder returned an empty packet")
	}

	return bytes.Clone(buffer[:n])
}

func newTestRecordingStream(
	t *testing.T,
) (*OpusRecordingStream, *bytes.Buffer) {
	t.Helper()

	output := &bytes.Buffer{}

	stream, err := NewOpusRecordingStream(output)
	if err != nil {
		t.Fatalf("NewOpusRecordingStream() error = %v", err)
	}

	return stream, output
}

func TestOpusRecordingStreamReconstructsDTXGapAndPreservesDuration(t *testing.T) {
	encoder := newTestOpusEncoder(t)

	firstPayload := encodeTestOpusFrame(t, encoder, 440)
	secondPayload := encodeTestOpusFrame(t, encoder, 880)

	stream, output := newTestRecordingStream(t)

	const (
		firstTimestamp = uint32(10000)
		frameSamples   = uint32(960)
	)

	first := protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  41,
		Timestamp: firstTimestamp,
		Payload:   firstPayload,
	}

	second := protocol.AudioFrame{
		Flags:    protocol.AudioFlagTalkspurtStart,
		Sequence: 42,

		// There is one suppressed 20 ms frame between the two packets.
		Timestamp: firstTimestamp + 2*frameSamples,
		Payload:   secondPayload,
	}

	if err := stream.WriteFrame(first); err != nil {
		t.Fatalf("WriteFrame(first) error = %v", err)
	}

	if err := stream.WriteFrame(second); err != nil {
		t.Fatalf("WriteFrame(second) error = %v", err)
	}

	stats := stream.Stats()

	if stats.PacketsReceived != 2 {
		t.Errorf("packets received = %d, want 2", stats.PacketsReceived)
	}

	if stats.SilenceFramesInserted != 1 {
		t.Errorf(
			"silence frames = %d, want 1",
			stats.SilenceFramesInserted,
		)
	}

	expectedSamples := uint64(3 * frameSamples)

	if stats.AudioSamples != expectedSamples {
		t.Errorf(
			"audio samples = %d, want %d",
			stats.AudioSamples,
			expectedSamples,
		)
	}

	if err := stream.Close(); err != nil {
		t.Fatalf("Close() error = %v", err)
	}

	reader, err := ogg.NewReader(bytes.NewReader(output.Bytes()))
	if err != nil {
		t.Fatalf("ogg.NewReader() error = %v", err)
	}

	decoder, err := gopus.NewDecoder(
		gopus.DefaultDecoderConfig(
			recordingSampleRate,
			recordingChannels,
		),
	)
	if err != nil {
		t.Fatalf("NewDecoder() error = %v", err)
	}

	pcmBuffer := make([]int16, recordingMaxPacket)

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

		packetCount++
		decodedSamples += int64(samples)
		finalGranule = granule
	}

	// Two received packets, one inserted silence frame,
	// and one final encoder-flush packet.
	if packetCount != 4 {
		t.Fatalf("packet count = %d, want 4", packetCount)
	}

	if decodedSamples != int64(4*frameSamples) {
		t.Fatalf(
			"decoded samples including encoder padding = %d, want %d",
			decodedSamples,
			4*frameSamples,
		)
	}

	if finalGranule < uint64(reader.PreSkip()) {
		t.Fatal("final granule is smaller than Ogg Opus pre-skip")
	}

	playbackSamples := finalGranule - uint64(reader.PreSkip())

	if playbackSamples != expectedSamples {
		t.Fatalf(
			"playback samples = %d, want %d",
			playbackSamples,
			expectedSamples,
		)
	}
}

func TestOpusRecordingStreamAcceptsTimestampWraparound(t *testing.T) {
	encoder := newTestOpusEncoder(t)
	payloadA := encodeTestOpusFrame(t, encoder, 440)
	payloadB := encodeTestOpusFrame(t, encoder, 440)

	stream, _ := newTestRecordingStream(t)

	firstTimestamp := ^uint32(0) - 500
	secondTimestamp := firstTimestamp + uint32(stream.frameSamples)

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  10,
		Timestamp: firstTimestamp,
		Payload:   payloadA,
	}); err != nil {
		t.Fatal(err)
	}

	if err := stream.WriteFrame(protocol.AudioFrame{
		Sequence:  11,
		Timestamp: secondTimestamp,
		Payload:   payloadB,
	}); err != nil {
		t.Fatalf("WriteFrame() rejected timestamp wraparound: %v", err)
	}

	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}

	if got := stream.Stats().AudioSamples; got != 1920 {
		t.Fatalf("audio samples = %d, want 1920", got)
	}
}

func TestOpusRecordingStreamRejectsOutOfOrderTimestamp(t *testing.T) {
	encoder := newTestOpusEncoder(t)
	payload := encodeTestOpusFrame(t, encoder, 440)

	stream, _ := newTestRecordingStream(t)

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  1,
		Timestamp: 1000,
		Payload:   payload,
	}); err != nil {
		t.Fatal(err)
	}

	err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  2,
		Timestamp: 1000,
		Payload:   payload,
	})

	if !errors.Is(err, ErrRecordingTimestampOutOfOrder) {
		t.Fatalf(
			"error = %v, want ErrRecordingTimestampOutOfOrder",
			err,
		)
	}

	if closeErr := stream.Close(); !errors.Is(closeErr, ErrRecordingTimestampOutOfOrder) {
		t.Fatalf("Close() error = %v, want original stream error", closeErr)
	}
}

func TestOpusRecordingStreamRejectsMisalignedTimestampGap(t *testing.T) {
	encoder := newTestOpusEncoder(t)
	payload := encodeTestOpusFrame(t, encoder, 440)

	stream, _ := newTestRecordingStream(t)

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  1,
		Timestamp: 1000,
		Payload:   payload,
	}); err != nil {
		t.Fatal(err)
	}

	err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  2,
		Timestamp: 1961,
		Payload:   payload,
	})

	if !errors.Is(err, ErrRecordingTimestampMisaligned) {
		t.Fatalf(
			"error = %v, want ErrRecordingTimestampMisaligned",
			err,
		)
	}
}

func TestOpusRecordingStreamRejectsExcessiveDTXGap(t *testing.T) {
	encoder := newTestOpusEncoder(t)
	payload := encodeTestOpusFrame(t, encoder, 440)

	output := &bytes.Buffer{}

	stream, err := NewOpusRecordingStreamWithConfig(
		output,
		OpusRecordingStreamConfig{
			MaxDTXGapFrames: 1,
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  1,
		Timestamp: 1000,
		Payload:   payload,
	}); err != nil {
		t.Fatal(err)
	}

	err = stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  2,
		Timestamp: 1000 + 3*stream.frameSamples,
		Payload:   payload,
	})

	if !errors.Is(err, ErrRecordingDTXGapTooLarge) {
		t.Fatalf(
			"error = %v, want ErrRecordingDTXGapTooLarge",
			err,
		)
	}
}

func TestOpusRecordingStreamRejectsSequenceGapWithinTalkspurt(t *testing.T) {
	encoder := newTestOpusEncoder(t)
	payload := encodeTestOpusFrame(t, encoder, 440)

	stream, _ := newTestRecordingStream(t)

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  10,
		Timestamp: 1000,
		Payload:   payload,
	}); err != nil {
		t.Fatal(err)
	}

	err := stream.WriteFrame(protocol.AudioFrame{
		Sequence:  12,
		Timestamp: 1960,
		Payload:   payload,
	})

	if !errors.Is(err, ErrRecordingSequenceGap) {
		t.Fatalf(
			"error = %v, want ErrRecordingSequenceGap",
			err,
		)
	}
}

func TestOpusRecordingStreamNewTalkspurtResetsSequenceValidation(t *testing.T) {
	encoder := newTestOpusEncoder(t)
	payloadA := encodeTestOpusFrame(t, encoder, 440)
	payloadB := encodeTestOpusFrame(t, encoder, 880)

	stream, _ := newTestRecordingStream(t)

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  100,
		Timestamp: 1000,
		Payload:   payloadA,
	}); err != nil {
		t.Fatal(err)
	}

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  1,
		Timestamp: 1960,
		Payload:   payloadB,
	}); err != nil {
		t.Fatalf("new talkspurt did not reset sequence validation: %v", err)
	}

	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestOpusRecordingStreamRejectsEmptyPayload(t *testing.T) {
	stream, _ := newTestRecordingStream(t)

	err := stream.WriteFrame(protocol.AudioFrame{
		Sequence:  1,
		Timestamp: 1000,
	})

	if !errors.Is(err, ErrRecordingStreamInvalidFrame) {
		t.Fatalf(
			"error = %v, want ErrRecordingStreamInvalidFrame",
			err,
		)
	}
}

func TestOpusRecordingStreamCloseIsIdempotent(t *testing.T) {
	encoder := newTestOpusEncoder(t)
	payload := encodeTestOpusFrame(t, encoder, 440)

	stream, _ := newTestRecordingStream(t)

	if err := stream.WriteFrame(protocol.AudioFrame{
		Flags:     protocol.AudioFlagTalkspurtStart,
		Sequence:  1,
		Timestamp: 1000,
		Payload:   payload,
	}); err != nil {
		t.Fatal(err)
	}

	if err := stream.Close(); err != nil {
		t.Fatal(err)
	}

	if err := stream.Close(); err != nil {
		t.Fatalf("second Close() error = %v", err)
	}

	err := stream.WriteFrame(protocol.AudioFrame{
		Sequence:  2,
		Timestamp: 1960,
		Payload:   payload,
	})

	if !errors.Is(err, ErrRecordingStreamClosed) {
		t.Fatalf("error = %v, want ErrRecordingStreamClosed", err)
	}
}
