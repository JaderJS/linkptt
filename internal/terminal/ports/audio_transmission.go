package ports

import (
	"context"
)

// AudioFrameSender envia um pacote de áudio pelo transporte.
type AudioFrameSender interface {
	SendAudio(ctx context.Context, packet []byte) error
}

// AudioLeaseGuard permite verificar se a autorização de transmissão continua válida.
type AudioLeaseGuard interface {
	Done() <-chan struct{}
	Err() error
}
