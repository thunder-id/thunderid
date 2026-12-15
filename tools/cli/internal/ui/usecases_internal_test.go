// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/thunder-id/thunderid/tools/cli/internal/commands/sample"
)

var agentInputs = []ConfigInput{
	{Key: "LLM_PROVIDER", Choices: []Choice{{Value: "anthropic"}, {Value: "gemini"}}},
	{Key: "LLM_API_KEY", Secret: true},
}

var shippedAgentEnv = map[string]string{
	"LLM_PROVIDER":     "anthropic",
	"LLM_API_KEY":      "your-api-key",
	"THUNDER_BASE_URL": "https://localhost:8090",
}

func TestSavedConfig(t *testing.T) {
	tests := []struct {
		name  string
		saved map[string]string
		want  map[string]string
	}{
		{
			name:  "the shipped placeholders are not answers",
			saved: shippedAgentEnv,
		},
		{
			name:  "a missing key is not an answer",
			saved: map[string]string{"LLM_PROVIDER": "gemini"},
		},
		{
			name: "a choice equal to the example is an answer",
			saved: map[string]string{
				"LLM_PROVIDER": "anthropic", "LLM_API_KEY": "real-key", "THUNDER_BASE_URL": "https://localhost:8090",
			},
			want: map[string]string{"LLM_PROVIDER": "anthropic", "LLM_API_KEY": "real-key"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := savedConfig(agentInputs, tt.saved, shippedAgentEnv)
			if tt.want == nil {
				if got != nil {
					t.Fatalf("expected the user to be asked, got %v", got)
				}
				return
			}
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want only the prompted keys %v", got, tt.want)
			}
			for k, v := range tt.want {
				if got[k] != v {
					t.Errorf("%s: got %q, want %q", k, got[k], v)
				}
			}
		})
	}
}

func TestSavedConfig_OptionalMayBeEmpty(t *testing.T) {
	got := savedConfig([]ConfigInput{{Key: "MODEL_NAME", Optional: true}}, nil, nil)
	if got == nil {
		t.Fatal("an optional input left empty must not force a prompt")
	}
}

// The sample ships ai-agent/.env as a copy of .env.example. When an earlier try-out
// already downloaded it, the agent try-out must still ask for the provider and key
// instead of launching the agent with the example API key.
func TestUsecaseConfigRequest_PromptsOverShippedEnv(t *testing.T) {
	root := t.TempDir()
	installPath := filepath.Join(root, "v1.1.1")
	agentDir := filepath.Join(sample.SampleDir(installPath, "wayfinder"), "ai-agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	shipped := []byte("LLM_PROVIDER=anthropic\nLLM_API_KEY=your-api-key\nTHUNDER_BASE_URL=https://localhost:8090\n")
	for _, name := range []string{".env", ".env.example"} {
		if err := os.WriteFile(filepath.Join(agentDir, name), shipped, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	m := NewReplModel("1.0.0", nil, installPath, false, false, nil)
	next := updateModel(t, m, usecaseConfigRequestMsg{
		sampleName: "wayfinder", inputs: agentInputs, envTarget: "ai-agent", features: []string{"ai"},
	})

	if !next.showUsecaseConfig || next.ucStep != 0 {
		t.Fatalf("expected the prompts from the first step: show=%v step=%d", next.showUsecaseConfig, next.ucStep)
	}
	if len(next.ucValues) != 0 {
		t.Fatalf("no shipped value may be carried into the collected config, got %v", next.ucValues)
	}
	if next.tryingOut {
		t.Fatal("the sample must not launch before the user answers")
	}
}
