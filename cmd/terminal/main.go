package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	malgoaudio "github.com/JaderJS/linkptt/internal/terminal/adapters/audio/malgo"
	opusaudio "github.com/JaderJS/linkptt/internal/terminal/adapters/audio/opus"
	otoaudio "github.com/JaderJS/linkptt/internal/terminal/adapters/audio/oto"
	wsadapter "github.com/JaderJS/linkptt/internal/terminal/adapters/transport/websocket"
	"github.com/JaderJS/linkptt/internal/terminal/application"
	"github.com/JaderJS/linkptt/internal/terminal/ports"
	"github.com/JaderJS/linkptt/pkg/protocol"
)

const (
	defaultServerEndpoint = "wss://linkptt.fieldlink.net.br/ws"
	// defaultServerEndpoint = "ws://127.0.0.1:8080/ws"
	commandTimeout        = 5 * time.Second
	testFrameInterval     = 20 * time.Millisecond
	defaultTestFrameCount = 10
	maxTestFrameCount     = 100

	waveDuration                     = 3 * time.Second
	waveAmplitude                    = 0.25
	defaultMicrophoneDurationSeconds = 5
	maxMicrophoneDurationSeconds     = 20
)

var errMicrophoneStopIncomplete = errors.New(
	"microphone did not stop before the deadline",
)

type microphoneRun struct {
	roomID string

	stop     chan struct{}
	stopOnce sync.Once
	done     chan struct{}
	cancel   context.CancelFunc

	sequence         uint32
	timestamp        uint32
	suppressedFrames uint64

	err error
}

type terminalState struct {
	roomRegistry *terminalRoomRegistry

	microphone *microphoneRun

	roomAudioBuffers  *application.RoomAudioJitterBuffers
	roomAudioPlayback *application.RoomAudioPlayback
}

type terminalInput struct {
	line string
	err  error
	eof  bool
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "@Linkptt/terminal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	endpoint := flag.String(
		"server",
		defaultServerEndpoint,
		"LinkPTT WebSocket server endpoint",
	)
	flag.Parse()

	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()

	transport, err := wsadapter.Dial(ctx, *endpoint)
	if err != nil {
		return fmt.Errorf("connect to server: %w", err)
	}

	session, err := application.NewSession(transport)
	if err != nil {
		_ = transport.Close()
		return fmt.Errorf("create terminal session: %w", err)
	}

	// Inicializa a saída física de áudio antes do mixer.
	audioOutput, err := otoaudio.NewOutput(
		opusaudio.DefaultSampleRate,
		opusaudio.DefaultChannels,
	)
	if err != nil {
		_ = session.Close()
		return fmt.Errorf("initialize audio output: %w", err)
	}

	// Cada sala terá sua própria instância de decoder Opus.
	decoderFactory := func() (ports.AudioDecoder, error) {
		return opusaudio.NewDefaultDecoder()
	}

	roomPlayback, err := application.NewRoomAudioPlayback(
		decoderFactory,
		audioOutput,
	)
	if err != nil {
		_ = audioOutput.Close()
		_ = session.Close()
		return fmt.Errorf("create room audio playback: %w", err)
	}

	// Cada sala terá seu próprio jitter buffer.
	roomAudioBuffers := application.NewDefaultRoomAudioJitterBuffers()

	fmt.Printf("@LinkPTT/terminal: connected to %s\n", *endpoint)
	fmt.Println("@LinkPTT/terminal: audio output initialized")

	observerDone := make(chan struct{})
	playbackDone := make(chan struct{})

	// Recebe os frames e encaminha cada um para seu buffer de sala.
	go func() {
		defer close(observerDone)
		observeSession(session, roomAudioBuffers)
	}()

	// Mistura os áudios das salas e alimenta a saída física.
	go func() {
		defer close(playbackDone)
		runAudioPlayback(
			session,
			roomPlayback,
			roomAudioBuffers,
		)
	}()

	defer func() {
		_ = session.Close()

		<-observerDone
		<-playbackDone

		if err := roomPlayback.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "audio shutdown: %v\n", err)
		}
	}()

	return runConsole(
		ctx,
		session,
		roomAudioBuffers,
		roomPlayback,
	)
}

