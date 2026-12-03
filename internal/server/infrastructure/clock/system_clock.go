package clock

import (
	"time"

	"github.com/JaderJS/linkptt/internal/server/application"
)

// SystemClock provides the current system time.
type SystemClock struct{}

// Compile-time interface implementation check.
var _ application.Clock = SystemClock{}

// NewSystemClock creates a system clock adapter.
func NewSystemClock() SystemClock {
	return SystemClock{}
}

// Now returns the current time in UTC.
func (SystemClock) Now() time.Time {
	return time.Now().UTC()
}
