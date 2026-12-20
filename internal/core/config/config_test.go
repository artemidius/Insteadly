package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeDotEnv(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	return path
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HTTP.Addr != "127.0.0.1:8080" {
		t.Errorf("http.addr = %q", cfg.HTTP.Addr)
	}
	if cfg.Telephony.Provider != "stub" || cfg.STT.Provider != "stub" ||
		cfg.TTS.Provider != "stub" || cfg.Dialogue.Provider != "stub" {
		t.Errorf("default providers are not stub: %+v", cfg)
	}
	if cfg.Storage.Provider != "local" || cfg.Storage.Local.Dir != "./data" {
		t.Errorf("storage defaults = %+v", cfg.Storage)
	}
	if cfg.Log.Level != "info" || cfg.Log.Format != "text" {
		t.Errorf("log defaults = %+v", cfg.Log)
	}
	if cfg.Recording.RecordingEnabled || cfg.Recording.TranscriptEnabled || cfg.Recording.AudioEnabled {
		t.Errorf("recording flags should default to false: %+v", cfg.Recording)
	}
}

func TestDotEnvApplied(t *testing.T) {
	path := writeDotEnv(t, `
# comment line
INSTEADLY_HTTP_ADDR = 127.0.0.1:9999
INSTEADLY_LOG_LEVEL=debug
INSTEADLY_STORAGE_LOCAL_DIR=/tmp/insteadly-test
INSTEADLY_RECORDING_ENABLED=true
TWILIO_ACCOUNT_SID=ignored-because-unprefixed
`)
	cfg, err := load(path, nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HTTP.Addr != "127.0.0.1:9999" {
		t.Errorf("http.addr = %q", cfg.HTTP.Addr)
	}
	if cfg.Log.Level != "debug" {
		t.Errorf("log.level = %q", cfg.Log.Level)
	}
	if cfg.Storage.Local.Dir != "/tmp/insteadly-test" {
		t.Errorf("storage.local.dir = %q", cfg.Storage.Local.Dir)
	}
	if !cfg.Recording.RecordingEnabled {
		t.Error("recording.enabled not applied")
	}
}

func TestMissingDotEnvIsFine(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.env")
	if _, err := load(path, nil); err != nil {
		t.Fatalf("load with missing .env: %v", err)
	}
}

func TestEnvironWinsOverDotEnv(t *testing.T) {
	path := writeDotEnv(t, "INSTEADLY_LOG_LEVEL=debug\n")
	cfg, err := load(path, []string{"INSTEADLY_LOG_LEVEL=warn"})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Log.Level != "warn" {
		t.Errorf("log.level = %q, want warn (env must beat .env)", cfg.Log.Level)
	}
}

func TestUnknownVariableRejected(t *testing.T) {
	t.Run("environ", func(t *testing.T) {
		_, err := load("", []string{"INSTEADLY_NOPE=1"})
		if err == nil || !strings.Contains(err.Error(), "unknown variable") {
			t.Fatalf("err = %v, want unknown-variable error", err)
		}
	})
	t.Run("dotenv", func(t *testing.T) {
		path := writeDotEnv(t, "INSTEADLY_TYPO=true\n")
		_, err := load(path, nil)
		if err == nil || !strings.Contains(err.Error(), "unknown variable") {
			t.Fatalf("err = %v, want unknown-variable error", err)
		}
	})
}

func TestNonInsteadlyEnvIgnored(t *testing.T) {
	cfg, err := load("", []string{"TWILIO_ACCOUNT_SID=abc", "PATH=/usr/bin", "BOGUS=1"})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Telephony.Twilio.AccountSID != "" {
		t.Error("unprefixed TWILIO_ACCOUNT_SID must not be read in C0")
	}
}

func TestEnumViolations(t *testing.T) {
	cases := map[string]string{
		"telephony.provider": "INSTEADLY_TELEPHONY_PROVIDER=fonira",
		"stt.provider":       "INSTEADLY_STT_PROVIDER=whisper",
		"tts.provider":       "INSTEADLY_TTS_PROVIDER=elevenlabs",
		"dialogue.provider":  "INSTEADLY_DIALOGUE_PROVIDER=gpt",
		"storage.provider":   "INSTEADLY_STORAGE_PROVIDER=bogus",
		"log.level":          "INSTEADLY_LOG_LEVEL=verbose",
		"log.format":         "INSTEADLY_LOG_FORMAT=xml",
		"twilio.mode":        "INSTEADLY_TWILIO_MODE=api",
		"http.addr":          "INSTEADLY_HTTP_ADDR=",
	}
	for field, kv := range cases {
		t.Run(field, func(t *testing.T) {
			_, err := load("", []string{kv})
			if err == nil {
				t.Fatalf("expected validation error for %s", kv)
			}
			if !strings.Contains(err.Error(), "config:") {
				t.Errorf("error %q is not a config error", err)
			}
		})
	}
}

func TestBadBoolRejected(t *testing.T) {
	_, err := load("", []string{"INSTEADLY_RECORDING_ENABLED=yes"})
	if err == nil || !strings.Contains(err.Error(), "expected true/false") {
		t.Fatalf("err = %v, want bool parse error", err)
	}
	if strings.Contains(err.Error(), "INSTEADLY_RECORDING_ENABLED:") == false {
		t.Logf("note: error does not name the variable: %v", err)
	}
}

func TestMalformedDotEnvLine(t *testing.T) {
	path := writeDotEnv(t, "INSTEADLY_LOG_LEVEL\n")
	_, err := load(path, nil)
	if err == nil || !strings.Contains(err.Error(), "expected KEY=VALUE") {
		t.Fatalf("err = %v, want parse error", err)
	}
}

func TestSummaryContainsNoSecrets(t *testing.T) {
	const (
		sid           = "AC-super-secret-sid"
		token         = "super-secret-token"
		dsn           = "postgres://insteadly:super-secret-dsn-password@db.example.test:5432/insteadly"
		apiKey        = "super-secret-api-key"
		stripeKey     = "sk_live_super_secret_stripe_key"
		stripeWebhook = "whsec_super_secret_webhook"
		telnyxKey     = "KEY_super_secret_telnyx"
		openAIKey     = "sk-super-secret-openai"
		deepSeekKey   = "sk-super-secret-deepseek"
		notifyURL     = "https://hooks.example.test/super-secret-path"
		giggyKey      = "giggy_super_secret_key"
		resendKey     = "re_super_secret_resend_key"
	)
	cfg, err := load("", []string{
		"INSTEADLY_TWILIO_ACCOUNT_SID=" + sid,
		"INSTEADLY_TWILIO_AUTH_TOKEN=" + token,
		"INSTEADLY_POSTGRES_DSN=" + dsn,
		"INSTEADLY_API_KEY=" + apiKey,
		"INSTEADLY_STRIPE_SECRET_KEY=" + stripeKey,
		"INSTEADLY_STRIPE_WEBHOOK_SECRET=" + stripeWebhook,
		"INSTEADLY_TELNYX_API_KEY=" + telnyxKey,
		"INSTEADLY_OPENAI_API_KEY=" + openAIKey,
		"INSTEADLY_DEEPSEEK_API_KEY=" + deepSeekKey,
		"INSTEADLY_NOTIFY_PROVIDER=webhook",
		"INSTEADLY_NOTIFY_WEBHOOK_URL=" + notifyURL,
		"INSTEADLY_GIGGY_API_KEY=" + giggyKey,
		"INSTEADLY_RESEND_API_KEY=" + resendKey,
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}

	summary := cfg.Summary()
	wantKeys := []string{
		"http.addr", "http.public_url", "telephony.provider", "telephony.twilio.mode",
		"telephony.twilio.ring_timeout_seconds", "stt.provider", "tts.provider",
		"dialogue.provider", "storage.provider", "storage.local.dir",
		"recording.enabled", "transcript.enabled", "audio.enabled",
		"log.level", "log.format",
		"giggy.api_base_url", "giggy.tts.voice", "giggy.tts.mode", "giggy.api_key",
		"postgres.dsn", "scheduler.enabled", "scheduler.tick", "scheduler.max_attempts",
		"scheduler.max_concurrent", "scheduler.lease", "scheduler.busy_backoff",
		"scheduler.no_answer_backoff", "scheduler.error_backoff", "scheduler.windows",
		"api.idempotency_ttl", "environment",
		"auth.mode", "auth.session_ttl", "auth.cookie_name", "auth.bcrypt_cost", "auth.methods",
		"firebase.project_id", "firebase.credentials_configured", "firebase.emulator_configured",
		"payments.provider", "stripe.secret_key", "stripe.webhook_secret", "stripe.price_id",
		"public_site.origin", "public_site.google_site_verification",
		"public_site.bing_site_verification", "public_site.analytics_provider",
		"public_site.ga4_measurement_id",
		"telephony.telnyx.connection_id", "telephony.telnyx.from_number",
		"telephony.telnyx.ring_timeout_seconds", "telnyx.api_key",
		"openai.base_url", "openai.dialogue_model", "openai.api_key",
		"deepseek.base_url", "deepseek.dialogue_model", "deepseek.api_key",
		"notify.provider", "notify.webhook.channel", "notify.webhook.url",
		"notifications.enabled", "notifications.policy_file_configured",
		"notifications.approval_file_configured",
		"notifications.email_provider", "notifications.email_from",
		"notifications.email_key_configured", "notifications.webhook_secret_configured",
		"intake_assistant.provider", "intake_assistant.health_data_approved",
		"intake_assistant.rate_limit_per_hour", "intake_assistant.max_concurrent",
		"intake_assistant.timeout",
		"call_cards.max_credit_spend", "call_packs.mode",
		"call_packs.live_prices_configured", "call_packs.tax_treatment",
		"call_packs.stripe_tax", "call_packs.invoice_creation",
		"call_packs.tax_display_configured", "call_packs.product_tax_code_configured",
		"call_packs.pre_call_notice_configured",
		"call_packs.live_webhook_secret", "catalogue.mode",
		"stripe.credits_webhook_secret",
		"calls.enabled", "calls.tick", "calls.max_concurrent", "calls.max_candidates",
		"calls.lease", "calls.window_horizon_days",
		"call_transcript.enabled", "call_transcript.retention",
		"translator.provider", "translator.health_data_approved",
		"translator.timeout", "translator.max_attempts",
		"retention.enabled", "retention.policy_file_configured", "retention.approval_file_configured", "retention.tick",
		"retention.batch", "retention.account_deletion_tick",
		"metrics.enabled", "metrics.addr",
		"backup.marker_file_configured", "backup.max_age",
		"rate_limits.enabled", "rate_limits.overrides_configured",
		"rate_limits.trusted_proxies_configured",
		"withdrawals.enabled", "withdrawals.approval_file_configured",
		"launch.authorization_file_configured",
	}
	for _, k := range wantKeys {
		if _, ok := summary[k]; !ok {
			t.Errorf("summary is missing %q", k)
		}
	}
	if len(summary) != len(wantKeys) {
		t.Errorf("summary has %d keys, want %d: %v", len(summary), len(wantKeys), summary)
	}

	for k, v := range summary {
		s := strings.ToLower(k)
		str, _ := v.(string)
		if strings.HasSuffix(s, "_configured") {
			if _, ok := v.(bool); ok {
				continue
			}
		}
		if strings.Contains(s, "sid") || strings.Contains(s, "token") ||
			strings.Contains(s, "key") || strings.Contains(s, "secret") {
			if str != "<redacted>" && str != "<unset>" {
				t.Errorf("summary key %q looks secret but is not redacted: %v", k, v)
			}
		}
		for _, secret := range []string{sid, token, dsn, apiKey, stripeKey, stripeWebhook, telnyxKey, openAIKey, deepSeekKey, notifyURL, giggyKey, resendKey, "super-secret-dsn-password"} {
			if strings.Contains(str, secret) {
				t.Errorf("summary key %q leaks a secret value", k)
			}
		}
	}

	for _, key := range []string{"postgres.dsn", "stripe.secret_key", "stripe.webhook_secret", "telnyx.api_key", "openai.api_key", "deepseek.api_key", "notify.webhook.url", "giggy.api_key"} {
		if got := summary[key]; got != "<redacted>" {
			t.Errorf("%s = %v, want <redacted>", key, got)
		}
	}
	if summary["notifications.email_key_configured"] != true {
		t.Errorf("resend key presence not reported: %v", summary["notifications.email_key_configured"])
	}
	// The secret flag in the registry is what documents which names are sensitive;
	// make sure the test suite actually covers those entries.
	for name, s := range registry {
		if !s.secret {
			continue
		}
		if !strings.Contains(name, "SID") && !strings.Contains(name, "TOKEN") &&
			!strings.Contains(name, "KEY") && !strings.Contains(name, "DSN") &&
			!strings.Contains(name, "SECRET") && !strings.Contains(name, "URL") &&
			!strings.Contains(name, "CREDENTIAL") {
			t.Errorf("registry entry %q is marked secret but its name does not look secret", name)
		}
	}
}

func TestPublicURLValidation(t *testing.T) {
	valid := []string{
		"", "https://abc.trycloudflare.com", "https://example.test:8443",
		"https://example.test/",
	}
	for _, raw := range valid {
		t.Run("valid "+raw, func(t *testing.T) {
			if _, err := load("", []string{"INSTEADLY_HTTP_PUBLIC_URL=" + raw}); err != nil {
				t.Fatalf("load(%q): %v", raw, err)
			}
		})
	}

	invalid := []string{
		"http://example.test", "https://", "https://example.test/webhooks",
		"https://user:pass@example.test", "https://example.test?x=1",
		"https://example.test#frag",
	}
	for _, raw := range invalid {
		t.Run("invalid "+raw, func(t *testing.T) {
			_, err := load("", []string{"INSTEADLY_HTTP_PUBLIC_URL=" + raw})
			if err == nil || !strings.Contains(err.Error(), "http.public_url") {
				t.Fatalf("load(%q) err = %v, want public_url error", raw, err)
			}
		})
	}
}

func TestPublicURLTrailingSlashTrimmed(t *testing.T) {
	cfg, err := load("", []string{"INSTEADLY_HTTP_PUBLIC_URL=https://example.test/"})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.HTTP.PublicURL != "https://example.test" {
		t.Errorf("public_url = %q, want no trailing slash", cfg.HTTP.PublicURL)
	}
}

func twilioEnv() []string {
	return []string{
		"INSTEADLY_TELEPHONY_PROVIDER=twilio",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
		"INSTEADLY_TWILIO_ACCOUNT_SID=AC" + strings.Repeat("a", 32),
		"INSTEADLY_TWILIO_AUTH_TOKEN=test-token",
		"INSTEADLY_TWILIO_PHONE_NUMBER=+15551234567",
	}
}

func TestTwilioValidation(t *testing.T) {
	if _, err := load("", twilioEnv()); err != nil {
		t.Fatalf("valid twilio config rejected: %v", err)
	}

	cases := map[string]struct {
		mutate func([]string) []string
		want   string
	}{
		"missing public url": {
			mutate: func(env []string) []string {
				return removeEnv(env, "INSTEADLY_HTTP_PUBLIC_URL")
			},
			want: "http.public_url is required",
		},
		"bad sid": {
			mutate: func(env []string) []string {
				return replaceEnv(env, "INSTEADLY_TWILIO_ACCOUNT_SID=AC123")
			},
			want: "account_sid",
		},
		"missing token": {
			mutate: func(env []string) []string {
				return replaceEnv(env, "INSTEADLY_TWILIO_AUTH_TOKEN=")
			},
			want: "auth_token",
		},
		"bad phone": {
			mutate: func(env []string) []string {
				return replaceEnv(env, "INSTEADLY_TWILIO_PHONE_NUMBER=555-1234")
			},
			want: "phone_number",
		},
		"bad ring timeout": {
			mutate: func(env []string) []string {
				return append(env, "INSTEADLY_TWILIO_RING_TIMEOUT_SECONDS=4")
			},
			want: "ring_timeout_seconds",
		},
		"bad mode": {
			mutate: func(env []string) []string {
				return append(env, "INSTEADLY_TWILIO_MODE=api")
			},
			want: "telephony.twilio.mode",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load("", tc.mutate(twilioEnv()))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestSIPTrunkDoesNotRequirePublicURL(t *testing.T) {
	env := removeEnv(twilioEnv(), "INSTEADLY_HTTP_PUBLIC_URL")
	env = append(env, "INSTEADLY_TWILIO_MODE=sip-trunk")
	if _, err := load("", env); err != nil {
		t.Fatalf("sip-trunk without public URL rejected: %v", err)
	}
}

func removeEnv(env []string, name string) []string {
	out := env[:0:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, name+"=") {
			out = append(out, kv)
		}
	}
	return out
}

func replaceEnv(env []string, kv string) []string {
	name, _, _ := strings.Cut(kv, "=")
	out := removeEnv(env, name)
	return append(out, kv)
}

func TestBoolValuesAccepted(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_RECORDING_ENABLED=true",
		"INSTEADLY_TRANSCRIPT_ENABLED=1",
		"INSTEADLY_AUDIO_ENABLED=false",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Recording.RecordingEnabled || !cfg.Recording.TranscriptEnabled || cfg.Recording.AudioEnabled {
		t.Errorf("recording flags = %+v", cfg.Recording)
	}
}

func TestSchedulerDefaults(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	s := cfg.Scheduler
	if !s.Enabled {
		t.Error("scheduler must default to enabled")
	}
	if s.Tick.Seconds() != 5 || s.MaxAttempts != 3 || s.MaxConcurrent != 8 || s.Lease.Minutes() != 2 {
		t.Errorf("scheduler defaults = %+v", s)
	}
	if s.BusyBackoff.Minutes() != 15 || s.NoAnswerBackoff.Minutes() != 30 || s.ErrorBackoff.Minutes() != 5 {
		t.Errorf("backoff defaults = %+v", s)
	}
	if s.WindowsJSON != DefaultSchedulerWindows {
		t.Errorf("windows default = %q", s.WindowsJSON)
	}
	if cfg.API.IdempotencyTTL.Minutes() != 10 || cfg.API.Key != "" {
		t.Errorf("api defaults = %+v", cfg.API)
	}
	if cfg.Storage.Provider != "local" || cfg.Storage.Postgres.DSN != "" {
		t.Errorf("storage defaults = %+v", cfg.Storage)
	}
}

func TestSchedulerEnvOverrides(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_SCHEDULER_ENABLED=false",
		"INSTEADLY_SCHEDULER_TICK=2s",
		"INSTEADLY_SCHEDULER_MAX_ATTEMPTS=4",
		"INSTEADLY_SCHEDULER_MAX_CONCURRENT=3",
		"INSTEADLY_SCHEDULER_LEASE=90s",
		"INSTEADLY_SCHEDULER_BUSY_BACKOFF=1m",
		"INSTEADLY_SCHEDULER_NO_ANSWER_BACKOFF=2m",
		"INSTEADLY_SCHEDULER_ERROR_BACKOFF=3m",
		"INSTEADLY_SCHEDULER_WINDOWS=[{\"dow\":\"sat\",\"start\":\"10:00\",\"end\":\"12:00\"}]",
		"INSTEADLY_API_IDEMPOTENCY_TTL=30s",
		"INSTEADLY_API_KEY=dev-key",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	s := cfg.Scheduler
	if s.Enabled || s.Tick.Seconds() != 2 || s.MaxAttempts != 4 || s.MaxConcurrent != 3 {
		t.Errorf("scheduler = %+v", s)
	}
	if s.Lease.Seconds() != 90 || s.BusyBackoff.Minutes() != 1 || s.NoAnswerBackoff.Minutes() != 2 || s.ErrorBackoff.Minutes() != 3 {
		t.Errorf("durations = %+v", s)
	}
	if !strings.Contains(s.WindowsJSON, "sat") {
		t.Errorf("windows = %q", s.WindowsJSON)
	}
	if cfg.API.IdempotencyTTL.Seconds() != 30 || cfg.API.Key != "dev-key" {
		t.Errorf("api = %+v", cfg.API)
	}
}

func TestSchedulerValidation(t *testing.T) {
	cases := map[string]string{
		"zero tick":            "INSTEADLY_SCHEDULER_TICK=0s",
		"negative tick":        "INSTEADLY_SCHEDULER_TICK=-1s",
		"zero attempts":        "INSTEADLY_SCHEDULER_MAX_ATTEMPTS=0",
		"zero concurrent":      "INSTEADLY_SCHEDULER_MAX_CONCURRENT=0",
		"zero lease":           "INSTEADLY_SCHEDULER_LEASE=0s",
		"zero busy backoff":    "INSTEADLY_SCHEDULER_BUSY_BACKOFF=0s",
		"zero no-answer":       "INSTEADLY_SCHEDULER_NO_ANSWER_BACKOFF=0s",
		"zero error backoff":   "INSTEADLY_SCHEDULER_ERROR_BACKOFF=0s",
		"zero idempotency ttl": "INSTEADLY_API_IDEMPOTENCY_TTL=0s",
		"bad duration":         "INSTEADLY_SCHEDULER_TICK=soon",
		"invalid windows json": `INSTEADLY_SCHEDULER_WINDOWS=[{"dow":`,
		"empty windows":        `INSTEADLY_SCHEDULER_WINDOWS=[]`,
		"unknown dow":          `INSTEADLY_SCHEDULER_WINDOWS=[{"dow":"funday","start":"08:00","end":"18:00"}]`,
		"bad start":            `INSTEADLY_SCHEDULER_WINDOWS=[{"dow":"mon","start":"8:00","end":"18:00"}]`,
		"end after midnight":   `INSTEADLY_SCHEDULER_WINDOWS=[{"dow":"mon","start":"08:00","end":"24:00"}]`,
		"start not before end": `INSTEADLY_SCHEDULER_WINDOWS=[{"dow":"mon","start":"18:00","end":"08:00"}]`,
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := load("", []string{kv}); err == nil {
				t.Fatalf("expected validation error for %s", kv)
			}
		})
	}
}

func TestPostgresProviderValidation(t *testing.T) {
	_, err := load("", []string{"INSTEADLY_STORAGE_PROVIDER=postgres"})
	if err == nil || !strings.Contains(err.Error(), "postgres.dsn") {
		t.Fatalf("err = %v, want a postgres.dsn error", err)
	}
	cfg, err := load("", []string{
		"INSTEADLY_STORAGE_PROVIDER=postgres",
		"INSTEADLY_POSTGRES_DSN=  postgres://insteadly@localhost/insteadly  ",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Storage.Postgres.DSN != "postgres://insteadly@localhost/insteadly" {
		t.Errorf("dsn = %q, want trimmed", cfg.Storage.Postgres.DSN)
	}
	if cfg.Storage.Local.Dir != "./data" {
		t.Errorf("local dir = %q, want the blob host dir", cfg.Storage.Local.Dir)
	}
}

func TestNoEnvStillBoots(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("no-env load: %v", err)
	}
	if cfg.Storage.Provider != "local" || !cfg.Scheduler.Enabled || cfg.API.Key != "" {
		t.Errorf("no-env config = %+v", cfg)
	}
}

func TestAuthDefaults(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Auth.Mode != "off" || cfg.Auth.SessionTTL != 24*time.Hour ||
		cfg.Auth.CookieName != "insteadly_session" || cfg.Auth.BcryptCost != 12 {
		t.Errorf("auth defaults = %+v", cfg.Auth)
	}
	if cfg.Payments.Provider != "stub" {
		t.Errorf("payments default = %q, want stub", cfg.Payments.Provider)
	}
	if cfg.Payments.Stripe.SecretKey != "" || cfg.Payments.Stripe.WebhookSecret != "" {
		t.Error("stripe secrets must default empty")
	}
}

func TestAuthEnvOverrides(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_AUTH_MODE=cookie",
		"INSTEADLY_AUTH_SESSION_TTL=2h",
		"INSTEADLY_AUTH_COOKIE_NAME=insteadly_test",
		"INSTEADLY_AUTH_BCRYPT_COST=10",
		"INSTEADLY_PAYMENTS_PROVIDER=stub",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Auth.Mode != "cookie" || cfg.Auth.SessionTTL != 2*time.Hour ||
		cfg.Auth.CookieName != "insteadly_test" || cfg.Auth.BcryptCost != 10 {
		t.Errorf("auth = %+v", cfg.Auth)
	}
}

func TestAuthValidation(t *testing.T) {
	cases := map[string]struct {
		kv   string
		want string
	}{
		"bad mode":     {"INSTEADLY_AUTH_MODE=jwt", "auth.mode"},
		"zero ttl":     {"INSTEADLY_AUTH_SESSION_TTL=0s", "auth.session_ttl"},
		"negative ttl": {"INSTEADLY_AUTH_SESSION_TTL=-1h", "auth.session_ttl"},
		"bad cookie":   {"INSTEADLY_AUTH_COOKIE_NAME=bad cookie", "auth.cookie_name"},
		"empty cookie": {"INSTEADLY_AUTH_COOKIE_NAME=", "auth.cookie_name"},
		"low cost":     {"INSTEADLY_AUTH_BCRYPT_COST=3", "auth.bcrypt_cost"},
		"high cost":    {"INSTEADLY_AUTH_BCRYPT_COST=32", "auth.bcrypt_cost"},
		"non-int cost": {"INSTEADLY_AUTH_BCRYPT_COST=high", "INSTEADLY_AUTH_BCRYPT_COST"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load("", []string{tc.kv})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func stripeEnv() []string {
	return []string{
		"INSTEADLY_PAYMENTS_PROVIDER=stripe",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_STRIPE_PRICE_ID=price_test_123",
	}
}

func TestPaymentsValidation(t *testing.T) {
	cfg, err := load("", stripeEnv())
	if err != nil {
		t.Fatalf("valid stripe config rejected: %v", err)
	}
	if cfg.Payments.Provider != "stripe" || cfg.Payments.Stripe.PriceID != "price_test_123" {
		t.Errorf("payments = %+v", cfg.Payments)
	}

	cases := map[string]struct {
		mutate func([]string) []string
		want   string
	}{
		"unknown provider": {
			mutate: func(env []string) []string {
				return replaceEnv(env, "INSTEADLY_PAYMENTS_PROVIDER=paypal")
			},
			want: "payments.provider",
		},
		"missing secret key": {
			mutate: func(env []string) []string {
				return replaceEnv(env, "INSTEADLY_STRIPE_SECRET_KEY=")
			},
			want: "stripe.secret_key",
		},
		"missing webhook secret": {
			mutate: func(env []string) []string {
				return replaceEnv(env, "INSTEADLY_STRIPE_WEBHOOK_SECRET=")
			},
			want: "stripe.webhook_secret",
		},
		"missing price": {
			mutate: func(env []string) []string {
				return replaceEnv(env, "INSTEADLY_STRIPE_PRICE_ID=")
			},
			want: "stripe.price_id",
		},
		"missing public url": {
			mutate: func(env []string) []string {
				return removeEnv(env, "INSTEADLY_HTTP_PUBLIC_URL")
			},
			want: "http.public_url is required",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load("", tc.mutate(stripeEnv()))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestStripeValidationErrorsNeverLeakSecrets(t *testing.T) {
	env := removeEnv(stripeEnv(), "INSTEADLY_HTTP_PUBLIC_URL")
	_, err := load("", env)
	if err == nil {
		t.Fatal("expected a validation error")
	}
	for _, secret := range []string{"sk_test_123", "whsec_test_123"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error leaks %q: %v", secret, err)
		}
	}
}

func TestGiggyDefaults(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	g := cfg.Giggy
	if g.BaseURL != "https://api.giggy.ai" {
		t.Errorf("base_url = %q", g.BaseURL)
	}
	if g.TTS.DefaultVoice != "912cc55b-d819-5eda-9d89-df2ec59bb565" {
		t.Errorf("tts voice = %q", g.TTS.DefaultVoice)
	}
	if g.TTS.Mode != "fast" {
		t.Errorf("tts mode = %q, want fast", g.TTS.Mode)
	}
	if g.APIKey != "" {
		t.Error("api key must default empty")
	}
}

func TestGiggyEnvOverrides(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_GIGGY_API_KEY=test-key",
		"INSTEADLY_GIGGY_API_BASE_URL=https://api.example.test/",
		"INSTEADLY_GIGGY_TTS_VOICE=voice_999",
		"INSTEADLY_GIGGY_TTS_MODE=streaming",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	g := cfg.Giggy
	if g.APIKey != "test-key" {
		t.Errorf("api key not applied")
	}
	if g.BaseURL != "https://api.example.test" {
		t.Errorf("base_url = %q (want trailing slash trimmed)", g.BaseURL)
	}
	if g.TTS.DefaultVoice != "voice_999" {
		t.Errorf("tts voice = %q", g.TTS.DefaultVoice)
	}
	if g.TTS.Mode != "streaming" {
		t.Errorf("tts mode = %q, want streaming", g.TTS.Mode)
	}
}

func TestGiggyProviderSelectableForTTSAndSTT(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_TTS_PROVIDER=giggy",
		"INSTEADLY_GIGGY_API_KEY=test-key",
	})
	if err != nil {
		t.Fatalf("tts.provider=giggy rejected: %v", err)
	}
	if cfg.TTS.Provider != "giggy" {
		t.Errorf("tts.provider = %q, want giggy", cfg.TTS.Provider)
	}
	cfg, err = load("", []string{
		"INSTEADLY_STT_PROVIDER=giggy",
		"INSTEADLY_GIGGY_API_KEY=test-key",
	})
	if err != nil {
		t.Fatalf("stt.provider=giggy rejected: %v", err)
	}
	if cfg.STT.Provider != "giggy" {
		t.Errorf("stt.provider = %q, want giggy", cfg.STT.Provider)
	}
}

func TestGiggyAPIKeyRequiredForGiggyProviders(t *testing.T) {
	for _, kv := range []string{
		"INSTEADLY_TTS_PROVIDER=giggy",
		"INSTEADLY_STT_PROVIDER=giggy",
	} {
		if _, err := load("", []string{kv}); err == nil ||
			!strings.Contains(err.Error(), "giggy.api_key") {
			t.Fatalf("load(%q) err = %v, want giggy.api_key error", kv, err)
		}
	}
	for _, kv := range []string{
		"INSTEADLY_TTS_PROVIDER=giggy",
		"INSTEADLY_STT_PROVIDER=giggy",
	} {
		if _, err := load("", []string{kv, "INSTEADLY_GIGGY_API_KEY=test-key"}); err != nil {
			t.Fatalf("load(%q, key) rejected: %v", kv, err)
		}
	}
	if _, err := load("", nil); err != nil {
		t.Fatalf("all-stub without giggy key rejected: %v", err)
	}
}

func TestUnprefixedGiggyKeyIgnored(t *testing.T) {
	for _, kv := range []string{
		"INSTEADLY_TTS_PROVIDER=giggy",
		"INSTEADLY_STT_PROVIDER=giggy",
	} {
		cfg, err := load("", []string{"GIGGY_API_KEY=unprefixed", kv})
		if err == nil {
			t.Fatalf("load(%q): expected missing-key error: unprefixed key must not satisfy app config", kv)
		} else if !strings.Contains(err.Error(), "giggy.api_key") {
			t.Fatalf("load(%q) err = %v, want giggy.api_key error", kv, err)
		}
		if cfg.Giggy.APIKey != "" {
			t.Errorf("load(%q): unprefixed GIGGY_API_KEY must not be read into app config", kv)
		}
	}
}

func TestGiggyBaseURLValidation(t *testing.T) {
	valid := []string{
		"https://api.giggy.ai",
		"https://api.giggy.ai/",
		"https://example.test:8443",
	}
	for _, raw := range valid {
		t.Run("valid "+raw, func(t *testing.T) {
			if _, err := load("", []string{"INSTEADLY_GIGGY_API_BASE_URL=" + raw}); err != nil {
				t.Fatalf("load(%q): %v", raw, err)
			}
		})
	}
	invalid := []string{
		"http://api.giggy.ai", "https://", "https://api.giggy.ai/v1",
		"https://user:pass@api.giggy.ai", "https://api.giggy.ai?x=1",
		"https://api.giggy.ai#frag", "",
	}
	for _, raw := range invalid {
		t.Run("invalid "+raw, func(t *testing.T) {
			_, err := load("", []string{"INSTEADLY_GIGGY_API_BASE_URL=" + raw})
			if err == nil || !strings.Contains(err.Error(), "giggy.api_base_url") {
				t.Fatalf("load(%q) err = %v, want base_url error", raw, err)
			}
		})
	}
}

func TestGiggyVoiceValidation(t *testing.T) {
	cases := map[string]string{
		"voice empty": "INSTEADLY_GIGGY_TTS_VOICE=",
		"voice space": "INSTEADLY_GIGGY_TTS_VOICE= voice_1 ",
	}
	for name, kv := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := load("", []string{kv})
			if err == nil || !strings.Contains(err.Error(), "giggy.tts.voice") {
				t.Fatalf("load(%q) err = %v, want giggy.tts.voice error", kv, err)
			}
		})
	}
}

func TestGiggyTTSModeValidation(t *testing.T) {
	for _, mode := range []string{"fast", "streaming"} {
		if _, err := load("", []string{"INSTEADLY_GIGGY_TTS_MODE=" + mode}); err != nil {
			t.Fatalf("load(mode=%q) rejected: %v", mode, err)
		}
	}
	for _, mode := range []string{"batch", "FAST", " streaming "} {
		if _, err := load("", []string{"INSTEADLY_GIGGY_TTS_MODE=" + mode}); err == nil ||
			!strings.Contains(err.Error(), "giggy.tts.mode") {
			t.Fatalf("load(mode=%q) err = %v, want giggy.tts.mode error", mode, err)
		}
	}
}

func TestGiggySummaryRedactsKeyAndExposesVoice(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_TTS_PROVIDER=giggy",
		"INSTEADLY_STT_PROVIDER=giggy",
		"INSTEADLY_GIGGY_API_KEY=super-secret-giggy",
		"INSTEADLY_GIGGY_TTS_VOICE=voice_123",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	summary := cfg.Summary()
	if summary["giggy.api_key"] != "<redacted>" {
		t.Errorf("giggy.api_key = %v, want <redacted>", summary["giggy.api_key"])
	}
	if summary["giggy.tts.voice"] != "voice_123" {
		t.Errorf("giggy.tts.voice = %v, want voice_123", summary["giggy.tts.voice"])
	}
	if summary["giggy.tts.mode"] != "fast" {
		t.Errorf("giggy.tts.mode = %v, want fast", summary["giggy.tts.mode"])
	}
	if summary["giggy.api_base_url"] != "https://api.giggy.ai" {
		t.Errorf("giggy.api_base_url = %v", summary["giggy.api_base_url"])
	}
	if summary["stt.provider"] != "giggy" {
		t.Errorf("stt.provider = %v, want giggy", summary["stt.provider"])
	}
	for k, v := range summary {
		if s, ok := v.(string); ok && strings.Contains(s, "super-secret-giggy") {
			t.Errorf("summary key %q leaks the giggy key", k)
		}
	}
}

func firebaseEnv() []string {
	return []string{
		"INSTEADLY_AUTH_MODE=firebase",
		"INSTEADLY_AUTH_METHODS=password,phone,google,apple",
		"INSTEADLY_FIREBASE_PROJECT_ID=demo-insteadly",
		"INSTEADLY_FIREBASE_API_KEY=public-browser-key",
		"INSTEADLY_FIREBASE_AUTH_DOMAIN=demo-insteadly.firebaseapp.com",
		"INSTEADLY_FIREBASE_APP_ID=1:123456:web:abcdef",
	}
}

func TestFirebaseEnvironmentAndMethods(t *testing.T) {
	cfg, err := load("", append(firebaseEnv(), "INSTEADLY_AUTH_METHODS=password,phone,phone,google"))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Environment != "development" || cfg.Auth.Mode != "firebase" ||
		strings.Join(cfg.Auth.Methods, ",") != "password,phone,google" {
		t.Errorf("config = environment:%q mode:%q methods:%v", cfg.Environment, cfg.Auth.Mode, cfg.Auth.Methods)
	}
	if cfg.Firebase.ProjectID != "demo-insteadly" || cfg.Firebase.APIKey != "public-browser-key" ||
		cfg.Firebase.AuthDomain != "demo-insteadly.firebaseapp.com" ||
		cfg.Firebase.AppID != "1:123456:web:abcdef" {
		t.Errorf("firebase = %+v", cfg.Firebase)
	}
}

// productionFirebaseEnv is the minimal valid production environment for the Stage 7B
// session/cookie gates. It uses synthetic values only; no database connection is made.
func productionFirebaseEnv() []string {
	env := append([]string{}, firebaseEnv()...)
	env = replaceEnv(env, "INSTEADLY_ENVIRONMENT=production")
	env = replaceEnv(env, "INSTEADLY_AUTH_METHODS=password,google")
	env = replaceEnv(env, "INSTEADLY_STORAGE_PROVIDER=postgres")
	env = replaceEnv(env, "INSTEADLY_POSTGRES_DSN=postgres://insteadly:test@127.0.0.1:5432/insteadly?sslmode=disable")
	env = replaceEnv(env, "INSTEADLY_HTTP_PUBLIC_URL=https://insteadly.example.test")
	return env
}

func TestProductionRequiresPostgresSessionsAndHTTPSOrigin(t *testing.T) {
	if _, err := load("", productionFirebaseEnv()); err != nil {
		t.Fatalf("valid production gate config: %v", err)
	}
	_, err := load("", replaceEnv(productionFirebaseEnv(), "INSTEADLY_STORAGE_PROVIDER=local"))
	if err == nil || !strings.Contains(err.Error(), "production requires storage.provider=postgres") {
		t.Fatalf("production local storage err = %v", err)
	}
	t.Logf("production local-storage startup refused: %v", err)

	_, err = load("", removeEnv(productionFirebaseEnv(), "INSTEADLY_POSTGRES_DSN"))
	if err == nil || !strings.Contains(err.Error(), "postgres.dsn") {
		t.Fatalf("production missing DSN err = %v", err)
	}
	_, err = load("", removeEnv(productionFirebaseEnv(), "INSTEADLY_HTTP_PUBLIC_URL"))
	if err == nil || !strings.Contains(err.Error(), "production requires http.public_url") {
		t.Fatalf("production missing HTTPS origin err = %v", err)
	}
	t.Logf("production missing HTTPS startup refused: %v", err)
	if _, err := load("", replaceEnv(productionFirebaseEnv(), "INSTEADLY_HTTP_PUBLIC_URL=http://insteadly.example.test")); err == nil ||
		!strings.Contains(err.Error(), "https origin") {
		t.Fatalf("production non-HTTPS origin err = %v", err)
	}
}

func TestProductionRequiresFirebaseAndRejectsEmulator(t *testing.T) {
	for _, mode := range []string{"off", "cookie"} {
		_, err := load("", []string{"INSTEADLY_ENVIRONMENT=production", "INSTEADLY_AUTH_MODE=" + mode})
		if err == nil || !strings.Contains(err.Error(), "production requires auth.mode=firebase") {
			t.Errorf("production/%s err = %v", mode, err)
		}
	}
	env := append(productionFirebaseEnv(),
		"FIREBASE_AUTH_EMULATOR_HOST=127.0.0.1:9099")
	_, err := load("", env)
	if err == nil || !strings.Contains(err.Error(), "emulator") {
		t.Errorf("production emulator err = %v", err)
	}
}

func TestFirebaseModeRequiresClientConfigAndMethods(t *testing.T) {
	for name, remove := range map[string]string{
		"project":     "INSTEADLY_FIREBASE_PROJECT_ID=",
		"api key":     "INSTEADLY_FIREBASE_API_KEY=",
		"auth domain": "INSTEADLY_FIREBASE_AUTH_DOMAIN=",
		"app id":      "INSTEADLY_FIREBASE_APP_ID=",
		"methods":     "INSTEADLY_AUTH_METHODS=",
	} {
		t.Run(name, func(t *testing.T) {
			env := firebaseEnv()
			for i := range env {
				if strings.HasPrefix(env[i], remove) {
					env[i] = remove
				}
			}
			if _, err := load("", env); err == nil {
				t.Fatalf("missing %s accepted", name)
			}
		})
	}
	if _, err := load("", append(firebaseEnv(), "INSTEADLY_AUTH_METHODS=password,email")); err == nil ||
		!strings.Contains(err.Error(), "auth.methods") {
		t.Errorf("unknown method err = %v", err)
	}
	if _, err := load("", []string{"INSTEADLY_ENVIRONMENT=staging"}); err == nil ||
		!strings.Contains(err.Error(), "environment") {
		t.Errorf("bad environment err = %v", err)
	}
}

func TestStaleTestPhoneFallbackEnvIsRejected(t *testing.T) {
	if _, err := load("", append(firebaseEnv(), "INSTEADLY_AUTH_TEST_PHONE_FALLBACK=true")); err == nil ||
		!strings.Contains(err.Error(), "unknown variable") ||
		!strings.Contains(err.Error(), "INSTEADLY_AUTH_TEST_PHONE_FALLBACK") {
		t.Fatalf("stale test phone fallback err = %v, want unknown-variable error", err)
	}
	cfg, err := load("", firebaseEnv())
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	for key := range cfg.Summary() {
		if strings.Contains(key, "test_phone") {
			t.Errorf("summary still exposes %q", key)
		}
	}
}

func TestFirebaseSummaryRedactsClientSecretAndCredentialPath(t *testing.T) {
	cfg, err := load("", append(firebaseEnv(),
		"INSTEADLY_FIREBASE_API_KEY=public-browser-key-not-in-summary",
		"INSTEADLY_FIREBASE_CREDENTIALS_FILE=/tmp/secret-service-account.json"))
	if err != nil {
		t.Fatal(err)
	}
	summary := cfg.Summary()
	raw := fmt.Sprintf("%v", summary)
	for _, secret := range []string{"public-browser-key-not-in-summary", "secret-service-account.json", "demo-insteadly.firebaseapp.com", "1:123456:web:abcdef"} {
		if strings.Contains(raw, secret) {
			t.Errorf("summary leaks %q: %s", secret, raw)
		}
	}
	if summary["firebase.project_id"] != "demo-insteadly" || summary["firebase.credentials_configured"] != true {
		t.Errorf("summary non-secret firebase fields = %v", summary)
	}
}

func TestStage5BConfigDefaultsAndFailClosed(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Retention.Enabled || cfg.Metrics.Enabled || cfg.RateLimits.Enabled {
		t.Fatalf("5B features must default off: %+v %+v %+v", cfg.Retention, cfg.Metrics, cfg.RateLimits)
	}
	if cfg.Metrics.Addr != "127.0.0.1:9090" || cfg.Retention.Batch != 100 || cfg.Retention.Tick <= 0 {
		t.Fatalf("5B defaults = %+v %+v", cfg.Retention, cfg.Metrics)
	}
	if _, err := load("", []string{"INSTEADLY_RETENTION_ENABLED=true"}); err == nil {
		t.Fatal("retention enabled without a policy file was accepted")
	}
	if _, err := load("", []string{"INSTEADLY_METRICS_ADDR=0.0.0.0:9090", "INSTEADLY_METRICS_ENABLED=true"}); err == nil {
		t.Fatal("non-loopback metrics address was accepted")
	}
	if _, err := load("", []string{`INSTEADLY_RATE_LIMITS_JSON={"unknown":{"requests":1,"window_seconds":60}}`}); err == nil {
		t.Fatal("unknown rate-limit class was accepted")
	}
	if _, err := load("", []string{`INSTEADLY_RATE_LIMITS_JSON={"auth":{"requests":0,"window_seconds":60}}`}); err == nil {
		t.Fatal("non-positive rate limit was accepted")
	}
	cfg, err = load("", []string{
		"INSTEADLY_RETENTION_ENABLED=true",
		"INSTEADLY_RETENTION_POLICY_FILE=/synthetic/policy.json",
		"INSTEADLY_METRICS_ENABLED=true",
		"INSTEADLY_RATE_LIMITS_ENABLED=true",
		`INSTEADLY_RATE_LIMITS_JSON={"export":{"requests":2,"window_seconds":3600}}`,
	})
	if err != nil {
		t.Fatalf("valid 5B env: %v", err)
	}
	if !cfg.Retention.Enabled || !cfg.Metrics.Enabled || !cfg.RateLimits.Enabled {
		t.Fatalf("5B enabled flags not applied: %+v", cfg)
	}
	if _, err := load("", []string{
		"INSTEADLY_RETENTION_APPROVAL_FILE=/synthetic/approval.json",
	}); err == nil ||
		!strings.Contains(err.Error(), "retention.approval_file requires retention.policy_file") {
		t.Fatalf("approval without a policy file error = %v", err)
	}
	cfg.Environment = "production"
	cfg.Retention.ApprovalFile = ""
	if err := cfg.validateStage5B(); err == nil ||
		!strings.Contains(err.Error(), "retention.approval_file: required for production") {
		t.Fatalf("production retention without approval error = %v", err)
	}
	cfg.Retention.ApprovalFile = "/synthetic/approval.json"
	if err := cfg.validateStage5B(); err != nil {
		t.Fatalf("production retention with approval config rejected: %v", err)
	}
}