func runConsole(
	ctx context.Context,
	session *application.Session,
	roomAudioBuffers *application.RoomAudioJitterBuffers,
	roomAudioPlayback *application.RoomAudioPlayback,
) error {
	state := &terminalState{
		roomRegistry:      newTerminalRoomRegistry(),
		roomAudioBuffers:  roomAudioBuffers,
		roomAudioPlayback: roomAudioPlayback,
	}

	defer cleanupSession(session, state)

	fmt.Println()
	fmt.Println("LinkPTT terminal")
	fmt.Println("Type 'help' to see available commands.")
	fmt.Println()

	input := readTerminalInput(ctx)

	for {
		fmt.Print("linkptt> ")

		select {
		case <-ctx.Done():
			return nil

		case <-session.Done():
			err := session.Err()
			if err != nil && !errors.Is(err, application.ErrSessionClosed) {
				return fmt.Errorf("session terminated: %w", err)
			}
			return nil

		case result, ok := <-input:
			if !ok || result.eof {
				return result.err
			}

			if result.err != nil {
				return result.err
			}

			fields := strings.Fields(result.line)
			if len(fields) == 0 {
				continue
			}

			quit, err := executeCommand(
				ctx,
				session,
				state,
				fields,
			)
			if err != nil {
				fmt.Printf("Error: %v\n", err)
				continue
			}

			if quit {
				return nil
			}
		}
	}
}

func readTerminalInput(ctx context.Context) <-chan terminalInput {
	results := make(chan terminalInput)

	go func() {
		defer close(results)

		scanner := bufio.NewScanner(os.Stdin)

		for scanner.Scan() {
			result := terminalInput{
				line: scanner.Text(),
			}

			select {
			case results <- result:
			case <-ctx.Done():
				return
			}
		}

		result := terminalInput{
			err: scanner.Err(),
			eof: true,
		}

		select {
		case results <- result:
		case <-ctx.Done():
		}
	}()

	return results
}

