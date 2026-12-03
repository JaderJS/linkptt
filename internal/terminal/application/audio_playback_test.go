package application

import (
	"errors"
	"reflect"
	"testing"
)

type playbackTestDecoder struct {
	samples []int16
	err     error
	calls   int
}

func (d *playbackTestDecoder) Decode(packet []byte) ([]int16, error) {
	d.calls++
	return d.samples, d.err
}

type playbackTestOutput struct {
	samples    []int16
	err        error
	closeCalls int
}

func (o *playbackTestOutput) WritePCM(samples []int16) error {
	if o.err != nil {
		return o.err
	}

	o.samples = append([]int16(nil), samples...)
	return nil
}

func (o *playbackTestOutput) Close() error {
	o.closeCalls++
	return o.err
}

func TestAudioPlaybackDecodesAndWritesPCM(t *testing.T) {
	expected := []int16{100, -200, 300}

	decoder := &playbackTestDecoder{samples: expected}
	output := &playbackTestOutput{}

	playback, err := NewAudioPlayback(decoder, output)
	if err != nil {
		t.Fatal(err)
	}

	if err := playback.PlayPacket([]byte{1, 2, 3}); err != nil {
		t.Fatalf("PlayPacket returned error: %v", err)
	}

	if decoder.calls != 1 {
		t.Fatalf("decoder calls: got %d, want 1", decoder.calls)
	}

	if !reflect.DeepEqual(output.samples, expected) {
		t.Fatalf("PCM samples: got %v, want %v", output.samples, expected)
	}
}

func TestAudioPlaybackRejectsEmptyPacket(t *testing.T) {
	decoder := &playbackTestDecoder{}
	output := &playbackTestOutput{}

	playback, err := NewAudioPlayback(decoder, output)
	if err != nil {
		t.Fatal(err)
	}

	if err := playback.PlayPacket(nil); err == nil {
		t.Fatal("expected empty packet error")
	}

	if decoder.calls != 0 {
		t.Fatalf("decoder should not be called, got %d calls", decoder.calls)
	}
}

func TestAudioPlaybackCloseIsIdempotent(t *testing.T) {
	decoder := &playbackTestDecoder{}
	output := &playbackTestOutput{}

	playback, err := NewAudioPlayback(decoder, output)
	if err != nil {
		t.Fatal(err)
	}

	if err := playback.Close(); err != nil {
		t.Fatal(err)
	}

	if err := playback.Close(); err != nil {
		t.Fatal(err)
	}

	if output.closeCalls != 1 {
		t.Fatalf("output close calls: got %d, want 1", output.closeCalls)
	}

	if err := playback.PlayPacket([]byte{1}); err == nil {
		t.Fatal("expected error when playing after close")
	}
}

func TestAudioPlaybackPropagatesDecoderError(t *testing.T) {
	expectedErr := errors.New("decoder failure")

	decoder := &playbackTestDecoder{err: expectedErr}
	output := &playbackTestOutput{}

	playback, err := NewAudioPlayback(decoder, output)
	if err != nil {
		t.Fatal(err)
	}

	err = playback.PlayPacket([]byte{1})
	if !errors.Is(err, expectedErr) {
		t.Fatalf("got error %v, want %v", err, expectedErr)
	}
}

func TestAudioPlaybackPropagatesOutputError(t *testing.T) {
	expectedErr := errors.New("output failure")

	decoder := &playbackTestDecoder{
		samples: []int16{100, 200},
	}
	output := &playbackTestOutput{err: expectedErr}

	playback, err := NewAudioPlayback(decoder, output)
	if err != nil {
		t.Fatal(err)
	}

	err = playback.PlayPacket([]byte{1})
	if !errors.Is(err, expectedErr) {
		t.Fatalf("got error %v, want %v", err, expectedErr)
	}
}
