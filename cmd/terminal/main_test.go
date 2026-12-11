package main

import (
	"context"
	"testing"
)

func TestNoiseCommandTogglesSuppression(t *testing.T) {
	tests := []struct {
		name    string
		command []string
		want    bool
	}{
		{
			name:    "enable",
			command: []string{"noise", "on"},
			want:    true,
		},
		{
			name:    "disable",
			command: []string{"noise", "off"},
			want:    false,
		},
		{
			name:    "case insensitive enable",
			command: []string{"noise", "ON"},
			want:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			state := &terminalState{}

			_, err := executeCommand(
				context.Background(),
				nil,
				state,
				tt.command,
			)
			if err != nil {
				t.Fatal(err)
			}

			if state.noiseSuppressionEnabled != tt.want {
				t.Fatalf(
					"noise suppression: got %v, want %v",
					state.noiseSuppressionEnabled,
					tt.want,
				)
			}
		})
	}
}

func TestNoiseCommandRejectsInvalidArguments(t *testing.T) {
	tests := [][]string{
		{"noise"},
		{"noise", "invalid"},
		{"noise", "on", "extra"},
	}

	for _, command := range tests {
		t.Run(command[len(command)-1], func(t *testing.T) {
			state := &terminalState{}

			_, err := executeCommand(
				context.Background(),
				nil,
				state,
				command,
			)

			if err == nil {
				t.Fatal("expected command error")
			}
		})
	}
}
