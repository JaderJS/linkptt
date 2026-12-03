package clock

import (
	"testing"
	"time"
)

func TestSystemClockNow(t *testing.T) {
	systemClock := NewSystemClock()

	before := time.Now().UTC()

	got := systemClock.Now()

	after := time.Now().UTC()

	if got.Before(before) || got.After(after) {
		t.Fatalf(
			"clock time %v is outside expected interval",
			got,
		)
	}

	if got.Location() != time.UTC {
		t.Fatalf(
			"clock location = %v, want UTC",
			got.Location(),
		)
	}
}
