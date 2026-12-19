package config

import (
	"strings"
	"testing"
	"time"
)

func TestStage4BTranscriptDefaultsAndEnv(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.Transcript.Enabled || cfg.Transcript.Retention != 0 {
		t.Fatalf("transcript defaults = %+v", cfg.Transcript)
	}
	if cfg.Translator.Provider != "off" || cfg.Translator.HealthDataApproved ||
		cfg.Translator.Timeout != 20*time.Second || cfg.Translator.MaxAttempts != 3 {
		t.Fatalf("translator defaults = %+v", cfg.Translator)
	}

	cfg, err = load("", []string{
		"INSTEADLY_CALL_TRANSCRIPT_ENABLED=true",
		"INSTEADLY_CALL_TRANSCRIPT_RETENTION=720h",
		"INSTEADLY_TRANSLATOR_PROVIDER=deepseek",
		"INSTEADLY_TRANSLATOR_HEALTH_DATA_APPROVED=true",
		"INSTEADLY_TRANSLATOR_TIMEOUT=5s",
		"INSTEADLY_TRANSLATOR_MAX_ATTEMPTS=2",
		"INSTEADLY_DEEPSEEK_API_KEY=synthetic-key",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Transcript.Enabled || cfg.Transcript.Retention != 720*time.Hour ||
		cfg.Translator.Provider != "deepseek" || !cfg.Translator.HealthDataApproved ||
		cfg.Translator.Timeout != 5*time.Second || cfg.Translator.MaxAttempts != 2 {
		t.Fatalf("stage4b env = %+v / %+v", cfg.Transcript, cfg.Translator)
	}
	summary := cfg.Summary()
	if summary["call_transcript.enabled"] != true || summary["translator.provider"] != "deepseek" ||
		summary["translator.health_data_approved"] != true {
		t.Errorf("summary = %v", summary)
	}
}

func TestStage4BTranscriptAndTranslatorGates(t *testing.T) {
	if _, err := load("", []string{"INSTEADLY_CALL_TRANSCRIPT_ENABLED=true"}); err == nil ||
		!strings.Contains(err.Error(), "transcript.retention") {
		t.Fatalf("missing retention err = %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_CALL_TRANSCRIPT_ENABLED=true", "INSTEADLY_CALL_TRANSCRIPT_RETENTION=24h",
		"INSTEADLY_TRANSLATOR_PROVIDER=openai",
	}); err == nil || !strings.Contains(err.Error(), "translator.health_data_approved") {
		t.Fatalf("missing approval err = %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_CALL_TRANSCRIPT_ENABLED=true", "INSTEADLY_CALL_TRANSCRIPT_RETENTION=24h",
		"INSTEADLY_TRANSLATOR_PROVIDER=openai", "INSTEADLY_TRANSLATOR_HEALTH_DATA_APPROVED=true",
	}); err == nil || !strings.Contains(err.Error(), "openai.api_key") {
		t.Fatalf("missing provider key err = %v", err)
	}
	if _, err := load("", []string{"INSTEADLY_TRANSLATOR_PROVIDER=openai"}); err == nil {
		t.Fatal("translator provider without approval was accepted")
	}
	if _, err := load("", append(firebaseEnv(), "INSTEADLY_ENVIRONMENT=production", "INSTEADLY_CALLS_ENABLED=true")); err == nil ||
		!strings.Contains(err.Error(), "production calls require call transcript") {
		t.Fatalf("production calls without transcript err = %v", err)
	}
	if _, err := load("", append(firebaseEnv(), "INSTEADLY_ENVIRONMENT=production",
		"INSTEADLY_CALLS_ENABLED=true", "INSTEADLY_CALL_TRANSCRIPT_ENABLED=true",
		"INSTEADLY_CALL_TRANSCRIPT_RETENTION=24h")); err != nil {
		t.Fatalf("production calls with transcript: %v", err)
	}
	// The legacy recording transcript env keeps its original, separate meaning; Stage
	// 4B uses the call-transcript prefix to avoid silently changing legacy order capture.
	cfg, err := load("", []string{"INSTEADLY_TRANSCRIPT_ENABLED=true"})
	if err != nil {
		t.Fatalf("legacy transcript env: %v", err)
	}
	if !cfg.Recording.TranscriptEnabled || cfg.Transcript.Enabled {
		t.Fatalf("legacy transcript env leaked into 4B: recording=%v call=%v",
			cfg.Recording.TranscriptEnabled, cfg.Transcript.Enabled)
	}
	// The plan-named pair remains supported: the legacy encoder flag plus a retention
	// value enables 4B capture without changing the flag alone.
	cfg, err = load("", []string{
		"INSTEADLY_TRANSCRIPT_ENABLED=true", "INSTEADLY_TRANSCRIPT_RETENTION=24h",
		"INSTEADLY_TRANSLATOR_PROVIDER=off",
	})
	if err != nil {
		t.Fatalf("plan-named transcript pair: %v", err)
	}
	if !cfg.Transcript.Enabled || cfg.Transcript.Retention != 24*time.Hour {
		t.Fatalf("plan-named transcript pair = %+v", cfg.Transcript)
	}
}