func executeCommand(
	ctx context.Context,
	session *application.Session,
	state *terminalState,
	fields []string,
) (bool, error) {
	switch fields[0] {
	case "help":
		printHelp()
		return false, nil

	case "join":
		if len(fields) != 2 {
			return false, errors.New("usage: join <room-id>")
		}

		if state.roomRegistry == nil {
			return false, errors.New("room registry is unavailable")
		}

		if err := ensureMicrophoneStopped(state); err != nil {
			return false, err
		}

		if _, transmitting := state.roomRegistry.Transmitting(); transmitting {
			return false, errors.New(
				"release the active PTT lease before changing rooms",
			)
		}

		roomID := strings.TrimSpace(fields[1])
		if roomID == "" {
			return false, errors.New("room ID cannot be empty")
		}

		commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		joined, err := session.JoinRoom(commandCtx, roomID)
		if err != nil {
			return false, err
		}

		_, err = state.roomRegistry.Add(joined)
		if err != nil {
			// Evita deixar uma participação ativa no servidor
			// caso o registro local não consiga armazená-la.
			rollbackCtx, rollbackCancel := context.WithTimeout(
				context.Background(),
				commandTimeout,
			)

			_, rollbackErr := session.LeaveRoom(
				rollbackCtx,
				joined.RoomID,
			)

			rollbackCancel()

			if rollbackErr != nil {
				return false, errors.Join(
					fmt.Errorf("register joined room: %w", err),
					fmt.Errorf("rollback room join: %w", rollbackErr),
				)
			}

			return false, fmt.Errorf("register joined room: %w", err)
		}

		fmt.Printf("Joined room: %s\n", joined.RoomID)
		fmt.Printf("Participant ID: %s\n", joined.ParticipantID)
		fmt.Printf("Selected room: %s\n", joined.RoomID)

		return false, nil

	case "rooms":
		if len(fields) != 1 {
			return false, errors.New("usage: rooms")
		}

		if state.roomRegistry == nil {
			return false, errors.New("room registry is unavailable")
		}

		rooms := state.roomRegistry.List()

		if len(rooms) == 0 {
			fmt.Println("No joined rooms.")
			return false, nil
		}

		transmittingRoom, hasTransmittingRoom :=
			state.roomRegistry.Transmitting()

		fmt.Println("Joined rooms:")

		for _, room := range rooms {
			marker := " "

			if room.roomID == state.roomRegistry.activeRoomID {
				marker = "*"
			}

			fmt.Printf(
				" %s %s (participant: %s)",
				marker,
				room.roomID,
				room.participantID,
			)

			if hasTransmittingRoom &&
				transmittingRoom.roomID == room.roomID {
				fmt.Print(" [PTT]")
			}

			fmt.Println()
		}

		fmt.Println("* = selected room")

		return false, nil

	case "use":
		if len(fields) != 2 {
			return false, errors.New("usage: use <room-id>")
		}

		if state.roomRegistry == nil {
			return false, errors.New("room registry is unavailable")
		}

		if err := ensureMicrophoneStopped(state); err != nil {
			return false, err
		}

		if _, transmitting := state.roomRegistry.Transmitting(); transmitting {
			return false, errors.New(
				"release the active PTT lease before switching rooms",
			)
		}

		roomID := strings.TrimSpace(fields[1])

		if _, exists := state.roomRegistry.Get(roomID); !exists {
			return false, errTerminalRoomNotJoined
		}

		if err := state.roomRegistry.Select(roomID); err != nil {
			return false, err
		}

		fmt.Printf("Selected room: %s\n", roomID)

		return false, nil

	case "ptt":
		if len(fields) != 1 {
			return false, errors.New("usage: ptt")
		}

		room, err := activeTerminalRoom(state)
		if err != nil {
			return false, errors.New("join a room first")
		}

		if room.leaseID != "" {
			if hasActiveLease(room) {
				return false, errors.New("PTT is already granted")
			}

			return false, errors.New(
				"previous PTT lease is no longer active; run release before requesting again",
			)
		}

		roomID := room.roomID

		if err := state.roomRegistry.SetTransmitting(roomID); err != nil {
			return false, err
		}

		clearTransmitting := true

		defer func() {
			if clearTransmitting {
				state.roomRegistry.ClearTransmitting(roomID)
			}
		}()

		commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		result, err := session.RequestFloor(commandCtx, roomID)
		if err != nil {
			return false, err
		}

		if result.Denied != nil {
			fmt.Printf("PTT denied: %s\n", result.Denied.Message)
			return false, nil
		}

		if result.Granted == nil {
			return false, errors.New("invalid PTT response")
		}

		room.leaseID = result.Granted.LeaseID

		keeper, err := application.NewFloorLeaseKeeper(
			ctx,
			session,
			*result.Granted,
		)
		if err != nil {
			releaseCtx, releaseCancel := context.WithTimeout(
				context.Background(),
				commandTimeout,
			)

			_, releaseErr := session.ReleaseFloor(
				releaseCtx,
				roomID,
				room.leaseID,
			)

			releaseCancel()

			if releaseErr == nil {
				room.leaseID = ""

				return false, fmt.Errorf(
					"initialize lease renewal: %w",
					err,
				)
			}

			// O lease ainda pode estar ativo no servidor.
			// Mantemos o registro de transmissão para permitir release.
			clearTransmitting = false

			return false, fmt.Errorf(
				"initialize lease renewal: %w; failed to release lease: %v",
				err,
				releaseErr,
			)
		}

		room.leaseKeeper = keeper

		clearTransmitting = false

		go observeFloorLease(keeper)

		fmt.Printf("PTT granted. Lease: %s\n", room.leaseID)
		fmt.Println("Automatic PTT renewal enabled")

		return false, nil

	case "send-test":
		if len(fields) > 2 {
			return false, errors.New("usage: send-test [frame-count]")
		}

		room, roomErr := activeTerminalRoom(state)
		if roomErr != nil {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(room); err != nil {
			return false, err
		}

		if err := ensureMicrophoneStopped(state); err != nil {
			return false, err
		}

		frameCount := defaultTestFrameCount

		if len(fields) == 2 {
			value, err := strconv.Atoi(fields[1])
			if err != nil || value < 1 || value > maxTestFrameCount {
				return false, fmt.Errorf(
					"frame count must be between 1 and %d",
					maxTestFrameCount,
				)
			}

			frameCount = value
		}

		commandCtx, cancel := context.WithTimeout(
			ctx,
			time.Duration(frameCount)*testFrameInterval+
				commandTimeout,
		)
		defer cancel()

		if err := sendSyntheticFrames(
			commandCtx,
			session,
			state,
			frameCount,
		); err != nil {
			return false, err
		}

		return false, nil

	case "release":
		if len(fields) != 1 {
			return false, errors.New("usage: release")
		}

		room, err := activeTerminalRoom(state)
		if err != nil {
			return false, errors.New("no room selected")
		}

		if room.leaseID == "" {
			return false, errors.New("there is no active PTT lease")
		}

		if err := releaseFloor(ctx, session, state, room); err != nil {
			return false, err
		}

		fmt.Println("PTT released.")

		return false, nil

	case "leave":
		if len(fields) != 1 {
			return false, errors.New("usage: leave")
		}

		room, roomErr := activeTerminalRoom(state)
		if roomErr != nil {
			return false, errors.New("not joined to a room")
		}

		if room.leaseID != "" {
			if err := releaseFloor(ctx, session, state, room); err != nil {
				return false, err
			}
		}
		leavingRoomID := room.roomID

		// Primeiro solicita a saída ao servidor.
		commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)

		left, err := session.LeaveRoom(
			commandCtx,
			leavingRoomID,
		)

		cancel()

		if err != nil {
			return false, err
		}

		fmt.Printf("Left room: %s\n", left.RoomID)

		// Remove os recursos locais associados à sala.
		state.roomAudioBuffers.Remove(leavingRoomID)
		state.roomAudioPlayback.RemoveRoom(leavingRoomID)

		state.roomRegistry.ClearTransmitting(leavingRoomID)

		if err := state.roomRegistry.Remove(leavingRoomID); err != nil {
			return false, fmt.Errorf(
				"remove local room state: %w",
				err,
			)
		}

		nextRoom, err := state.roomRegistry.Active()
		if err != nil {
			fmt.Println("No rooms selected.")
		} else {
			fmt.Printf("Selected room: %s\n", nextRoom.roomID)
		}

		return false, nil
	case "send-wave-signal":
		if len(fields) != 2 {
			return false, errors.New("usage: send-wave-signal <freqHz>")
		}

		room, roomErr := activeTerminalRoom(state)
		if roomErr != nil {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(room); err != nil {
			return false, err
		}

		if err := ensureMicrophoneStopped(state); err != nil {
			return false, err
		}

		frequencyHz, err := strconv.ParseFloat(fields[1], 64)
		if err != nil {
			return false, errors.New("frequency must be a valid number")
		}

		commandCtx, cancel := context.WithTimeout(
			ctx,
			waveDuration+commandTimeout,
		)
		defer cancel()

		if err := sendWaveSignal(
			commandCtx,
			session,
			state,
			frequencyHz,
		); err != nil {
			return false, err
		}

		return false, nil

	case "send-mic":
		if len(fields) > 2 {
			return false, errors.New("usage: send-mic [duration-seconds]")
		}

		room, roomErr := activeTerminalRoom(state)
		if roomErr != nil {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(room); err != nil {
			return false, err
		}

		if err := ensureMicrophoneStopped(state); err != nil {
			return false, err
		}

		durationSeconds := defaultMicrophoneDurationSeconds

		if len(fields) == 2 {
			value, err := strconv.Atoi(fields[1])
			if err != nil ||
				value < 1 ||
				value > maxMicrophoneDurationSeconds {
				return false, fmt.Errorf(
					"duration must be between 1 and %d seconds",
					maxMicrophoneDurationSeconds,
				)
			}

			durationSeconds = value
		}

		duration := time.Duration(durationSeconds) * time.Second

		commandCtx, cancel := context.WithTimeout(
			ctx,
			duration+commandTimeout,
		)
		defer cancel()

		if err := sendMicrophone(
			commandCtx,
			session,
			state,
			duration,
		); err != nil {
			return false, err
		}

		return false, nil

	case "mic-start":
		if len(fields) != 1 {
			return false, errors.New("usage: mic-start")
		}

		room, roomErr := activeTerminalRoom(state)
		if roomErr != nil {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(room); err != nil {
			return false, err
		}

		if err := ensureMicrophoneStopped(state); err != nil {
			return false, err
		}

		if err := startMicrophone(ctx, session, state); err != nil {
			return false, err
		}

		return false, nil
	case "mic-stop":
		microphone := state.microphone

		if microphone == nil {
			return false, errors.New("microphone is not active")
		}

		if err := stopMicrophone(ctx, state); err != nil {
			return false, err
		}

		fmt.Printf(
			"Microphone stopped. Last sequence: %d\n",
			microphone.sequence,
		)

		return false, nil

	case "status":

		room, roomErr := activeTerminalRoom(state)

		if roomErr != nil {
			room = nil
		}

		roomID := ""
		leaseID := ""

		if room != nil {
			roomID = room.roomID
			leaseID = room.leaseID
		}

		fmt.Printf("Room: %s\n", displayValue(roomID))
		fmt.Printf("PTT lease: %s\n", displayValue(leaseID))

		if state.roomAudioBuffers != nil {
			roomStats := state.roomAudioBuffers.Stats()

			if len(roomStats) > 0 {
				fmt.Println("Audio statistics by room:")

				for roomID, stats := range roomStats {
					fmt.Printf("  Room: %s\n", roomID)
					fmt.Printf("    Received:       %d\n", stats.FramesReceived)
					fmt.Printf("    Played:         %d\n", stats.FramesPlayed)
					fmt.Printf("    Lost:           %d\n", stats.FramesLost)
					fmt.Printf("    Dropped:        %d\n", stats.FramesDropped)
					fmt.Printf("    DTX inferred:   %d\n", stats.DTXFrames)
					fmt.Printf("    Buffered:       %d\n", stats.BufferedFrames)
					fmt.Printf("    Underruns:      %d\n", stats.BufferUnderruns)
				}
			}
		}

		if room != nil {
			fmt.Printf("Audio sequence: %d\n", room.sequence)
			fmt.Printf("Audio timestamp: %d\n", room.audioTimestamp)
			fmt.Printf("DTX suppressed frames: %d\n", room.suppressedFrames)
		} else {
			fmt.Println("Audio sequence: 0")
			fmt.Println("Audio timestamp: 0")
			fmt.Println("DTX suppressed frames: 0")
		}

		if state.microphone != nil {
			select {
			case <-state.microphone.done:
				err := collectMicrophoneResult(state)

				if err != nil {
					fmt.Printf("Microphone: stopped (%v)\n", err)
				} else {
					fmt.Println("Microphone: stopped")
				}

			default:
				fmt.Println("Microphone: transmitting")
			}
		}

		if room != nil && room.leaseKeeper != nil {
			select {
			case <-room.leaseKeeper.Done():
				fmt.Printf(
					"PTT renewal: stopped (%v)\n",
					room.leaseKeeper.Err(),
				)
			default:
				fmt.Printf(
					"PTT expires at: %s\n",
					room.leaseKeeper.ExpiresAt().Format(time.RFC3339),
				)
			}
		}

		return false, nil

	case "quit", "exit":
		return true, nil

	default:
		return false, fmt.Errorf(
			"unknown command %q; type help",
			fields[0],
		)
	}
}

func sendSyntheticFrames(
	ctx context.Context,
	session *application.Session,
	state *terminalState,
	count int,
) error {
	encoder, err := opusaudio.NewDefaultEncoder()
	if err != nil {
		return fmt.Errorf("create Opus encoder: %w", err)
	}

	frameSamples := encoder.FrameSamples()
	pcm := make([]int16, frameSamples*opusaudio.DefaultChannels)

	fmt.Printf("Sending %d synthetic Opus silence frames...\n", count)

	room, err := activeTerminalRoom(state)
	if err != nil {
		return errors.New("join a room first")
	}

	for i := 0; i < count; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(testFrameInterval):
			}
		}

		payload, err := encoder.Encode(pcm)
		if err != nil {
			return fmt.Errorf("encode silence frame: %w", err)
		}

		flags := protocol.AudioFlags(0)

		if i == 0 {
			flags |= protocol.AudioFlagTalkspurtStart
		}

		if i == count-1 {
			flags |= protocol.AudioFlagTalkspurtEnd
		}

		if err := requireActiveLease(room); err != nil {
			return err
		}

		if err := sendEncodedAudioFrame(
			ctx,
			session,
			state,
			payload,
			flags,
			frameSamples,
		); err != nil {
			return err
		}
	}

	return nil
}

