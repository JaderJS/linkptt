package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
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
	"github.com/JaderJS/linkptt/pkg/protocol"
)

const (
	defaultServerEndpoint = "ws://127.0.0.1:8080/ws"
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
	roomID      string
	leaseID     string
	leaseKeeper *application.FloorLeaseKeeper
	microphone  *microphoneRun

	sequence         uint32
	audioTimestamp   uint32
	suppressedFrames uint64

	jitterBuffer *application.AudioJitterBuffer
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
	decoder, err := opusaudio.NewDefaultDecoder()
	if err != nil {
		_ = session.Close()
		return fmt.Errorf("create Opus decoder: %w", err)
	}

	audioOutput, err := otoaudio.NewOutput(
		opusaudio.DefaultSampleRate,
		opusaudio.DefaultChannels,
	)
	if err != nil {
		_ = session.Close()
		return fmt.Errorf("initialize audio output: %w", err)
	}

	playback, err := application.NewAudioPlayback(
		decoder,
		audioOutput,
	)
	if err != nil {
		_ = audioOutput.Close()
		_ = session.Close()
		return fmt.Errorf("create audio playback: %w", err)
	}

	jitterBuffer := application.NewDefaultAudioJitterBuffer()

	fmt.Printf("@LinkPTT/terminal: connected to %s\n", *endpoint)
	fmt.Println("@LinkPTT/terminal: audio output initialized")

	observerDone := make(chan struct{})
	playbackDone := make(chan struct{})
	go func() {
		defer close(observerDone)
		observeSession(session, jitterBuffer)
	}()

	go func() {
		defer close(playbackDone)
		runAudioPlayback(session, playback, jitterBuffer)
	}()

	defer func() {
		_ = session.Close()

		<-observerDone
		<-playbackDone

		if err := playback.Close(); err != nil {
			fmt.Fprintf(os.Stderr, "audio shutdown: %v\n", err)
		}
	}()

	return runConsole(ctx, session, jitterBuffer)
}

