package ports

type AudioInput interface {
	Start() error
	Frames() <-chan []int16
	Close() error
}
