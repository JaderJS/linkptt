package application

import "time"

const (
	defaultHeartbeatInterval = 40 * time.Second
	defaultHeartbeatTimeout  = 10 * time.Second
)

type SessionOptions struct {
	HeartbeatInterval time.Duration
	HeartbeatTimeout  time.Duration
}

func normalizeSessionOptions(options SessionOptions) (SessionOptions, error) {
	if options.HeartbeatInterval == 0 {
		options.HeartbeatInterval = defaultHeartbeatInterval
	}
	if options.HeartbeatTimeout == 0 {
		options.HeartbeatTimeout = defaultHeartbeatTimeout
	}
	if options.HeartbeatInterval < 0 || options.HeartbeatTimeout < 0 {
		return SessionOptions{}, ErrInvalidSessionOptions
	}
	return options, nil
}
