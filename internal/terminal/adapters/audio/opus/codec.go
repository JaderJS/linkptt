package opusaudio

import (
	"errors"
	"fmt"

	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/thesyncim/gopus"
)

const (
	DefaultSampleRate = 48000
	DefaultChannels   = 1
	DefaultBitrate    = 32000

	MaxPacketBytes = 1500
)

type Encoder struct {
	codec        *gopus.Encoder
	frameSamples int
	channels     int
	packetBuffer []byte
}

func NewEncoder(sampleRate, channels int) (*Encoder, error) {
	codec, err := gopus.NewEncoder(gopus.EncoderConfig{
		SampleRate:  sampleRate,
		Channels:    channels,
		Application: gopus.ApplicationVoIP,
	})
	if err != nil {
		return nil, fmt.Errorf("create Opus encoder: %w", err)
	}

	if err := codec.SetBitrate(DefaultBitrate); err != nil {
		return nil, fmt.Errorf("configure Opus bitrate: %w", err)
	}

	return &Encoder{
		codec:        codec,
		frameSamples: codec.FrameSize(),
		channels:     channels,
		packetBuffer: make([]byte, MaxPacketBytes),
	}, nil
}

func NewDefaultEncoder() (*Encoder, error) {
	return NewEncoder(DefaultSampleRate, DefaultChannels)
}

func (e *Encoder) FrameSamples() int {
	return e.frameSamples
}

func (e *Encoder) Encode(samples []int16) ([]byte, error) {
	expectedSamples := e.frameSamples * e.channels

	if len(samples) != expectedSamples {
		return nil, fmt.Errorf(
			"invalid PCM frame size: got %d samples, expected %d",
			len(samples),
			expectedSamples,
		)
	}

	n, err := e.codec.EncodeInt16(samples, e.packetBuffer)
	if err != nil {
		return nil, fmt.Errorf("encode Opus frame: %w", err)
	}

	if n <= 0 {
		return nil, errors.New("Opus encoder produced an empty packet")
	}

	// O pacote precisa ter memória própria, pois packetBuffer será
	// reutilizado na próxima chamada de Encode.
	packet := make([]byte, n)
	copy(packet, e.packetBuffer[:n])

	return packet, nil
}

type Decoder struct {
	codec          *gopus.Decoder
	channels       int
	pcmBuffer      []int16
	maxPacketBytes int
}

func NewDecoder(sampleRate, channels int) (*Decoder, error) {
	config := gopus.DefaultDecoderConfig(sampleRate, channels)

	codec, err := gopus.NewDecoder(config)
	if err != nil {
		return nil, fmt.Errorf("create Opus decoder: %w", err)
	}

	return &Decoder{
		codec:          codec,
		channels:       channels,
		pcmBuffer:      make([]int16, config.MaxPacketSamples*channels),
		maxPacketBytes: config.MaxPacketBytes,
	}, nil
}

func NewDefaultDecoder() (*Decoder, error) {
	return NewDecoder(DefaultSampleRate, DefaultChannels)
}

func (d *Decoder) Decode(packet []byte) ([]int16, error) {
	if len(packet) == 0 {
		return nil, errors.New("Opus packet cannot be empty")
	}

	if len(packet) > d.maxPacketBytes {
		return nil, fmt.Errorf(
			"Opus packet too large: got %d bytes, maximum %d",
			len(packet),
			d.maxPacketBytes,
		)
	}

	samplesPerChannel, err := d.codec.DecodeInt16(packet, d.pcmBuffer)
	if err != nil {
		return nil, fmt.Errorf("decode Opus packet: %w", err)
	}

	sampleCount := samplesPerChannel * d.channels

	// O resultado não pode compartilhar o buffer reutilizado pelo decoder.
	samples := make([]int16, sampleCount)
	copy(samples, d.pcmBuffer[:sampleCount])

	return samples, nil
}

var (
	_ ports.AudioEncoder = (*Encoder)(nil)
	_ ports.AudioDecoder = (*Decoder)(nil)
)
