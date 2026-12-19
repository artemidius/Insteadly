package config

import (
	"strings"
	"testing"
	"time"
)

func TestStage3ADefaults(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.IntakeAssistant.Provider != "off" || cfg.IntakeAssistant.HealthDataApproved ||
		cfg.IntakeAssistant.RateLimitPerHour != 30 || cfg.IntakeAssistant.MaxConcurrent != 4 ||
		cfg.IntakeAssistant.Timeout != 20*time.Second {
		t.Errorf("intake assistant defaults = %+v", cfg.IntakeAssistant)
	}
	if cfg.CallCards.MaxCreditSpend != 1 {
		t.Errorf("call card cap default = %d", cfg.CallCards.MaxCreditSpend)
	}
}

func TestStage3AEnv(t *testing.T) {
	env := []string{
		"INSTEADLY_INTAKE_ASSISTANT_PROVIDER=deepseek",
		"INSTEADLY_INTAKE_ASSISTANT_HEALTH_DATA_APPROVED=true",
		"INSTEADLY_INTAKE_ASSISTANT_RATE_LIMIT_PER_HOUR=7",
		"INSTEADLY_INTAKE_ASSISTANT_MAX_CONCURRENT=2",
		"INSTEADLY_INTAKE_ASSISTANT_TIMEOUT=5s",
		"INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND=3",
		"INSTEADLY_DEEPSEEK_API_KEY=test-key",
	}
	cfg, err := load("", env)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.IntakeAssistant.Provider != "deepseek" || !cfg.IntakeAssistant.HealthDataApproved ||
		cfg.IntakeAssistant.RateLimitPerHour != 7 || cfg.IntakeAssistant.MaxConcurrent != 2 ||
		cfg.IntakeAssistant.Timeout != 5*time.Second || cfg.CallCards.MaxCreditSpend != 3 {
		t.Errorf("stage 3A config = %+v", cfg.IntakeAssistant)
	}
}

func TestAssistantProviderGateIsFailClosed(t *testing.T) {
	cases := []struct {
		name string
		env  []string
		want string
	}{
		{
			name: "approval missing",
			env:  []string{"INSTEADLY_INTAKE_ASSISTANT_PROVIDER=openai", "INSTEADLY_OPENAI_API_KEY=test-key"},
			want: "health_data_approved",
		},
		{
			name: "existing key missing",
			env: []string{"INSTEADLY_INTAKE_ASSISTANT_PROVIDER=deepseek",
				"INSTEADLY_INTAKE_ASSISTANT_HEALTH_DATA_APPROVED=true"},
			want: "deepseek.api_key",
		},
		{
			name: "unknown provider",
			env:  []string{"INSTEADLY_INTAKE_ASSISTANT_PROVIDER=fake"},
			want: "unknown value",
		},
		{
			name: "zero cap",
			env:  []string{"INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND=0"},
			want: "max_credit_spend",
		},
		{
			name: "nonpositive rate limit",
			env:  []string{"INSTEADLY_INTAKE_ASSISTANT_RATE_LIMIT_PER_HOUR=0"},
			want: "rate_limit_per_hour",
		},
		{
			name: "nonpositive max concurrent",
			env:  []string{"INSTEADLY_INTAKE_ASSISTANT_MAX_CONCURRENT=0"},
			want: "max_concurrent",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := load("", tc.env)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}
