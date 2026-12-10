package ports

import "context"

type Heartbeater interface {
	Ping(ctx context.Context) error
}
