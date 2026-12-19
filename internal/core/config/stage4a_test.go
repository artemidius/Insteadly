package config

import (
	"testing"
	"time"
)

func TestStage4ACallsDefaultsAndEnv(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("defaults: %v", err)
	}
	if cfg.Calls.Enabled || cfg.Calls.Tick != 5*time.Second || cfg.Calls.MaxConcurrent != 4 ||
		cfg.Calls.MaxCandidates != 5 || cfg.Calls.MaxAttemptsPerCandidate != 3 ||
		cfg.Calls.MaxAttemptsPerRequest != 6 || cfg.Calls.Lease != 10*time.Minute ||
		cfg.Calls.WindowHorizonDays != 28 || cfg.Calls.CreditRetry != 5*time.Minute {
		t.Fatalf("calls defaults = %+v", cfg.Calls)
	}
	env := []string{
		"INSTEADLY_CALLS_ENABLED=true",
		"INSTEADLY_CALLS_TICK=2s",
		"INSTEADLY_CALLS_MAX_CONCURRENT=2",
		"INSTEADLY_CALLS_MAX_CANDIDATES=3",
		"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_CANDIDATE=2",
		"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_REQUEST=4",
		"INSTEADLY_CALLS_LEASE=3m",
		"INSTEADLY_CALLS_BUSY_BACKOFF=1m",
		"INSTEADLY_CALLS_NO_ANSWER_BACKOFF=2m",
		"INSTEADLY_CALLS_ERROR_BACKOFF=3m",
		"INSTEADLY_CALLS_MAX_ACTIVE_PER_USER=2",
		"INSTEADLY_CALLS_MAX_ACTIVE_PER_PRACTICE=2",
		"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_USER_24H=7",
		"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_USER_PRACTICE_24H=2",
		"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_PRACTICE_24H=6",
		"INSTEADLY_CALLS_WINDOW_HORIZON_DAYS=14",
		"INSTEADLY_CALLS_CREDIT_RETRY=90s",
		"INSTEADLY_CALL_LANGUAGE_PROFILES=" + DefaultCallLanguageProfiles,
	}
	cfg, err = load("", env)
	if err != nil {
		t.Fatalf("env load: %v", err)
	}
	if !cfg.Calls.Enabled || cfg.Calls.Tick != 2*time.Second || cfg.Calls.MaxConcurrent != 2 ||
		cfg.Calls.MaxCandidates != 3 || cfg.Calls.MaxAttemptsPerCandidate != 2 ||
		cfg.Calls.MaxAttemptsPerRequest != 4 || cfg.Calls.Lease != 3*time.Minute ||
		cfg.Calls.BusyBackoff != time.Minute || cfg.Calls.NoAnswerBackoff != 2*time.Minute ||
		cfg.Calls.ErrorBackoff != 3*time.Minute || cfg.Calls.MaxActivePerUser != 2 ||
		cfg.Calls.MaxActivePerPractice != 2 || cfg.Calls.MaxAttemptsPerUser24h != 7 ||
		cfg.Calls.MaxAttemptsPerUserPractice24h != 2 || cfg.Calls.MaxAttemptsPerPractice24h != 6 ||
		cfg.Calls.WindowHorizonDays != 14 || cfg.Calls.CreditRetry != 90*time.Second {
		t.Fatalf("calls env = %+v", cfg.Calls)
	}
}

func TestStage4ARejectsUnknownCallLanguagePackAndBadLimits(t *testing.T) {
	base := []string{"INSTEADLY_CALL_LANGUAGE_PROFILES=" + `[{"call_language":"de","prompt_pack":"xx","stt_language":"de-AT"}]`}
	if _, err := load("", base); err == nil {
		t.Fatal("unknown prompt pack was accepted")
	}
	if _, err := load("", []string{"INSTEADLY_CALLS_MAX_CONCURRENT=0"}); err == nil {
		t.Fatal("zero max concurrency was accepted")
	}
}
