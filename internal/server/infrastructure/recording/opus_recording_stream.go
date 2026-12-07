package recording

import (
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/JaderJS/linkptt/pkg/protocol"
	"github.com/thesyncim/gopus"
)

const (
	recordingSampleRate           = 48000
	recordingChannels             = 1
	recordingMaxPacket            = 5760
	defaultMaxDTXGapFrames uint32 = 1500 // 30 segundos a 20 ms por frame.
)

var (
	ErrRecordingStreamClosed = errors.New(
		"recording: Opus recording stream is closed",
	)

	ErrRecordingStreamInvalidFrame = errors.New(
		"recording: invalid audio frame",
	)

	ErrRecordingTimestampOutOfOrder = errors.New(
		"recording: audio timestamp is out of order",
	)

	ErrRecordingTimestampMisaligned = errors.New(
		"recording: audio timestamp is not frame-aligned",
	)

	ErrRecordingDTXGapTooLarge = errors.New(
		"recording: DTX silence gap exceeds configured limit",
	)

	ErrRecordingSequenceDuplicate = errors.New(
		"recording: duplicate audio sequence",
	)

	ErrRecordingSequenceOutOfOrder = errors.New(
		"recording: audio sequence is out of order",
	)

	ErrRecordingSequenceGap = errors.New(
		"recording: unexpected audio sequence gap",
	)

	ErrRecordingPacketDuration = errors.New(
		"recording: unexpected Opus packet duration",
	)

	ErrRecordingStreamAborted = errors.New(
		"recording: Opus recording stream was aborted",
	)
)

type OpusRecordingStreamConfig struct {
	// Maximum number of consecutive 20 ms frames
	// reconstructed as silence.
	//
	// Zero selects the default of 1,500 frames (30 seconds).
	MaxDTXGapFrames uint32
}

type OpusRecordingStats struct {
	PacketsReceived       uint64
	AudioSamples          uint64
	SilenceFramesInserted uint64
}

type OpusRecordingStream struct {
	mu sync.Mutex

	decoder    *gopus.Decoder
	oggWriter  *OggOpusWriter
	pcmBuffer  []int16
	silencePCM []int16

	frameSamples    uint32
	maxDTXGapFrames uint32

	expectedTimestamp uint32
	hasTimestamp      bool

	lastSequence    uint32
	hasLastSequence bool

	stats OpusRecordingStats

	closed   bool
	failure  error
	closeErr error
}

func NewOpusRecordingStream(
	destination io.Writer,
) (*OpusRecordingStream, error) {
	return NewOpusRecordingStreamWithConfig(
		destination,
		OpusRecordingStreamConfig{},
	)
}

func NewOpusRecordingStreamWithConfig(
	destination io.Writer,
	config OpusRecordingStreamConfig,
) (*OpusRecordingStream, error) {
	if destination == nil {
		return nil, ErrInvalidOggOpusWriter
	}

	maxDTXGapFrames := config.MaxDTXGapFrames
	if maxDTXGapFrames == 0 {
		maxDTXGapFrames = defaultMaxDTXGapFrames
	}

	decoderConfig := gopus.DefaultDecoderConfig(
		recordingSampleRate,
		recordingChannels,
	)

	decoder, err := gopus.NewDecoder(decoderConfig)
	if err != nil {
		return nil, fmt.Errorf(
			"recording: create incoming Opus decoder: %w",
			err,
		)
	}

	oggWriter, err := NewOggOpusWriter(destination)
	if err != nil {
		return nil, fmt.Errorf(
			"recording: create Ogg Opus writer: %w",
			err,
		)
	}

	frameSamples := uint32(oggWriter.FrameSamples())

	if frameSamples == 0 {
		return nil, ErrInvalidOggOpusWriter
	}

	return &OpusRecordingStream{
		decoder:         decoder,
		oggWriter:       oggWriter,
		pcmBuffer:       make([]int16, recordingMaxPacket),
		silencePCM:      make([]int16, frameSamples),
		frameSamples:    frameSamples,
		maxDTXGapFrames: maxDTXGapFrames,
	}, nil
}

