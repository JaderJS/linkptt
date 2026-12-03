package ports

type AudioOutput interface {
	WritePCM(samples []int16) error
	Close() error
}
