package ports

// AudioEncoder transforma PCM em pacotes de áudio comprimidos.
type AudioEncoder interface {
	Encode(samples []int16) ([]byte, error)
}

// AudioDecoder transforma pacotes comprimidos em PCM.
type AudioDecoder interface {
	Decode(packet []byte) ([]int16, error)
}
