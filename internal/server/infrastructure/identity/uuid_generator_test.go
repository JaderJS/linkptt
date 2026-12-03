package identity

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
)

type failingReader struct {
	err error
}

func (r failingReader) Read([]byte) (int, error) {
	return 0, r.err
}

func TestUUIDGeneratorNewID(t *testing.T) {
	generator := NewUUIDGenerator()

	id, err := generator.NewID()
	if err != nil {
		t.Fatalf("NewID() error = %v", err)
	}

	if len(id) != 36 {
		t.Fatalf("UUID length = %d, want 36", len(id))
	}

	parts := strings.Split(id, "-")

	if len(parts) != 5 {
		t.Fatalf("unexpected UUID format: %s", id)
	}

	if len(parts[0]) != 8 ||
		len(parts[1]) != 4 ||
		len(parts[2]) != 4 ||
		len(parts[3]) != 4 ||
		len(parts[4]) != 12 {
		t.Fatalf("invalid UUID groups: %s", id)
	}

	if id[14] != '4' {
		t.Fatalf("expected UUID version 4, got %c", id[14])
	}

	variant := id[19]

	if !strings.ContainsRune("89ab", rune(variant)) {
		t.Fatalf("invalid UUID variant: %c", variant)
	}
}

func TestUUIDGeneratorProducesUniqueIDs(t *testing.T) {
	generator := NewUUIDGenerator()

	const totalIDs = 1000

	ids := make(chan string, totalIDs)
	errs := make(chan error, totalIDs)

	var wg sync.WaitGroup

	for range totalIDs {
		wg.Add(1)

		go func() {
			defer wg.Done()

			id, err := generator.NewID()
			if err != nil {
				errs <- err
				return
			}

			ids <- id
		}()
	}

	wg.Wait()

	close(ids)
	close(errs)

	for err := range errs {
		t.Fatalf("NewID() error = %v", err)
	}

	seen := make(map[string]struct{}, totalIDs)

	for id := range ids {
		if _, exists := seen[id]; exists {
			t.Fatalf("duplicate UUID generated: %s", id)
		}

		seen[id] = struct{}{}
	}

	if len(seen) != totalIDs {
		t.Fatalf("generated IDs = %d, want %d", len(seen), totalIDs)
	}
}

func TestUUIDGeneratorHandlesRandomSourceFailure(t *testing.T) {
	expectedError := errors.New("random source failure")

	generator := &UUIDGenerator{
		reader: failingReader{
			err: expectedError,
		},
	}

	_, err := generator.NewID()

	if !errors.Is(err, expectedError) {
		t.Fatalf(
			"expected wrapped random source error, got %v",
			err,
		)
	}
}

func TestUUIDGeneratorRejectsNilRandomSource(t *testing.T) {
	generator := &UUIDGenerator{}

	_, err := generator.NewID()

	if !errors.Is(err, ErrRandomSourceUnavailable) {
		t.Fatalf(
			"expected ErrRandomSourceUnavailable, got %v",
			err,
		)
	}
}

func TestUUIDGeneratorHandlesIncompleteRandomSource(t *testing.T) {
	generator := &UUIDGenerator{
		reader: io.LimitReader(strings.NewReader("short"), 5),
	}

	_, err := generator.NewID()

	if err == nil {
		t.Fatal("expected error when random source provides insufficient bytes")
	}

	if errors.Is(err, io.ErrUnexpectedEOF) {
		// Expected error from io.ReadFull.
		return
	}

	if !strings.Contains(err.Error(), "generate UUID") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func ExampleUUIDGenerator_NewID() {
	generator := NewUUIDGenerator()

	id, err := generator.NewID()
	if err != nil {
		fmt.Println("failed to generate UUID")
		return
	}

	fmt.Println(len(id))

	// Output:
	// 36
}