func releaseFloor(
	ctx context.Context,
	session *application.Session,
	state *terminalState,
	room *terminalRoomState,
) error {
	if room == nil || room.leaseID == "" {
		return errors.New("there is no active PTT lease")
	}

	commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	var microphoneErr error

	if state != nil &&
		state.microphone != nil &&
		state.microphone.roomID == room.roomID {

		microphoneErr = stopMicrophone(commandCtx, state)

		if errors.Is(microphoneErr, errMicrophoneStopIncomplete) {
			return microphoneErr
		}

		if errors.Is(microphoneErr, application.ErrAudioLeaseInactive) {
			log.Printf("microphone stopped because PTT lease is inactive")
			microphoneErr = nil
		}
	}

	if errors.Is(microphoneErr, application.ErrAudioLeaseInactive) {
		fmt.Println("[mic] transmission stopped: PTT lease inactive")
		microphoneErr = nil
	}

	var (
		result application.FloorReleaseResult
		err    error
	)

	if room.leaseKeeper != nil {
		result, err = room.leaseKeeper.Release(commandCtx)
	} else {
		result, err = session.ReleaseFloor(
			commandCtx,
			room.roomID,
			room.leaseID,
		)
	}

	if err != nil {
		return errors.Join(microphoneErr, err)
	}

	if result.Expired != nil {
		room.leaseID = ""
		room.leaseKeeper = nil

		state.roomRegistry.ClearTransmitting(room.roomID)

		fmt.Println("PTT lease had already expired.")
		return microphoneErr
	}

	if result.Released == nil {
		return errors.Join(
			microphoneErr,
			errors.New("invalid PTT release response"),
		)
	}

	room.leaseID = ""
	room.leaseKeeper = nil

	state.roomRegistry.ClearTransmitting(room.roomID)

	return microphoneErr
}

