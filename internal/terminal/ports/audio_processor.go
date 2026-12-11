package ports

// AudioProcessor processa frames PCM antes da codificação.
//
// O processamento pode introduzir latência. Por isso, ProcessFrame
// pode não produzir uma saída imediatamente.
//
// Quando ready=true, output representa o próximo frame processado
// na ordem original da captura.
//
// Cada chamada pode produzir no máximo um frame.
type AudioProcessor interface {
	ProcessFrame(
		input []int16,
	) (output []int16, ready bool, err error)

	// Flush libera o último frame retido pela latência do processamento.
	Flush() (output []int16, ready bool, err error)

	// Reset reinicializa o estado interno para uma nova transmissão.
	Reset()
}
