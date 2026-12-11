package processing

import (
	"errors"
	"fmt"

	rnnoise "github.com/VoiceBlender/rnnoise-go"
	"github.com/VoiceBlender/rnnoise-go/model"
)

const (
	rnnoiseSampleRate         = 48_000
	rnnoiseSubframeSamples    = 480 // 10 ms
	rnnoiseFrameSamples       = 960 // 20 ms
	rnnoiseInitialDelay       = 960 // 20 ms
	rnnoiseInitialDelayFrames = rnnoiseInitialDelay / rnnoiseSubframeSamples
)

var (
	ErrInvalidRNNoiseProcessor = errors.New(
		"invalid RNNoise processor",
	)

	ErrInvalidRNNoiseFrame = errors.New(
		"invalid RNNoise input frame size",
	)

	ErrRNNoiseProcessorFlushed = errors.New(
		"RNNoise processor has already been flushed",
	)

	ErrRNNoiseOutputSize = errors.New(
		"unexpected RNNoise output size",
	)
)

// RNNoiseOptions configura o comportamento da supressão de ruído.
type RNNoiseOptions struct {
	// Limita a atenuação máxima de cada banda.
	// Exemplo: -20 limita a atenuação a 20 dB.
	GainFloorDB float64

	// 1 reproduz o comportamento padrão do RNNoise.
	// Valores menores tornam a supressão mais suave.
	// Valores maiores tornam a supressão mais agressiva.
	Aggressiveness float64

	// Ativa kernels vetorizados de correlação de pitch.
	Fast bool
}

// RNNoiseProcessor adapta o RNNoise ao contrato AudioProcessor.
//
// Recebe frames mono de 20 ms a 48 kHz e devolve frames
// processados de 20 ms, preservando a ordem original.
type RNNoiseProcessor struct {
	denoiser *rnnoise.Denoiser

	// Quantidade de subframes iniciais que representam
	// a latência estrutural do algoritmo.
	primingSubframes int

	flushed bool
}

// NewRNNoiseProcessor carrega o modelo e cria um denoiser
// independente para esta instância.
func NewRNNoiseProcessor(
	options RNNoiseOptions,
) (*RNNoiseProcessor, error) {
	weights, err := model.Load()
	if err != nil {
		return nil, fmt.Errorf("load RNNoise model: %w", err)
	}

	denoiser, err := rnnoise.New(rnnoise.Options{
		SampleRate:     rnnoiseSampleRate,
		Model:          weights,
		GainFloorDB:    options.GainFloorDB,
		Aggressiveness: options.Aggressiveness,
		Fast:           options.Fast,
	})
	if err != nil {
		return nil, fmt.Errorf("create RNNoise denoiser: %w", err)
	}

	if denoiser.FrameSize() != rnnoiseSubframeSamples ||
		denoiser.Delay() != rnnoiseInitialDelay {
		return nil, fmt.Errorf(
			"%w: unexpected RNNoise frame size or delay",
			ErrInvalidRNNoiseProcessor,
		)
	}

	return &RNNoiseProcessor{
		denoiser:         denoiser,
		primingSubframes: rnnoiseInitialDelayFrames,
	}, nil
}

// ProcessFrame processa um frame PCM de 20 ms.
func (p *RNNoiseProcessor) ProcessFrame(
	input []int16,
) ([]int16, bool, error) {
	if p == nil || p.denoiser == nil {
		return nil, false, ErrInvalidRNNoiseProcessor
	}

	if p.flushed {
		return nil, false, ErrRNNoiseProcessorFlushed
	}

	if len(input) != rnnoiseFrameSamples {
		return nil, false, fmt.Errorf(
			"%w: got %d samples, want %d",
			ErrInvalidRNNoiseFrame,
			len(input),
			rnnoiseFrameSamples,
		)
	}

	return p.processSamples(input)
}

// processSamples divide um frame de 20 ms em dois subframes
// de 10 ms e executa o RNNoise.
func (p *RNNoiseProcessor) processSamples(
	input []int16,
) ([]int16, bool, error) {
	output := make([]int16, 0, rnnoiseFrameSamples)

	var subframeOutput [rnnoiseSubframeSamples]int16

	for offset := 0; offset < len(input); offset += rnnoiseSubframeSamples {
		subframe := input[offset : offset+rnnoiseSubframeSamples]

		if _, err := p.denoiser.ProcessInt16(
			subframeOutput[:],
			subframe,
		); err != nil {
			return nil, false, fmt.Errorf(
				"process RNNoise subframe: %w",
				err,
			)
		}

		// As primeiras 960 amostras produzidas representam
		// a latência estrutural de 20 ms do RNNoise.
		// Não podemos transmiti-las como áudio válido.
		if p.primingSubframes > 0 {
			p.primingSubframes--
			continue
		}

		output = append(output, subframeOutput[:]...)
	}

	// Ainda não temos um frame completo disponível.
	if len(output) == 0 {
		return nil, false, nil
	}

	if len(output) != rnnoiseFrameSamples {
		return nil, false, fmt.Errorf(
			"%w: got %d samples, want %d",
			ErrRNNoiseOutputSize,
			len(output),
			rnnoiseFrameSamples,
		)
	}

	return output, true, nil
}

// Flush alimenta o RNNoise com 20 ms de silêncio para recuperar
// o último frame que ficou retido pela latência do algoritmo.
func (p *RNNoiseProcessor) Flush() ([]int16, bool, error) {
	if p == nil || p.denoiser == nil {
		return nil, false, ErrInvalidRNNoiseProcessor
	}

	if p.flushed {
		return nil, false, nil
	}

	p.flushed = true

	// Nenhum frame foi recebido. Não existe áudio pendente.
	if p.primingSubframes > 0 {
		return nil, false, nil
	}

	var silence [rnnoiseFrameSamples]int16

	return p.processSamples(silence[:])
}

// Reset reinicializa o denoiser para uma nova transmissão.
func (p *RNNoiseProcessor) Reset() {
	if p == nil || p.denoiser == nil {
		return
	}

	p.denoiser.Reset()
	p.primingSubframes = rnnoiseInitialDelayFrames
	p.flushed = false
}
