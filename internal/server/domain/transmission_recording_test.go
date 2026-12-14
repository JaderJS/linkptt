package domain

import (
	"errors"
	"testing"
	"time"
)

func newTestTransmissionRecording(t *testing.T) *TransmissionRecording {
	t.Helper()

	recording, err := NewTransmissionRecording(
		"recording-1",
		"room-1",
		"participant-1",
		"user-test-001",
		"lease-1",
		time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC),
	)
	if err != nil {
		t.Fatal(err)
	}

	return recording
}

func TestNewTransmissionRecording(t *testing.T) {
	recording := newTestTransmissionRecording(t)

	if recording.Status != RecordingStatusRecording {
		t.Fatalf("status = %q, want %q",
			recording.Status, RecordingStatusRecording)
	}

	if recording.EndedAt != nil {
		t.Fatal("new recording must not have EndedAt")
	}

	if recording.LeaseID != "lease-1" {
		t.Fatalf("lease ID = %q, want lease-1", recording.LeaseID)
	}
}

func TestTransmissionRecordingComplete(t *testing.T) {
	recording := newTestTransmissionRecording(t)

	endedAt := recording.StartedAt.Add(10 * time.Second)

	err := recording.Complete(
		endedAt,
		480000,
		"2026/12/07/recording-1.ogg",
		4096,
		RecordingEndReleased,
	)
	if err != nil {
		t.Fatal(err)
	}

	if recording.Status != RecordingStatusCompleted {
		t.Fatalf("status = %q, want completed", recording.Status)
	}

	if recording.PTTDuration != 10*time.Second {
		t.Fatalf("PTT duration = %s, want 10s", recording.PTTDuration)
	}

	if recording.AudioSamples != 480000 {
		t.Fatalf("audio samples = %d, want 480000",
			recording.AudioSamples)
	}
}

func TestTransmissionRecordingFinishWithoutAudio(t *testing.T) {
	recording := newTestTransmissionRecording(t)

	endedAt := recording.StartedAt.Add(2 * time.Second)

	err := recording.FinishWithoutAudio(
		endedAt,
		RecordingEndReleased,
	)
	if err != nil {
		t.Fatal(err)
	}

	if recording.Status != RecordingStatusNoAudio {
		t.Fatalf("status = %q, want no_audio", recording.Status)
	}

	if recording.StorageKey != "" {
		t.Fatal("no_audio recording must not have a storage key")
	}

	if recording.PTTDuration != 2*time.Second {
		t.Fatalf("PTT duration = %s, want 2s", recording.PTTDuration)
	}
}

func TestTransmissionRecordingMarkIncomplete(t *testing.T) {
	recording := newTestTransmissionRecording(t)

	endedAt := recording.StartedAt.Add(5 * time.Second)

	err := recording.MarkIncomplete(
		endedAt,
		RecordingEndAudioError,
		"storage_write_failed",
		96000,
		"2026/12/07/recording-1.partial",
		2048,
	)
	if err != nil {
		t.Fatal(err)
	}

	if recording.Status != RecordingStatusIncomplete {
		t.Fatalf("status = %q, want incomplete", recording.Status)
	}

	if recording.FailureCode != "storage_write_failed" {
		t.Fatalf("failure code = %q", recording.FailureCode)
	}
}

func TestTransmissionRecordingCannotFinishTwice(t *testing.T) {
	recording := newTestTransmissionRecording(t)

	endedAt := recording.StartedAt.Add(time.Second)

	if err := recording.FinishWithoutAudio(
		endedAt,
		RecordingEndReleased,
	); err != nil {
		t.Fatal(err)
	}

	err := recording.FinishWithoutAudio(
		endedAt,
		RecordingEndReleased,
	)

	if !errors.Is(err, ErrTransmissionRecordingNotActive) {
		t.Fatalf("error = %v, want ErrTransmissionRecordingNotActive", err)
	}
}

func TestTransmissionRecordingRejectsInvalidCompletion(t *testing.T) {
	recording := newTestTransmissionRecording(t)

	err := recording.Complete(
		recording.StartedAt.Add(time.Second),
		0,
		"",
		0,
		RecordingEndReleased,
	)

	if !errors.Is(err, ErrInvalidTransmissionRecording) {
		t.Fatalf("error = %v, want ErrInvalidTransmissionRecording", err)
	}
}

func TestTransmissionRecordingRejectsEndBeforeStart(t *testing.T) {
	recording := newTestTransmissionRecording(t)

	err := recording.FinishWithoutAudio(
		recording.StartedAt.Add(-time.Second),
		RecordingEndReleased,
	)

	if !errors.Is(err, ErrInvalidTransmissionRecording) {
		t.Fatalf("error = %v, want ErrInvalidTransmissionRecording", err)
	}
}
