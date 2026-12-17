package config

import (
	"strings"
	"testing"
)

const deepSeekKey = "sk-test-deepseek"

func TestDeepSeekDefaults(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.DeepSeek.BaseURL != "https://api.deepseek.com" {
		t.Errorf("deepseek.base_url = %q", cfg.DeepSeek.BaseURL)
	}
	if cfg.DeepSeek.DialogueModel != "deepseek-flash" {
		t.Errorf("deepseek.dialogue_model = %q", cfg.DeepSeek.DialogueModel)
	}
	if cfg.DeepSeek.APIKey != "" {
		t.Error("deepseek api key must default empty")
	}
	if cfg.Dialogue.Provider != "stub" {
		t.Errorf("dialogue.provider = %q, want stub", cfg.Dialogue.Provider)
	}
}

func TestDeepSeekEnvParsed(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_DIALOGUE_PROVIDER=deepseek",
		"INSTEADLY_DEEPSEEK_API_KEY= " + deepSeekKey + " ",
		"INSTEADLY_DEEPSEEK_API_BASE_URL= https://api.example.test/ ",
		"INSTEADLY_DEEPSEEK_DIALOGUE_MODEL=deepseek-v4-pro",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.DeepSeek.APIKey != deepSeekKey {
		t.Error("deepseek api key not parsed/trimmed")
	}
	if cfg.DeepSeek.BaseURL != "https://api.example.test" {
		t.Errorf("base_url = %q, want trailing slash trimmed", cfg.DeepSeek.BaseURL)
	}
	if cfg.DeepSeek.DialogueModel != "deepseek-v4-pro" {
		t.Errorf("dialogue_model = %q", cfg.DeepSeek.DialogueModel)
	}
}

func TestDeepSeekAPIKeyRequiredForDeepSeekProvider(t *testing.T) {
	_, err := load("", []string{"INSTEADLY_DIALOGUE_PROVIDER=deepseek"})
	if err == nil || !strings.Contains(err.Error(), "deepseek.api_key") {
		t.Fatalf("err = %v, want deepseek.api_key error", err)
	}
	// Optional while every dialogue provider is stub/mistral/openai.
	if _, err := load("", nil); err != nil {
		t.Fatalf("stub dialogue must not require a deepseek key: %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_DIALOGUE_PROVIDER=openai",
		"INSTEADLY_OPENAI_API_KEY=sk-test-openai",
	}); err != nil {
		t.Fatalf("openai dialogue must not require a deepseek key: %v", err)
	}
}

func TestDeepSeekBaseURLValidation(t *testing.T) {
	valid := []string{
		"https://api.deepseek.com",
		"https://api.deepseek.com/",
		"https://api.example.test",
		"https://example.test:8443",
	}
	for _, raw := range valid {
		t.Run("valid "+raw, func(t *testing.T) {
			if _, err := load("", []string{"INSTEADLY_DEEPSEEK_API_BASE_URL=" + raw}); err != nil {
				t.Fatalf("load(%q): %v", raw, err)
			}
		})
	}
	invalid := []string{
		"http://api.deepseek.com", "https://", "https://user:pass@api.deepseek.com",
		"https://api.deepseek.com/v1", "https://api.deepseek.com/v1/",
		"https://api.deepseek.com?x=1", "https://api.deepseek.com#frag", "",
	}
	for _, raw := range invalid {
		t.Run("invalid "+raw, func(t *testing.T) {
			_, err := load("", []string{"INSTEADLY_DEEPSEEK_API_BASE_URL=" + raw})
			if err == nil || !strings.Contains(err.Error(), "deepseek.base_url") {
				t.Fatalf("load(%q) err = %v, want deepseek.base_url error", raw, err)
			}
		})
	}
}

func TestDeepSeekModelRequired(t *testing.T) {
	for _, kv := range []string{"INSTEADLY_DEEPSEEK_DIALOGUE_MODEL=", "INSTEADLY_DEEPSEEK_DIALOGUE_MODEL= deepseek-flash "} {
		_, err := load("", []string{kv})
		if err == nil || !strings.Contains(err.Error(), "deepseek.dialogue_model") {
			t.Fatalf("load(%q) err = %v, want deepseek.dialogue_model error", kv, err)
		}
	}
}

func TestDialogueProviderAllowsDeepSeek(t *testing.T) {
	if _, err := load("", []string{
		"INSTEADLY_DIALOGUE_PROVIDER=deepseek",
		"INSTEADLY_DEEPSEEK_API_KEY=" + deepSeekKey,
	}); err != nil {
		t.Fatalf("deepseek dialogue rejected: %v", err)
	}
	// DeepSeek is Dialogue-only: STT/TTS keep the narrow enum.
	if _, err := load("", []string{"INSTEADLY_STT_PROVIDER=deepseek"}); err == nil {
		t.Fatal("stt.provider=deepseek must be rejected")
	}
	if _, err := load("", []string{"INSTEADLY_TTS_PROVIDER=deepseek"}); err == nil {
		t.Fatal("tts.provider=deepseek must be rejected")
	}
}

func TestDeepSeekUnprefixedAPIKeyIgnored(t *testing.T) {
	cfg, err := load("", []string{"DEEPSEEK_API_KEY=" + deepSeekKey})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.DeepSeek.APIKey != "" {
		t.Error("unprefixed DEEPSEEK_API_KEY must be ignored")
	}
	_, err = load("", []string{
		"INSTEADLY_DIALOGUE_PROVIDER=deepseek",
		"DEEPSEEK_API_KEY=" + deepSeekKey,
	})
	if err == nil || !strings.Contains(err.Error(), "deepseek.api_key") {
		t.Fatalf("err = %v, want deepseek.api_key error from ignored unprefixed key", err)
	}
}

func TestDeepSeekSummaryRedactsKey(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_DIALOGUE_PROVIDER=deepseek",
		"INSTEADLY_DEEPSEEK_API_KEY=" + deepSeekKey,
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	summary := cfg.Summary()
	if summary["deepseek.api_key"] != "<redacted>" {
		t.Errorf("deepseek.api_key = %v, want <redacted>", summary["deepseek.api_key"])
	}
	if summary["deepseek.base_url"] != "https://api.deepseek.com" {
		t.Errorf("deepseek.base_url = %v", summary["deepseek.base_url"])
	}
	if summary["deepseek.dialogue_model"] != "deepseek-flash" {
		t.Errorf("deepseek.dialogue_model = %v", summary["deepseek.dialogue_model"])
	}
}
