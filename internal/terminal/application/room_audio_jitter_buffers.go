package application

import (
	"errors"
	"sort"
	"strings"
	"sync"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

const DefaultMaxAudioRoomBuffers = 64

var (
	ErrInvalidRoomAudioBufferConfig = errors.New(
		"invalid room audio buffer configuration",
	)

	ErrAudioRoomIDRequired = errors.New(
		"audio frame requires a room ID",
	)

	ErrAudioRoomBufferLimitReached = errors.New(
		"maximum number of audio room buffers reached",
	)
)

// RoomAudioJitterBuffers mantém um jitter buffer independente por sala.
type RoomAudioJitterBuffers struct {
	mu sync.RWMutex

	config   AudioJitterBufferConfig
	maxRooms int
	buffers  map[string]*AudioJitterBuffer
}

func NewRoomAudioJitterBuffers(
	config AudioJitterBufferConfig,
	maxRooms int,
) (*RoomAudioJitterBuffers, error) {
	if maxRooms <= 0 {
		return nil, ErrInvalidRoomAudioBufferConfig
	}

	if config.FrameSamples == 0 {
		config.FrameSamples = DefaultAudioFrameSamples
	}

	if _, err := NewAudioJitterBuffer(config); err != nil {
		return nil, err
	}

	return &RoomAudioJitterBuffers{
		config:   config,
		maxRooms: maxRooms,
		buffers:  make(map[string]*AudioJitterBuffer),
	}, nil
}

func NewDefaultRoomAudioJitterBuffers() *RoomAudioJitterBuffers {
	buffers, _ := NewRoomAudioJitterBuffers(
		AudioJitterBufferConfig{
			CapacityFrames:  DefaultJitterBufferCapacity,
			PrebufferFrames: DefaultJitterPrebuffer,
			FrameSamples:    DefaultAudioFrameSamples,
		},
		DefaultMaxAudioRoomBuffers,
	)

	return buffers
}

// Push encaminha o frame para o buffer da sala correspondente.
// O buffer é criado automaticamente no primeiro frame recebido.
func (r *RoomAudioJitterBuffers) Push(
	frame protocol.AudioFrame,
) error {
	if r == nil {
		return ErrInvalidRoomAudioBufferConfig
	}

	if frame.RoomID == "" ||
		strings.TrimSpace(frame.RoomID) != frame.RoomID {
		return ErrAudioRoomIDRequired
	}

	if len(frame.Payload) == 0 {
		return ErrInvalidJitterBufferFrame
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	buffer := r.buffers[frame.RoomID]

	if buffer == nil {
		if len(r.buffers) >= r.maxRooms {
			return ErrAudioRoomBufferLimitReached
		}

		var err error

		buffer, err = NewAudioJitterBuffer(r.config)
		if err != nil {
			return err
		}

		r.buffers[frame.RoomID] = buffer
	}

	return buffer.Push(frame)
}

// PopAll retira no máximo um frame disponível de cada sala.
// A ordem dos frames retornados é determinística pelo RoomID.
func (r *RoomAudioJitterBuffers) PopAll() []protocol.AudioFrame {
	if r == nil {
		return nil
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	roomIDs := make([]string, 0, len(r.buffers))

	for roomID := range r.buffers {
		roomIDs = append(roomIDs, roomID)
	}

	sort.Strings(roomIDs)

	frames := make([]protocol.AudioFrame, 0, len(roomIDs))

	for _, roomID := range roomIDs {
		frame, ok := r.buffers[roomID].Pop()
		if !ok {
			continue
		}

		// O RoomID também identifica frames locais de silêncio.
		frame.RoomID = roomID

		frames = append(frames, frame)
	}

	return frames
}

// FlushAll libera o pré-buffer de todas as salas.
func (r *RoomAudioJitterBuffers) FlushAll() {
	if r == nil {
		return
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, buffer := range r.buffers {
		buffer.Flush()
	}
}

// Remove descarta o buffer e os frames pendentes de uma sala.
func (r *RoomAudioJitterBuffers) Remove(roomID string) bool {
	if r == nil {
		return false
	}

	roomID = strings.TrimSpace(roomID)
	if roomID == "" {
		return false
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.buffers[roomID]; !exists {
		return false
	}

	delete(r.buffers, roomID)

	return true
}

// Stats retorna uma cópia das estatísticas de cada sala.
func (r *RoomAudioJitterBuffers) Stats() map[string]AudioJitterBufferStats {
	result := make(map[string]AudioJitterBufferStats)

	if r == nil {
		return result
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	for roomID, buffer := range r.buffers {
		result[roomID] = buffer.Stats()
	}

	return result
}