func runConsole(
	ctx context.Context,
	session *application.Session,
	jitterBuffer *application.AudioJitterBuffer,
) error {
	state := &terminalState{
		jitterBuffer: jitterBuffer,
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

		if state.roomID != "" {
			return false, errors.New("already joined to a room")
		}

		commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		joined, err := session.JoinRoom(commandCtx, fields[1])
		if err != nil {
			return false, err
		}

		state.roomID = joined.RoomID

		fmt.Printf("Joined room: %s\n", joined.RoomID)
		fmt.Printf("Participant ID: %s\n", joined.ParticipantID)

		return false, nil
	case "ptt":
		if len(fields) != 1 {
			return false, errors.New("usage: ptt")
		}

		if state.roomID == "" {
			return false, errors.New("join a room first")
		}

		if state.leaseID != "" {
			if hasActiveLease(state) {
				return false, errors.New("PTT is already granted")
			}

			return false, errors.New(
				"previous PTT lease is no longer active; run release before requesting again",
			)
		}

		commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		result, err := session.RequestFloor(
			commandCtx,
			state.roomID,
		)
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

		// Guardamos o lease imediatamente para não perdermos
		// a referência caso a inicialização do keeper falhe.
		state.leaseID = result.Granted.LeaseID

		keeper, err := application.NewFloorLeaseKeeper(
			ctx,
			session,
			*result.Granted,
		)
		if err != nil {
			// Tentamos liberar mesmo se o contexto principal
			// estiver sendo encerrado.
			releaseCtx, releaseCancel := context.WithTimeout(
				context.Background(),
				commandTimeout,
			)

			_, releaseErr := session.ReleaseFloor(
				releaseCtx,
				result.Granted.RoomID,
				result.Granted.LeaseID,
			)

			releaseCancel()

			if releaseErr == nil {
				state.leaseID = ""
			}

			if releaseErr != nil {
				return false, fmt.Errorf(
					"initialize lease renewal: %w; failed to release lease: %v",
					err,
					releaseErr,
				)
			}

			return false, fmt.Errorf("initialize lease renewal: %w", err)
		}

		state.leaseKeeper = keeper

		go observeFloorLease(keeper)

		fmt.Printf("PTT granted. Lease: %s\n", state.leaseID)
		fmt.Println("Automatic PTT renewal enabled")

		return false, nil

	case "send-test":
		if len(fields) > 2 {
			return false, errors.New("usage: send-test [frame-count]")
		}

		if state.roomID == "" {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(state); err != nil {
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

		if state.leaseID == "" {
			return false, errors.New("there is no active PTT lease")
		}

		if err := releaseFloor(ctx, session, state); err != nil {
			return false, err
		}

		fmt.Println("PTT released.")

		return false, nil

	case "leave":
		if len(fields) != 1 {
			return false, errors.New("usage: leave")
		}

		if state.roomID == "" {
			return false, errors.New("not joined to a room")
		}

		if state.leaseID != "" {
			if err := releaseFloor(ctx, session, state); err != nil {
				return false, err
			}
		}

		commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)
		defer cancel()

		left, err := session.LeaveRoom(
			commandCtx,
			state.roomID,
		)
		if err != nil {
			return false, err
		}

		fmt.Printf("Left room: %s\n", left.RoomID)

		state.roomID = ""
		state.leaseID = ""

		return false, nil

	case "send-wave-signal":
		if len(fields) != 2 {
			return false, errors.New("usage: send-wave-signal <freqHz>")
		}

		if state.roomID == "" {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(state); err != nil {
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

		if state.roomID == "" {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(state); err != nil {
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

		if state.roomID == "" {
			return false, errors.New("join a room first")
		}

		if err := requireActiveLease(state); err != nil {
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
		if len(fields) != 1 {
			return false, errors.New("usage: mic-stop")
		}

		if state.microphone == nil {
			return false, errors.New("microphone is not active")
		}

		if err := stopMicrophone(ctx, state); err != nil {
			return false, err
		}

		fmt.Printf(
			"Microphone stopped. Last sequence: %d\n",
			state.sequence,
		)

		return false, nil

	case "status":
		fmt.Printf("Room: %s\n", displayValue(state.roomID))
		fmt.Printf("PTT lease: %s\n", displayValue(state.leaseID))

		if state.jitterBuffer != nil {
			stats := state.jitterBuffer.Stats()

			fmt.Println("Audio statistics:")
			fmt.Printf("  Received:    %d\n", stats.FramesReceived)
			fmt.Printf("  Played:      %d\n", stats.FramesPlayed)
			fmt.Printf("  Lost:        %d\n", stats.FramesLost)
			fmt.Printf("  Dropped:     %d\n", stats.FramesDropped)
			fmt.Printf("  Duplicates:  %d\n", stats.DuplicateFrames)
			fmt.Printf("  Out of order:%d\n", stats.OutOfOrderFrames)
			fmt.Printf("  Underruns:   %d\n", stats.BufferUnderruns)
			fmt.Printf("  Buffered:    %d\n", stats.BufferedFrames)
			fmt.Printf("  DTX inferred:       %d\n", stats.DTXFrames)
			fmt.Printf("  Silence played:     %d\n", stats.SilenceFramesPlayed)
		}

		fmt.Printf("Audio sequence: %d\n", state.sequence)
		fmt.Printf("Audio timestamp: %d\n", state.audioTimestamp)
		fmt.Printf("DTX suppressed frames: %d\n", state.suppressedFrames)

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

		if state.leaseKeeper != nil {
			select {
			case <-state.leaseKeeper.Done():
				fmt.Printf(
					"PTT renewal: stopped (%v)\n",
					state.leaseKeeper.Err(),
				)
			default:
				fmt.Printf(
					"PTT expires at: %s\n",
					state.leaseKeeper.ExpiresAt().Format(time.RFC3339),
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

		if err := requireActiveLease(state); err != nil {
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
) error {
	commandCtx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	microphoneErr := stopMicrophone(commandCtx, state)

	// Se o microfone não conseguiu parar dentro do prazo,
	// não liberamos o lease enquanto ele ainda pode transmitir.
	if errors.Is(microphoneErr, errMicrophoneStopIncomplete) {
		return microphoneErr
	}

	// Se a autorização foi perdida, o transmissor já foi interrompido.
	if errors.Is(microphoneErr, application.ErrAudioLeaseInactive) {
		fmt.Println("[mic] transmission stopped: PTT lease inactive")
		microphoneErr = nil
	}

	var (
		result application.FloorReleaseResult
		err    error
	)

	if state.leaseKeeper != nil {
		result, err = state.leaseKeeper.Release(commandCtx)
	} else {
		result, err = session.ReleaseFloor(
			commandCtx,
			state.roomID,
			state.leaseID,
		)
	}

	if err != nil {
		return errors.Join(microphoneErr, err)
	}

	if result.Expired != nil {
		state.leaseID = ""
		state.leaseKeeper = nil

		fmt.Println("PTT lease had already expired.")
		return microphoneErr
	}

	if result.Released == nil {
		return errors.Join(
			microphoneErr,
			errors.New("invalid PTT release response"),
		)
	}

	state.leaseID = ""
	state.leaseKeeper = nil

	return microphoneErr
}

func cleanupSession(
	session *application.Session,
	state *terminalState,
) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		commandTimeout,
	)
	defer cancel()

	_ = stopMicrophone(ctx, state)

	if state.leaseID != "" && state.roomID != "" {
		_ = releaseFloor(ctx, session, state)
	}

	if state.roomID != "" {
		_, _ = session.LeaveRoom(ctx, state.roomID)
	}
}

func observeSession(
	session *application.Session,
	jitterBuffer *application.AudioJitterBuffer,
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
				jitterBuffer.Flush()
				audioFrames = nil
				continue
			}

			if err := jitterBuffer.Push(frame); err != nil {
				fmt.Printf(
					"\n[audio] jitter buffer error sequence=%d: %v\n",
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
	if err := requireActiveLease(state); err != nil {
		return err
	}

	nextSequence := state.sequence + 1

	frame, err := protocol.EncodeAudioFrame(protocol.AudioFrame{
		Flags:     flags,
		Sequence:  nextSequence,
		Timestamp: state.audioTimestamp,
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

	state.sequence = nextSequence
	state.audioTimestamp += uint32(frameSamples)

	return nil
}

func displayValue(value string) string {
	if value == "" {
		return "(none)"
	}

	return value
}

func hasActiveLease(state *terminalState) bool {
	if state == nil || state.leaseID == "" {
		return false
	}

	if state.leaseKeeper == nil {
		return false
	}

	select {
	case <-state.leaseKeeper.Done():
		return false
	default:
		return true
	}
}

func requireActiveLease(state *terminalState) error {
	if state == nil || state.leaseID == "" {
		return errors.New("request PTT before sending audio")
	}

	if hasActiveLease(state) {
		return nil
	}

	if state.leaseKeeper != nil {
		if err := state.leaseKeeper.Err(); err != nil {
			return fmt.Errorf("PTT lease is no longer active: %w", err)
		}
	}

	return errors.New("PTT lease renewal has stopped; release and request PTT again")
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
	if state.leaseKeeper == nil {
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
		state.leaseKeeper,
		frameSamples,
		state.sequence,
		state.audioTimestamp,
	)
	if err != nil {
		_ = input.Close()
		return fmt.Errorf("create microphone transmitter: %w", err)
	}

	runCtx, cancel := context.WithCancel(ctx)

	run := &microphoneRun{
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

	state.sequence = run.sequence
	state.audioTimestamp = run.timestamp
	state.suppressedFrames += run.suppressedFrames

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
	playback *application.AudioPlayback,
	jitterBuffer *application.AudioJitterBuffer,
) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()

	// 48.000 samples/s, mono, 20 ms = 960 samples.
	silence := make([]int16,
		opusaudio.DefaultSampleRate/50*opusaudio.DefaultChannels,
	)

	for {
		select {
		case <-session.Done():
			return

		case <-ticker.C:
			frame, ok := jitterBuffer.Pop()

			if !ok {
				// Mantém a saída de áudio alimentada mesmo
				// quando não há pacotes disponíveis.
				if err := playback.PlayPCM(silence); err != nil {
					fmt.Fprintf(
						os.Stderr,
						"\n[audio] silence playback error: %v\n",
						err,
					)
					return
				}

				continue
			}

			// Um frame local com payload vazio representa silêncio DTX.
			// Não deve passar pelo decoder Opus.
			if len(frame.Payload) == 0 {
				if err := playback.PlayPCM(silence); err != nil {
					fmt.Fprintf(
						os.Stderr,
						"\n[audio] silence playback error: %v\n",
						err,
					)
					return
				}

				continue
			}

			if err := playback.PlayPacket(frame.Payload); err != nil {
				fmt.Printf(
					"\n[audio] playback error sequence=%d: %v\n",
					frame.Sequence,
					err,
				)
				continue
			}

			if frame.Flags&protocol.AudioFlagTalkspurtStart != 0 {
				fmt.Printf(
					"\n[audio] talkspurt started sequence=%d\n",
					frame.Sequence,
				)
			}

			if frame.Flags&protocol.AudioFlagTalkspurtEnd != 0 {
				fmt.Printf(
					"\n[audio] talkspurt finished sequence=%d\n",
					frame.Sequence,
				)
			}
		}
	}
}

func printHelp() {
	fmt.Println()
	fmt.Println("Available commands:")
	fmt.Println("  join <room-id>       Join a room")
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