// WriteFrame decodes one incoming LinkPTT Opus frame,
// reconstructs DTX intervals and appends PCM to the Ogg stream.
func (s *OpusRecordingStream) WriteFrame(
	frame protocol.AudioFrame,
) error {
	if s == nil {
		return ErrRecordingStreamClosed
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return ErrRecordingStreamClosed
	}

	if s.failure != nil {
		return fmt.Errorf(
			"recording: stream has failed: %w",
			s.failure,
		)
	}

	if len(frame.Payload) == 0 {
		return s.fail(ErrRecordingStreamInvalidFrame)
	}

	gapFrames, err := s.validateTimeline(frame)
	if err != nil {
		return s.fail(err)
	}

	samplesPerChannel, err := s.decoder.DecodeInt16(
		frame.Payload,
		s.pcmBuffer,
	)
	if err != nil {
		return s.fail(fmt.Errorf(
			"recording: decode incoming Opus packet: %w",
			err,
		))
	}

	if samplesPerChannel <= 0 ||
		samplesPerChannel%int(s.frameSamples) != 0 {
		return s.fail(fmt.Errorf(
			"%w: got %d samples, expected a multiple of %d",
			ErrRecordingPacketDuration,
			samplesPerChannel,
			s.frameSamples,
		))
	}

	if gapFrames > 0 {
		if err := s.writeSilence(gapFrames); err != nil {
			return s.fail(err)
		}
	}

	for offset := 0; offset < samplesPerChannel; offset += int(s.frameSamples) {
		end := offset + int(s.frameSamples)

		if err := s.oggWriter.WriteFrame(s.pcmBuffer[offset:end]); err != nil {
			return s.fail(fmt.Errorf(
				"recording: write decoded PCM frame: %w",
				err,
			))
		}

		s.stats.AudioSamples += uint64(s.frameSamples)
	}

	s.stats.PacketsReceived++

	s.expectedTimestamp = frame.Timestamp + uint32(samplesPerChannel)
	s.hasTimestamp = true

	s.lastSequence = frame.Sequence
	s.hasLastSequence = true

	return nil
}

func (s *OpusRecordingStream) validateTimeline(
	frame protocol.AudioFrame,
) (uint32, error) {
	newTalkspurt := frame.Flags&protocol.AudioFlagTalkspurtStart != 0

	// The terminal starts a new talkspurt after a DTX-suppressed interval.
	// Sequence validation therefore starts afresh for that talkspurt.
	if newTalkspurt {
		s.hasLastSequence = false
	}

	if s.hasLastSequence {
		delta := frame.Sequence - s.lastSequence

		switch {
		case delta == 0:
			return 0, ErrRecordingSequenceDuplicate

		case delta >= 1<<31:
			return 0, ErrRecordingSequenceOutOfOrder

		case delta != 1:
			return 0, ErrRecordingSequenceGap
		}
	}

	if !s.hasTimestamp {
		return 0, nil
	}

	// Unsigned subtraction intentionally supports uint32 timestamp wraparound.
	timestampGap := frame.Timestamp - s.expectedTimestamp

	if timestampGap >= 1<<31 {
		return 0, ErrRecordingTimestampOutOfOrder
	}

	if timestampGap%s.frameSamples != 0 {
		return 0, ErrRecordingTimestampMisaligned
	}

	gapFrames := timestampGap / s.frameSamples

	if gapFrames > s.maxDTXGapFrames {
		return 0, fmt.Errorf(
			"%w: got %d frames, maximum %d",
			ErrRecordingDTXGapTooLarge,
			gapFrames,
			s.maxDTXGapFrames,
		)
	}

	return gapFrames, nil
}

func (s *OpusRecordingStream) writeSilence(
	frameCount uint32,
) error {
	for range frameCount {
		if err := s.oggWriter.WriteFrame(s.silencePCM); err != nil {
			return fmt.Errorf(
				"recording: write DTX silence frame: %w",
				err,
			)
		}

		s.stats.AudioSamples += uint64(s.frameSamples)
		s.stats.SilenceFramesInserted++
	}

	return nil
}

func (s *OpusRecordingStream) fail(err error) error {
	if s.failure == nil {
		s.failure = err
	}

	return s.failure
}

func (s *OpusRecordingStream) Stats() OpusRecordingStats {
	if s == nil {
		return OpusRecordingStats{}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	return s.stats
}

func (s *OpusRecordingStream) AudioSamples() uint64 {
	if s == nil {
		return 0
	}

	return s.Stats().AudioSamples
}

// Close finalizes the Ogg Opus stream, including the encoder lookahead.
func (s *OpusRecordingStream) Close() error {
	if s == nil {
		return ErrRecordingStreamClosed
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return s.closeErr
	}

	s.closed = true

	if s.failure != nil {
		s.closeErr = s.failure
		return s.closeErr
	}

	s.closeErr = s.oggWriter.Close()
	return s.closeErr
}

// Abort stops the stream without writing the Ogg EOS page.
// The caller should preserve the underlying .partial file.
func (s *OpusRecordingStream) Abort() {
	if s == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.closed {
		return
	}

	s.closed = true

	if s.failure != nil {
		s.closeErr = s.failure
		return
	}

	s.closeErr = ErrRecordingStreamAborted
}