func cleanupSession(
	session *application.Session,
	state *terminalState,
) {
	if state == nil {
		return
	}

	// Primeiro tentamos encerrar o microfone normalmente,
	// permitindo que o transmissor envie TalkspurtEnd.
	if state.microphone != nil {
		stopCtx, stopCancel := context.WithTimeout(
			context.Background(),
			commandTimeout,
		)

		stopErr := stopMicrophone(stopCtx, state)
		stopCancel()

		// Se a parada normal excedeu o timeout, usamos
		// o cancelamento do contexto como mecanismo de emergência.
		if errors.Is(stopErr, errMicrophoneStopIncomplete) {
			run := state.microphone

			if run != nil && run.cancel != nil {
				run.cancel()
			}

			forceCtx, forceCancel := context.WithTimeout(
				context.Background(),
				commandTimeout,
			)

			forceErr := stopMicrophone(forceCtx, state)
			forceCancel()

			if errors.Is(forceErr, errMicrophoneStopIncomplete) {
				log.Printf(
					"could not stop microphone during session cleanup: %v",
					forceErr,
				)

				// Não removemos as salas enquanto o transmissor
				// ainda pode estar ativo. O fechamento da sessão
				// será realizado pelo encerramento de run().
				return
			}

			if forceErr != nil {
				log.Printf(
					"microphone stopped with error during session cleanup: %v",
					forceErr,
				)
			}
		} else if stopErr != nil {
			log.Printf(
				"stop microphone during session cleanup: %v",
				stopErr,
			)
		}
	}

	if state.roomRegistry == nil {
		return
	}

	rooms := state.roomRegistry.List()

	for _, room := range rooms {
		// Cada liberação recebe um contexto independente.
		if room.leaseID != "" {
			releaseCtx, releaseCancel := context.WithTimeout(
				context.Background(),
				commandTimeout,
			)

			err := releaseFloor(
				releaseCtx,
				session,
				state,
				room,
			)

			releaseCancel()

			if err != nil {
				log.Printf(
					"release PTT lease for room %s: %v",
					room.roomID,
					err,
				)
			}
		}

		// A saída da sala também recebe seu próprio timeout.
		leaveCtx, leaveCancel := context.WithTimeout(
			context.Background(),
			commandTimeout,
		)

		_, err := session.LeaveRoom(
			leaveCtx,
			room.roomID,
		)

		leaveCancel()

		if err != nil {
			log.Printf(
				"leave room %s: %v",
				room.roomID,
				err,
			)
		}

		if state.roomAudioBuffers != nil {
			state.roomAudioBuffers.Remove(room.roomID)
		}

		if state.roomAudioPlayback != nil {
			state.roomAudioPlayback.RemoveRoom(room.roomID)
		}

		state.roomRegistry.ClearTransmitting(room.roomID)

		_ = state.roomRegistry.Remove(room.roomID)
	}
}

