package recording

import (
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/thesyncim/gopus"
	"github.com/thesyncim/gopus/container/ogg"
)

const (
	defaultSampleRate  = 48000
	defaultChannels    = 1
	defaultBitrate     = 32000
	defaultPacketBytes = 4000
)

var (
	ErrInvalidOggOpusWriter = errors.New(
		"recording: invalid Ogg Opus writer",
	)

	ErrOggOpusWriterClosed = errors.New(
		"recording: Ogg Opus writer is closed",
	)

	ErrOggOpusWriterNoFrames = errors.New(
		"recording: Ogg Opus stream contains no audio frames",
	)

	ErrInvalidPCMFrame = errors.New(
		"recording: invalid PCM frame",
	)

	ErrInvalidOpusPacket = errors.New(
		"recording: encoder produced an invalid Opus packet",
	)
)

type OggOpusWriter struct {
	mu sync.Mutex

	encoder   *gopus.Encoder
	container *ogg.Writer

	frameSamples int
	lookahead    int

	packetBuffer []byte

	framesWritten uint64

	closed   bool
	failure  error
	closeErr error
}

func NewOggOpusWriter(
	destination io.Writer,
) (*OggOpusWriter, error) {
	if destination == nil {
		return nil, ErrInvalidOggOpusWriter
	}

	encoder, err := gopus.NewEncoder(
		gopus.EncoderConfig{
			SampleRate:  defaultSampleRate,
			Channels:    defaultChannels,
			Application: gopus.ApplicationVoIP,
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"recording: create Opus encoder: %w",
			err,
		)
	}

	if err := encoder.SetBitrate(defaultBitrate); err != nil {
		return nil, fmt.Errorf(
			"recording: configure Opus bitrate: %w",
			err,
		)
	}

	// DTX must remain disabled in the recording encoder.
	// Otherwise, silence frames could disappear from the final stream.
	encoder.SetDTX(false)

	frameSamples := encoder.FrameSize()
	lookahead := encoder.Lookahead()

	if frameSamples <= 0 || lookahead <= 0 || lookahead > 65535 {
		return nil, ErrInvalidOggOpusWriter
	}

	container, err := ogg.NewWriterWithConfig(
		destination,
		ogg.WriterConfig{
			SampleRate:    defaultSampleRate,
			Channels:      defaultChannels,
			PreSkip:       uint16(lookahead),
			MappingFamily: ogg.MappingFamilyRTP,
		},
	)
	if err != nil {
		return nil, fmt.Errorf(
			"recording: create Ogg container: %w",
			err,
		)
	}

	return &OggOpusWriter{
		encoder:      encoder,
		container:    container,
		frameSamples: frameSamples,
		lookahead:    lookahead,
		packetBuffer: make([]byte, defaultPacketBytes),
	}, nil
}

// FrameSamples returns the number of mono PCM samples expected by WriteFrame.
func (w *OggOpusWriter) FrameSamples() int {
	if w == nil {
		return 0
	}

	return w.frameSamples
}

// WriteFrame encodes and appends one complete PCM frame to the Ogg stream.
func (w *OggOpusWriter) WriteFrame(pcm []int16) error {
	if w == nil {
		return ErrInvalidOggOpusWriter
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return ErrOggOpusWriterClosed
	}

	if w.failure != nil {
		return fmt.Errorf(
			"recording: Ogg Opus writer failed: %w",
			w.failure,
		)
	}

	if len(pcm) != w.frameSamples*defaultChannels {
		return fmt.Errorf(
			"%w: got %d samples, expected %d",
			ErrInvalidPCMFrame,
			len(pcm),
			w.frameSamples*defaultChannels,
		)
	}

	packetSize, err := w.encoder.EncodeInt16(
		pcm,
		w.packetBuffer,
	)
	if err != nil {
		w.failure = fmt.Errorf(
			"encode PCM frame: %w",
			err,
		)
		return w.failure
	}

	if packetSize <= 0 || packetSize > len(w.packetBuffer) {
		w.failure = ErrInvalidOpusPacket
		return w.failure
	}

	err = w.container.WritePacket(
		w.packetBuffer[:packetSize],
		w.frameSamples,
	)
	if err != nil {
		w.failure = fmt.Errorf(
			"write Ogg Opus packet: %w",
			err,
		)
		return w.failure
	}

	w.framesWritten++

	return nil
}

// Close flushes the encoder delay and writes the Ogg EOS page.
func (w *OggOpusWriter) Close() error {
	if w == nil {
		return ErrInvalidOggOpusWriter
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return w.closeErr
	}

	w.closed = true

	if w.failure != nil {
		w.closeErr = w.failure
		return w.closeErr
	}

	if w.framesWritten == 0 {
		w.closeErr = ErrOggOpusWriterNoFrames
		return w.closeErr
	}

	// Feed one silent frame to flush the encoder's lookahead.
	// Its decoded output contains the tail of the original PCM stream.
	silence := make([]int16, w.frameSamples*defaultChannels)

	packetSize, err := w.encoder.EncodeInt16(
		silence,
		w.packetBuffer,
	)
	if err != nil {
		w.closeErr = fmt.Errorf(
			"recording: flush Opus encoder: %w",
			err,
		)
		return w.closeErr
	}

	if packetSize <= 0 || packetSize > len(w.packetBuffer) {
		w.closeErr = ErrInvalidOpusPacket
		return w.closeErr
	}

	// Only the lookahead samples from the flush packet belong
	// to the original input stream. This trims encoder padding.
	if err := w.container.WriteFinalPacket(
		w.packetBuffer[:packetSize],
		w.lookahead,
	); err != nil {
		w.closeErr = fmt.Errorf(
			"recording: finalize Ogg Opus stream: %w",
			err,
		)
		return w.closeErr
	}

	// WriteFinalPacket already emits EOS and closes the container.
	return nil
}
