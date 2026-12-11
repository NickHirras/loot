package config_test

import (
	"strings"
	"testing"

	"github.com/nickhirras/loot/internal/config"
)

func TestAIOptIn(t *testing.T) {
	for _, key := range []string{"PROVIDER", "MODEL", "BASE_URL", "ALLOW_REMOTE"} {
		t.Setenv("LOOT_AI_"+key, "")
	}
	cfg, err := config.Load("", false)
	if err != nil || cfg.AI.Provider != "" {
		t.Fatalf("AI default: provider %q, err %v", cfg.AI.Provider, err)
	}
	for _, body := range []string{
		"provider: unknown", "provider: ollama",
		"provider: ollama, model: test, base_url: 'https://external.invalid'",
		"provider: ollama, model: test, base_url: 'http://external.invalid', allow_remote: true",
		"provider: ollama, model: test, base_url: 'https://ignored:secret@example.invalid', allow_remote: true",
		"provider: ollama, model: test, base_url: 'http://127.0.0.1/?key=secret'",
	} {
		if _, err := config.Load(writeConfig(t, "ai: {"+body+"}\n"), true); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("bad endpoint accepted or credentials echoed")
		}
	}
	t.Setenv("LOOT_AI_PROVIDER", "ollama")
	t.Setenv("LOOT_AI_MODEL", "local")
	cfg, err = config.Load("", false)
	if err != nil || cfg.AI.BaseURL != "http://127.0.0.1:11434" {
		t.Fatalf("loopback default: %q, err %v", cfg.AI.BaseURL, err)
	}
	t.Setenv("LOOT_AI_BASE_URL", "http://localhost:11434/")
	cfg, err = config.Load("", false)
	if err != nil || cfg.AI.BaseURL != "http://127.0.0.1:11434" {
		t.Fatalf("localhost: %q, err %v", cfg.AI.BaseURL, err)
	}
	t.Setenv("LOOT_AI_PROVIDER", "openai-compatible")
	t.Setenv("LOOT_AI_ALLOW_REMOTE", "true")
	t.Setenv("LOOT_AI_BASE_URL", "https://external.invalid/v1/")
	cfg, err = config.Load("", false)
	if err != nil || cfg.AI.BaseURL != "https://external.invalid/v1" {
		t.Fatalf("remote opt-in: %q, err %v", cfg.AI.BaseURL, err)
	}
}