func observeSession(
	session *application.Session,
	roomAudioBuffers *application.RoomAudioJitterBuffers,
) {
	events := session.Events()
	audioFrames := session.AudioFrames()

	for events != nil || audioFrames != nil {
		select {
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}

			fmt.Printf(
				"\n[event] type=%s payload=%s\n",
				event.Type,
				event.Payload,
			)

		case frame, ok := <-audioFrames:
			if !ok {
				roomAudioBuffers.FlushAll()
				audioFrames = nil
				continue
			}

			if err := roomAudioBuffers.Push(frame); err != nil {
				fmt.Printf(
					"\n[audio] room=%s sequence=%d: %v\n",
					frame.RoomID,
					frame.Sequence,
					err,
				)
			}

		case <-session.Done():
			return
		}
	}
}

func sendWaveSignal(
	ctx context.Context,
	session *application.Session,
	state *terminalState,
	frequencyHz float64,
) error {
	encoder, err := opusaudio.NewDefaultEncoder()
	if err != nil {
		return fmt.Errorf("create Opus encoder: %w", err)
	}

	frameSamples := encoder.FrameSamples()

	generator, err := application.NewSineWaveGenerator(
		frequencyHz,
		opusaudio.DefaultSampleRate,
		frameSamples,
		waveAmplitude,
	)
	if err != nil {
		return err
	}

	frameCount := int(waveDuration / testFrameInterval)

	fmt.Printf(
		"Sending %.2f Hz sine wave for %s (%d Opus frames)...\n",
		frequencyHz,
		waveDuration,
		frameCount,
	)

	ticker := time.NewTicker(testFrameInterval)
	defer ticker.Stop()

	for i := 0; i < frameCount; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}

		pcm := generator.NextFrame()

		payload, err := encoder.Encode(pcm)
		if err != nil {
			return fmt.Errorf("encode sine wave frame: %w", err)
		}

		flags := protocol.AudioFlags(0)

		if i == 0 {
			flags |= protocol.AudioFlagTalkspurtStart
		}

		if i == frameCount-1 {
			flags |= protocol.AudioFlagTalkspurtEnd
		}

		if err := sendEncodedAudioFrame(
			ctx,
			session,
			state,
			payload,
			flags,
			frameSamples,
		); err != nil {
			return err
		}

		if (i+1)%25 == 0 {
			fmt.Printf("Sent %d/%d frames\n", i+1, frameCount)
		}
	}

	fmt.Println("Wave signal sent.")

	return nil
}

