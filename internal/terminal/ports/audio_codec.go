package ports

// AudioEncoder transforma PCM em pacotes de áudio comprimidos.
//
// Um pacote vazio com erro nil representa um frame intencionalmente
// suprimido pelo encoder, por exemplo, durante DTX.
type AudioEncoder interface {
	Encode(samples []int16) ([]byte, error)
}

// AudioDecoder transforma pacotes comprimidos em PCM.
type AudioDecoder interface {
	Decode(packet []byte) ([]int16, error)
}
