package ports

import "context"

type MessageType uint8

const (
	MessageControl MessageType = iota + 1
	MessageAudio
)

type Message struct {
	Type    MessageType
	Payload []byte
}

type Transport interface {
	Read(ctx context.Context) (Message, error)

	WriteControl(ctx context.Context, payload []byte) error

	WriteAudio(ctx context.Context, packet []byte) error

	Close() error
}