func sendMicrophone(
	ctx context.Context,
	session *application.Session,
	state *terminalState,
	duration time.Duration,
) error {
	encoder, err := opusaudio.NewDefaultEncoder()
	if err != nil {
		return fmt.Errorf("create Opus encoder: %w", err)
	}

	frameSamples := encoder.FrameSamples()

	input, err := malgoaudio.NewInput(
		opusaudio.DefaultSampleRate,
		opusaudio.DefaultChannels,
		frameSamples,
	)
	if err != nil {
		return fmt.Errorf("initialize microphone: %w", err)
	}
	defer input.Close()

	if err := input.Start(); err != nil {
		return fmt.Errorf("start microphone: %w", err)
	}

	fmt.Printf(
		"Microphone active for %s. Speak now...\n",
		duration,
	)

	frames := input.Frames()

	timer := time.NewTimer(duration)
	defer timer.Stop()

	var (
		pendingPayload []byte
		sentFrames     int
	)

	// Mantém um pacote pendente para que o último frame
	// possa receber o marcador TalkspurtEnd.
	sendPending := func(end bool) error {
		if len(pendingPayload) == 0 {
			return nil
		}

		flags := protocol.AudioFlags(0)

		if sentFrames == 0 {
			flags |= protocol.AudioFlagTalkspurtStart
		}

		if end {
			flags |= protocol.AudioFlagTalkspurtEnd
		}

		if err := sendEncodedAudioFrame(
			ctx,
			session,
			state,
			pendingPayload,
			flags,
			frameSamples,
		); err != nil {
			return err
		}

		sentFrames++
		pendingPayload = nil

		if sentFrames%25 == 0 {
			fmt.Printf("Sent %d microphone frames\n", sentFrames)
		}

		return nil
	}

	acceptPCMFrame := func(pcm []int16) error {
		payload, err := encoder.Encode(pcm)
		if err != nil {
			return fmt.Errorf("encode microphone audio: %w", err)
		}

		// Envia o pacote anterior sem o marcador de fim.
		if len(pendingPayload) > 0 {
			if err := sendPending(false); err != nil {
				return err
			}
		}

		pendingPayload = payload

		return nil
	}

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()

		case <-timer.C:
			// Interrompe a captura e aguarda o consumidor terminar.
			if err := input.Close(); err != nil {
				return fmt.Errorf("stop microphone: %w", err)
			}

			// Processa os frames que já estavam na fila.
			for pcm := range frames {
				if err := acceptPCMFrame(pcm); err != nil {
					return err
				}
			}

			if len(pendingPayload) == 0 {
				return errors.New("no audio frames captured from microphone")
			}

			// Marca o último pacote da transmissão.
			if err := sendPending(true); err != nil {
				return err
			}

			fmt.Printf(
				"Microphone transmission finished: %d frames sent\n",
				sentFrames,
			)

			return nil

		case pcm, ok := <-frames:
			if !ok {
				if err := sendPending(true); err != nil {
					return err
				}

				return nil
			}

			if err := acceptPCMFrame(pcm); err != nil {
				return err
			}
		}
	}
}

func sendEncodedAudioFrame(
	ctx context.Context,
	session *application.Session,
	state *terminalState,
	payload []byte,
	flags protocol.AudioFlags,
	frameSamples int,
) error {
	room, err := activeTerminalRoom(state)
	if err != nil {
		return errors.New("join a room before sending audio")
	}

	if err := requireActiveLease(room); err != nil {
		return err
	}

	nextSequence := room.sequence + 1

	frame, err := protocol.EncodeAudioFrame(protocol.AudioFrame{
		Flags:     flags,
		RoomID:    room.roomID,
		Sequence:  nextSequence,
		Timestamp: room.audioTimestamp,
		Payload:   payload,
	})
	if err != nil {
		return fmt.Errorf("encode audio frame: %w", err)
	}

	if err := session.SendAudio(ctx, frame); err != nil {
		return fmt.Errorf(
			"send audio frame %d: %w",
			nextSequence,
			err,
		)
	}

	room.sequence = nextSequence
	room.audioTimestamp += uint32(frameSamples)

	return nil
}

func activeTerminalRoom(
	state *terminalState,
) (*terminalRoomState, error) {
	if state == nil || state.roomRegistry == nil {
		return nil, errTerminalRoomNotJoined
	}

	return state.roomRegistry.Active()
}

func displayValue(value string) string {
	if value == "" {
		return "(none)"
	}

	return value
}

func hasActiveLease(room *terminalRoomState) bool {
	if room == nil || room.leaseID == "" || room.leaseKeeper == nil {
		return false
	}

	select {
	case <-room.leaseKeeper.Done():
		return false
	default:
		return true
	}
}

func requireActiveLease(room *terminalRoomState) error {
	if room == nil || room.leaseID == "" {
		return errors.New("request PTT before sending audio")
	}

	if hasActiveLease(room) {
		return nil
	}

	if room.leaseKeeper != nil {
		if err := room.leaseKeeper.Err(); err != nil {
			return fmt.Errorf("PTT lease is no longer active: %w", err)
		}
	}

	return errors.New(
		"PTT lease renewal has stopped; release and request PTT again",
	)
}

func observeFloorLease(keeper *application.FloorLeaseKeeper) {
	<-keeper.Done()

	if err := keeper.Err(); err != nil {
		fmt.Printf("\n[ptt] automatic renewal stopped: %v\n", err)
	}
}

