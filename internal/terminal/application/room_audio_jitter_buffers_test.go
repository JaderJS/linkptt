package application

import (
	"errors"
	"testing"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

func newRoomAudioTestBuffers(
	t *testing.T,
	maxRooms int,
) *RoomAudioJitterBuffers {
	t.Helper()

	buffers, err := NewRoomAudioJitterBuffers(
		AudioJitterBufferConfig{
			CapacityFrames:  8,
			PrebufferFrames: 2,
			FrameSamples:    960,
		},
		maxRooms,
	)
	if err != nil {
		t.Fatal(err)
	}

	return buffers
}

func newRoomAudioTestFrame(
	roomID string,
	sequence uint32,
	timestamp uint32,
) protocol.AudioFrame {
	return protocol.AudioFrame{
		RoomID:    roomID,
		Sequence:  sequence,
		Timestamp: timestamp,
		Payload:   []byte{0x01, 0x02},
	}
}

func TestRoomAudioJitterBuffersSeparateRooms(t *testing.T) {
	buffers := newRoomAudioTestBuffers(t, 4)

	frames := []protocol.AudioFrame{
		newRoomAudioTestFrame("room-a", 1, 0),
		newRoomAudioTestFrame("room-a", 2, 960),
		newRoomAudioTestFrame("room-b", 1, 0),
		newRoomAudioTestFrame("room-b", 2, 960),
	}

	for _, frame := range frames {
		if err := buffers.Push(frame); err != nil {
			t.Fatalf("Push(%s): %v", frame.RoomID, err)
		}
	}

	first := buffers.PopAll()

	if len(first) != 2 {
		t.Fatalf("first PopAll returned %d frames, want 2", len(first))
	}

	if first[0].RoomID != "room-a" ||
		first[1].RoomID != "room-b" {
		t.Fatalf(
			"unexpected room order: %s, %s",
			first[0].RoomID,
			first[1].RoomID,
		)
	}

	for _, frame := range first {
		if frame.Sequence != 1 {
			t.Fatalf(
				"room %s sequence = %d, want 1",
				frame.RoomID,
				frame.Sequence,
			)
		}
	}

	second := buffers.PopAll()

	if len(second) != 2 {
		t.Fatalf("second PopAll returned %d frames, want 2", len(second))
	}

	for _, frame := range second {
		if frame.Sequence != 2 {
			t.Fatalf(
				"room %s sequence = %d, want 2",
				frame.RoomID,
				frame.Sequence,
			)
		}
	}
}

func TestRoomAudioJitterBuffersRejectInvalidRoomID(t *testing.T) {
	buffers := newRoomAudioTestBuffers(t, 4)

	tests := []struct {
		name   string
		roomID string
	}{
		{name: "empty", roomID: ""},
		{name: "whitespace", roomID: "  "},
		{name: "leading whitespace", roomID: " room-a"},
		{name: "trailing whitespace", roomID: "room-a "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := buffers.Push(
				newRoomAudioTestFrame(tt.roomID, 1, 0),
			)

			if !errors.Is(err, ErrAudioRoomIDRequired) {
				t.Fatalf(
					"got %v, want ErrAudioRoomIDRequired",
					err,
				)
			}
		})
	}
}

func TestRoomAudioJitterBuffersRejectEmptyPayload(t *testing.T) {
	buffers := newRoomAudioTestBuffers(t, 4)

	err := buffers.Push(protocol.AudioFrame{
		RoomID:   "room-a",
		Sequence: 1,
	})

	if !errors.Is(err, ErrInvalidJitterBufferFrame) {
		t.Fatalf(
			"got %v, want ErrInvalidJitterBufferFrame",
			err,
		)
	}
}

func TestRoomAudioJitterBuffersEnforceRoomLimit(t *testing.T) {
	buffers := newRoomAudioTestBuffers(t, 1)

	if err := buffers.Push(
		newRoomAudioTestFrame("room-a", 1, 0),
	); err != nil {
		t.Fatal(err)
	}

	err := buffers.Push(
		newRoomAudioTestFrame("room-b", 1, 0),
	)

	if !errors.Is(err, ErrAudioRoomBufferLimitReached) {
		t.Fatalf(
			"got %v, want ErrAudioRoomBufferLimitReached",
			err,
		)
	}
}

func TestRoomAudioJitterBuffersRemoveOnlyRequestedRoom(t *testing.T) {
	buffers := newRoomAudioTestBuffers(t, 4)

	for _, roomID := range []string{"room-a", "room-b"} {
		for sequence := uint32(1); sequence <= 2; sequence++ {
			if err := buffers.Push(
				newRoomAudioTestFrame(
					roomID,
					sequence,
					(sequence-1)*960,
				),
			); err != nil {
				t.Fatal(err)
			}
		}
	}

	if !buffers.Remove("room-a") {
		t.Fatal("expected room-a to be removed")
	}

	if buffers.Remove("room-a") {
		t.Fatal("room-a should already be removed")
	}

	frames := buffers.PopAll()

	if len(frames) != 1 {
		t.Fatalf("PopAll returned %d frames, want 1", len(frames))
	}

	if frames[0].RoomID != "room-b" {
		t.Fatalf("remaining room = %s, want room-b", frames[0].RoomID)
	}
}
