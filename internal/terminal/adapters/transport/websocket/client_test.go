package websocket

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	coderws "github.com/coder/websocket"

	"github.com/JaderJS/linkptt/pkg/protocol"
)

func TestClientRoundTripsControlAndAudio(t *testing.T) {
	serverErrors := make(chan error, 1)

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			serverErrors <- serveTransportEcho(w, r)
		},
	))
	defer server.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")

	client, err := Dial(ctx, endpoint)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}
	defer client.Close()

	// Envia mensagem de controle.
	control, err := protocol.NewControlMessage(
		protocol.ControlTypeRoomJoin,
		"join-test",
		protocol.RoomJoinRequest{
			RoomID: "room-test",
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	encodedControl, err := protocol.EncodeControlMessage(control)
	if err != nil {
		t.Fatal(err)
	}

	if err := client.WriteControl(ctx, encodedControl); err != nil {
		t.Fatalf("WriteControl() error = %v", err)
	}

	// Recebe resposta de controle.
	controlResponse, err := client.Read(ctx)
	if err != nil {
		t.Fatalf("Read() control error = %v", err)
	}

	if controlResponse.Type != MessageText {
		t.Fatalf("message type = %v, want text", controlResponse.Type)
	}

	decodedControl, err := protocol.DecodeControlMessage(
		controlResponse.Payload,
	)
	if err != nil {
		t.Fatal(err)
	}

	if decodedControl.Type != protocol.ControlTypeRoomJoined {
		t.Fatalf(
			"control type = %s, want room.joined",
			decodedControl.Type,
		)
	}

	// Cria um frame de áudio sintético.
	packet, err := protocol.EncodeAudioFrame(
		protocol.AudioFrame{
			Sequence:  1,
			Timestamp: 960,
			Payload:   []byte{0x01, 0x02, 0x03, 0x04},
		},
	)
	if err != nil {
		t.Fatal(err)
	}

	// Envia o frame binário.
	if err := client.WriteAudio(ctx, packet); err != nil {
		t.Fatalf("WriteAudio() error = %v", err)
	}

	// Recebe o frame de volta.
	audioResponse, err := client.Read(ctx)
	if err != nil {
		t.Fatalf("Read() audio error = %v", err)
	}

	if audioResponse.Type != MessageBinary {
		t.Fatalf(
			"message type = %v, want binary",
			audioResponse.Type,
		)
	}

	if !bytes.Equal(audioResponse.Payload, packet) {
		t.Fatal("received audio differs from original")
	}

	if err := <-serverErrors; err != nil {
		t.Fatalf("echo server error = %v", err)
	}
}

func serveTransportEcho(
	w http.ResponseWriter,
	r *http.Request,
) error {
	conn, err := coderws.Accept(w, r, nil)
	if err != nil {
		return err
	}
	defer conn.CloseNow()

	ctx, cancel := context.WithTimeout(
		r.Context(),
		5*time.Second,
	)
	defer cancel()

	// Recebe controle.
	messageType, payload, err := conn.Read(ctx)
	if err != nil {
		return err
	}

	if messageType != coderws.MessageText {
		return fmt.Errorf("expected text message")
	}

	control, err := protocol.DecodeControlMessage(payload)
	if err != nil {
		return err
	}

	if control.Type != protocol.ControlTypeRoomJoin {
		return fmt.Errorf("expected room.join")
	}

	// Responde controle.
	response, err := protocol.NewControlMessage(
		protocol.ControlTypeRoomJoined,
		control.RequestID,
		protocol.RoomJoined{
			RoomID:        "room-test",
			ParticipantID: "terminal-test",
		},
	)
	if err != nil {
		return err
	}

	encodedResponse, err := protocol.EncodeControlMessage(response)
	if err != nil {
		return err
	}

	if err := conn.Write(
		ctx,
		coderws.MessageText,
		encodedResponse,
	); err != nil {
		return err
	}

	// Recebe áudio.
	messageType, payload, err = conn.Read(ctx)
	if err != nil {
		return err
	}

	if messageType != coderws.MessageBinary {
		return fmt.Errorf("expected binary message")
	}

	if _, err := protocol.DecodeAudioFrame(payload); err != nil {
		return err
	}

	// Devolve o frame sem modificações.
	return conn.Write(
		ctx,
		coderws.MessageBinary,
		payload,
	)
}
func TestClientPing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			conn, err := coderws.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()

			// A leitura contínua processa os frames Ping
			// e responde automaticamente com Pong.
			for {
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
		},
	))
	defer server.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")

	client, err := Dial(ctx, endpoint)
	if err != nil {
		t.Fatalf("Dial() error = %v", err)
	}

	readDone := make(chan error, 1)

	// Ping exige um leitor ativo na conexão.
	go func() {
		_, err := client.Read(context.Background())
		readDone <- err
	}()

	pingCtx, pingCancel := context.WithTimeout(
		ctx,
		time.Second,
	)
	defer pingCancel()

	if err := client.Ping(pingCtx); err != nil {
		t.Fatalf("Ping() error = %v", err)
	}

	if err := client.CloseNow(); err != nil {
		t.Fatalf("CloseNow() error = %v", err)
	}

	select {
	case <-readDone:
	case <-time.After(time.Second):
		t.Fatal("reader did not stop after connection closed")
	}
}

func TestDialWithOptionsSendsBearerToken(t *testing.T) {
	const expectedAuthorization = "Bearer test-access-token"

	receivedAuthorization := make(chan string, 1)

	server := httptest.NewServer(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			receivedAuthorization <- r.Header.Get("Authorization")

			conn, err := coderws.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer conn.CloseNow()

			for {
				if _, _, err := conn.Read(r.Context()); err != nil {
					return
				}
			}
		},
	))
	defer server.Close()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		5*time.Second,
	)
	defer cancel()

	endpoint := "ws" + strings.TrimPrefix(server.URL, "http")

	client, err := DialWithOptions(
		ctx,
		endpoint,
		DialOptions{
			AccessToken: "test-access-token",
		},
	)
	if err != nil {
		t.Fatalf("DialWithOptions() error = %v", err)
	}
	defer client.CloseNow()

	select {
	case got := <-receivedAuthorization:
		if got != expectedAuthorization {
			t.Fatalf(
				"Authorization = %q, want %q",
				got,
				expectedAuthorization,
			)
		}

	case <-ctx.Done():
		t.Fatal("server did not receive WebSocket handshake")
	}
}