func startMicrophone(
	ctx context.Context,
	session *application.Session,
	state *terminalState,
) error {
	room, roomErr := activeTerminalRoom(state)
	if roomErr != nil {
		return errors.New("join a room first")
	}

	if room.leaseKeeper == nil {
		return errors.New("automatic PTT lease management is not active")
	}

	encoder, err := opusaudio.NewVoiceEncoder()
	if err != nil {
		return fmt.Errorf("create Opus encoder: %w", err)
	}

	frameSamples := encoder.FrameSamples()

	input, err := malgoaudio.NewInput(
		opusaudio.DefaultSampleRate,
		opusaudio.DefaultChannels,
		frameSamples,
	)
	if err != nil {
		return fmt.Errorf("initialize microphone: %w", err)
	}

	transmitter, err := application.NewMicrophoneTransmitter(
		input,
		encoder,
		session,
		room.leaseKeeper,
		room.roomID,
		frameSamples,
		room.sequence,
		room.audioTimestamp,
	)
	if err != nil {
		_ = input.Close()
		return fmt.Errorf("create microphone transmitter: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)

	run := &microphoneRun{
		roomID: room.roomID,
		stop:   make(chan struct{}),
		done:   make(chan struct{}),
		cancel: cancel,
	}

	state.microphone = run

	go func() {
		position, runErr := transmitter.Run(runCtx, run.stop)

		run.sequence = position.Sequence
		run.timestamp = position.Timestamp
		run.suppressedFrames = position.SuppressedFrames
		run.err = runErr

		cancel()
		close(run.done)
	}()

	fmt.Println("Microphone transmission started.")
	fmt.Println("Use 'mic-stop' to finish.")

	return nil
}

func collectMicrophoneResult(state *terminalState) error {
	if state.microphone == nil {
		return nil
	}

	run := state.microphone

	select {
	case <-run.done:
	default:
		return errors.New("microphone is still running")
	}

	room, exists := state.roomRegistry.Get(run.roomID)
	if exists {
		room.sequence = run.sequence
		room.audioTimestamp = run.timestamp
		room.suppressedFrames += run.suppressedFrames
	}

	state.microphone = nil

	run.cancel()

	return run.err
}

func ensureMicrophoneStopped(state *terminalState) error {
	if state.microphone == nil {
		return nil
	}

	select {
	case <-state.microphone.done:
		if err := collectMicrophoneResult(state); err != nil {
			return fmt.Errorf("previous microphone transmission: %w", err)
		}

		return nil

	default:
		return errors.New(
			"microphone is already transmitting; run mic-stop first",
		)
	}
}

func stopMicrophone(
	ctx context.Context,
	state *terminalState,
) error {
	if state.microphone == nil {
		return nil
	}

	if ctx == nil {
		return application.ErrInvalidContext
	}

	run := state.microphone

	select {
	case <-run.done:
	default:
		run.stopOnce.Do(func() {
			close(run.stop)
		})
	}

	select {
	case <-run.done:
	case <-ctx.Done():
		return errors.Join(
			errMicrophoneStopIncomplete,
			ctx.Err(),
		)
	}

	err := collectMicrophoneResult(state)

	// O cancelamento do contexto principal durante o encerramento
	// do terminal é considerado uma parada normal.
	if errors.Is(err, context.Canceled) {
		return nil
	}

	return err
}

func runAudioPlayback(
	session *application.Session,
	playback *application.RoomAudioPlayback,
	roomAudioBuffers *application.RoomAudioJitterBuffers,
) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	// 48 kHz, mono, 20 ms = 960 samples.
	silenceSamples := opusaudio.DefaultSampleRate / 50 *
		opusaudio.DefaultChannels

	for {
		select {
		case <-session.Done():
			return

		case <-ticker.C:
			frames := roomAudioBuffers.PopAll()

			if err := playback.PlayTick(
				frames,
				silenceSamples,
			); err != nil {
				fmt.Fprintf(
					os.Stderr,
					"\n[audio] playback error: %v\n",
					err,
				)
			}
		}
	}
}

func printHelp() {
	fmt.Println()
	fmt.Println("Available commands:")
	fmt.Println("  join <room-id>       Join a room")
	fmt.Println("  rooms                List joined rooms")
	fmt.Println("  use <room-id>        Select active room")
	fmt.Println("  ptt                  Request transmission floor")
	fmt.Println("  send-test [count]    Send synthetic Opus silence frames")
	fmt.Println("  send-wave-signal <freqHz>  Send a 3-second sine wave")
	fmt.Println("  send-mic [seconds]   Capture and transmit microphone audio")
	fmt.Println("  mic-start            Start continuous microphone transmission")
	fmt.Println("  mic-stop             Stop microphone transmission")
	fmt.Println("  release              Release transmission floor")
	fmt.Println("  leave                Leave current room")
	fmt.Println("  status               Show session state")
	fmt.Println("  help                 Show this help")
	fmt.Println("  quit                 Close terminal")
	fmt.Println()
}
