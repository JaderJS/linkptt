// Package protocol defines the versioned communication contracts shared
// by the LinkPTT server and terminals.
//
// The package is intentionally independent of transport, audio hardware,
// codecs and application business rules.
//
// Communication is divided into two categories:
//
//   - Control messages: JSON-encoded messages used for room management,
//     push-to-talk requests, floor control events and errors.
//   - Audio frames: binary messages containing Opus-encoded audio packets.
//
// The package provides serialization and validation of wire formats.
// Authentication, authorization, room management and audio processing
// belong to their respective application layers.
//
// Both the server and terminal must use this package to guarantee
// compatibility between protocol implementations.
package protocol
