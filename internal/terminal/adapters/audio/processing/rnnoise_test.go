package processing

import (
	"errors"
	"testing"
)

func newTestRNNoiseProcessor(t *testing.T) *RNNoiseProcessor {
	t.Helper()

	processor, err := NewRNNoiseProcessor(RNNoiseOptions{
		GainFloorDB:    -20,
		Aggressiveness: 1,
	})
	if err != nil {
		t.Fatalf("create RNNoise processor: %v", err)
	}

	return processor
}

func TestRNNoiseProcessorBuffersInitialDelayAndFlushes(t *testing.T) {
	processor := newTestRNNoiseProcessor(t)

	input := make([]int16, rnnoiseFrameSamples)

	// Primeiro frame: as primeiras 20 ms de saída ainda
	// correspondem à latência estrutural do algoritmo.
	output, ready, err := processor.ProcessFrame(input)
	if err != nil {
		t.Fatal(err)
	}

	if ready {
		t.Fatal("first frame should be buffered")
	}

	if len(output) != 0 {
		t.Fatalf("first output: got %d samples, want 0", len(output))
	}

	// Segundo frame: agora o primeiro frame capturado
	// pode ser devolvido após o processamento.
	output, ready, err = processor.ProcessFrame(input)
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Fatal("second frame should produce processed output")
	}

	if len(output) != rnnoiseFrameSamples {
		t.Fatalf(
			"output: got %d samples, want %d",
			len(output),
			rnnoiseFrameSamples,
		)
	}

	// O Flush deve recuperar o segundo frame pendente.
	output, ready, err = processor.Flush()
	if err != nil {
		t.Fatal(err)
	}

	if !ready {
		t.Fatal("Flush should produce the last processed frame")
	}

	if len(output) != rnnoiseFrameSamples {
		t.Fatalf(
			"flush output: got %d samples, want %d",
			len(output),
			rnnoiseFrameSamples,
		)
	}

	// O segundo Flush deve ser inofensivo.
	output, ready, err = processor.Flush()
	if err != nil {
		t.Fatal(err)
	}

	if ready || len(output) != 0 {
		t.Fatal("second Flush should not produce additional audio")
	}
}

func TestRNNoiseProcessorRejectsInvalidFrameSize(t *testing.T) {
	processor := newTestRNNoiseProcessor(t)

	_, _, err := processor.ProcessFrame(make([]int16, 480))

	if !errors.Is(err, ErrInvalidRNNoiseFrame) {
		t.Fatalf(
			"got %v, want ErrInvalidRNNoiseFrame",
			err,
		)
	}
}

func TestRNNoiseProcessorFlushWithoutInput(t *testing.T) {
	processor := newTestRNNoiseProcessor(t)

	output, ready, err := processor.Flush()
	if err != nil {
		t.Fatal(err)
	}

	if ready || len(output) != 0 {
		t.Fatal("Flush without input should not produce audio")
	}
}

func TestRNNoiseProcessorRejectsFramesAfterFlush(t *testing.T) {
	processor := newTestRNNoiseProcessor(t)

	if _, _, err := processor.Flush(); err != nil {
		t.Fatal(err)
	}

	_, _, err := processor.ProcessFrame(
		make([]int16, rnnoiseFrameSamples),
	)

	if !errors.Is(err, ErrRNNoiseProcessorFlushed) {
		t.Fatalf(
			"got %v, want ErrRNNoiseProcessorFlushed",
			err,
		)
	}
}

func TestRNNoiseProcessorResetRestoresInitialDelay(t *testing.T) {
	processor := newTestRNNoiseProcessor(t)

	input := make([]int16, rnnoiseFrameSamples)

	// Consome a latência inicial.
	if _, ready, err := processor.ProcessFrame(input); err != nil || ready {
		t.Fatalf("first frame: ready=%v err=%v", ready, err)
	}

	// Produz a primeira saída válida.
	if _, ready, err := processor.ProcessFrame(input); err != nil || !ready {
		t.Fatalf("second frame: ready=%v err=%v", ready, err)
	}

	processor.Reset()

	// Após Reset, o algoritmo precisa passar novamente
	// pelos dois subframes iniciais.
	if _, ready, err := processor.ProcessFrame(input); err != nil || ready {
		t.Fatalf("frame after Reset: ready=%v err=%v", ready, err)
	}
}
