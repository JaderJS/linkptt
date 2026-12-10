package main

import (
	"reflect"
	"testing"
)

func TestParseWebSocketOriginPatterns(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    []string
		wantErr bool
	}{
		{
			name:  "empty configuration",
			input: "",
			want:  nil,
		},
		{
			name:  "multiple origins",
			input: "http://localhost:3000, https://dashboard.example.com",
			want: []string{
				"http://localhost:3000",
				"https://dashboard.example.com",
			},
		},
		{
			name:  "semicolon separator",
			input: "https://one.example.com;https://two.example.com",
			want: []string{
				"https://one.example.com",
				"https://two.example.com",
			},
		},
		{
			name:  "duplicate origins",
			input: "https://dashboard.example.com,https://dashboard.example.com",
			want: []string{
				"https://dashboard.example.com",
			},
		},
		{
			name:    "reject wildcard",
			input:   "https://*.example.com",
			wantErr: true,
		},
		{
			name:    "reject path",
			input:   "https://dashboard.example.com/app",
			wantErr: true,
		},
		{
			name:    "reject unsupported scheme",
			input:   "ws://dashboard.example.com",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseWebSocketOriginPatterns(tt.input)

			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, wantErr = %v", err, tt.wantErr)
			}

			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
		})
	}
}
