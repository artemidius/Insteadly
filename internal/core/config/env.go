package config

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// envPrefix marks every variable Insteadly owns. Anything else in the environment
// (or in .env) is ignored, so unrelated tooling settings never interfere.
const envPrefix = "INSTEADLY_"

// dotEnvPath is read relative to the process working directory. Missing is fine.
const dotEnvPath = ".env"

// setter applies one environment variable to the config.
type setter struct {
	apply func(*Config, string) error
	// secret only documents which values may never be logged. Values are never
	// logged or echoed in errors regardless of this flag.
	secret bool
}

// registry is the single source of truth for the env var names: it drives the
// loader, the strict unknown-variable check, and (indirectly) the docs.
var registry = map[string]setter{
	"INSTEADLY_ENVIRONMENT":         {apply: strSetter(func(c *Config, v string) { c.Environment = v })},
	"INSTEADLY_HTTP_ADDR":           {apply: strSetter(func(c *Config, v string) { c.HTTP.Addr = v })},
	"INSTEADLY_HTTP_PUBLIC_URL":     {apply: strSetter(func(c *Config, v string) { c.HTTP.PublicURL = v })},
	"INSTEADLY_LOG_LEVEL":           {apply: strSetter(func(c *Config, v string) { c.Log.Level = v })},
	"INSTEADLY_LOG_FORMAT":          {apply: strSetter(func(c *Config, v string) { c.Log.Format = v })},
	"INSTEADLY_TELEPHONY_PROVIDER":  {apply: strSetter(func(c *Config, v string) { c.Telephony.Provider = v })},
	"INSTEADLY_TWILIO_ACCOUNT_SID":  {apply: strSetter(func(c *Config, v string) { c.Telephony.Twilio.AccountSID = v }), secret: true},
	"INSTEADLY_TWILIO_AUTH_TOKEN":   {apply: strSetter(func(c *Config, v string) { c.Telephony.Twilio.AuthToken = v }), secret: true},
	"INSTEADLY_TWILIO_PHONE_NUMBER": {apply: strSetter(func(c *Config, v string) { c.Telephony.Twilio.PhoneNumber = v })},
	"INSTEADLY_TWILIO_MODE":         {apply: strSetter(func(c *Config, v string) { c.Telephony.Twilio.Mode = v })},
	"INSTEADLY_TWILIO_RING_TIMEOUT_SECONDS": {
		apply: intSetter(func(c *Config, v int) { c.Telephony.Twilio.RingTimeoutSeconds = v }),
	},
	"INSTEADLY_TELNYX_API_KEY": {
		apply:  strSetter(func(c *Config, v string) { c.Telephony.Telnyx.APIKey = v }),
		secret: true,
	},
	"INSTEADLY_TELNYX_CONNECTION_ID": {
		apply: strSetter(func(c *Config, v string) { c.Telephony.Telnyx.ConnectionID = v }),
	},
	"INSTEADLY_TELNYX_FROM_NUMBER": {
		apply: strSetter(func(c *Config, v string) { c.Telephony.Telnyx.FromNumber = v }),
	},
	"INSTEADLY_TELNYX_RING_TIMEOUT_SECONDS": {
		apply: intSetter(func(c *Config, v int) { c.Telephony.Telnyx.RingTimeoutSeconds = v }),
	},
	"INSTEADLY_TELNYX_WEBHOOK_PUBLIC_KEY": {
		apply: strSetter(func(c *Config, v string) { c.Telephony.Telnyx.WebhookPublicKey = v }),
	},
	"INSTEADLY_STT_PROVIDER":      {apply: strSetter(func(c *Config, v string) { c.STT.Provider = v })},
	"INSTEADLY_TTS_PROVIDER":      {apply: strSetter(func(c *Config, v string) { c.TTS.Provider = v })},
	"INSTEADLY_DIALOGUE_PROVIDER": {apply: strSetter(func(c *Config, v string) { c.Dialogue.Provider = v })},
	"INSTEADLY_STORAGE_PROVIDER":  {apply: strSetter(func(c *Config, v string) { c.Storage.Provider = v })},
	"INSTEADLY_STORAGE_LOCAL_DIR": {apply: strSetter(func(c *Config, v string) { c.Storage.Local.Dir = v })},
	"INSTEADLY_POSTGRES_DSN":      {apply: strSetter(func(c *Config, v string) { c.Storage.Postgres.DSN = v }), secret: true},
	"INSTEADLY_SCHEDULER_ENABLED": {apply: boolSetter(func(c *Config, v bool) { c.Scheduler.Enabled = v })},
	"INSTEADLY_SCHEDULER_TICK": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Scheduler.Tick = v }),
	},
	"INSTEADLY_SCHEDULER_MAX_ATTEMPTS": {
		apply: intSetter(func(c *Config, v int) { c.Scheduler.MaxAttempts = v }),
	},
	"INSTEADLY_SCHEDULER_MAX_CONCURRENT": {
		apply: intSetter(func(c *Config, v int) { c.Scheduler.MaxConcurrent = v }),
	},
	"INSTEADLY_SCHEDULER_LEASE": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Scheduler.Lease = v }),
	},
	"INSTEADLY_SCHEDULER_BUSY_BACKOFF": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Scheduler.BusyBackoff = v }),
	},
	"INSTEADLY_SCHEDULER_NO_ANSWER_BACKOFF": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Scheduler.NoAnswerBackoff = v }),
	},
	"INSTEADLY_SCHEDULER_ERROR_BACKOFF": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Scheduler.ErrorBackoff = v }),
	},
	"INSTEADLY_SCHEDULER_WINDOWS": {
		apply: strSetter(func(c *Config, v string) { c.Scheduler.WindowsJSON = v }),
	},
	"INSTEADLY_API_KEY": {apply: strSetter(func(c *Config, v string) { c.API.Key = v }), secret: true},
	"INSTEADLY_API_IDEMPOTENCY_TTL": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.API.IdempotencyTTL = v }),
	},
	"INSTEADLY_AUTH_MODE":    {apply: strSetter(func(c *Config, v string) { c.Auth.Mode = v })},
	"INSTEADLY_AUTH_METHODS": {apply: methodsSetter(func(c *Config, v []string) { c.Auth.Methods = v })},
	"INSTEADLY_FIREBASE_PROJECT_ID": {
		apply: strSetter(func(c *Config, v string) { c.Firebase.ProjectID = v }),
	},
	"INSTEADLY_FIREBASE_API_KEY": {
		apply: strSetter(func(c *Config, v string) { c.Firebase.APIKey = v }),
	},
	"INSTEADLY_FIREBASE_AUTH_DOMAIN": {
		apply: strSetter(func(c *Config, v string) { c.Firebase.AuthDomain = v }),
	},
	"INSTEADLY_FIREBASE_APP_ID": {
		apply: strSetter(func(c *Config, v string) { c.Firebase.AppID = v }),
	},
	"INSTEADLY_FIREBASE_CREDENTIALS_FILE": {
		apply:  strSetter(func(c *Config, v string) { c.Firebase.CredentialsFile = v }),
		secret: true,
	},
	"INSTEADLY_AUTH_SESSION_TTL": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Auth.SessionTTL = v }),
	},
	"INSTEADLY_AUTH_COOKIE_NAME": {apply: strSetter(func(c *Config, v string) { c.Auth.CookieName = v })},
	"INSTEADLY_AUTH_BCRYPT_COST": {
		apply: intSetter(func(c *Config, v int) { c.Auth.BcryptCost = v }),
	},
	"INSTEADLY_PUBLIC_SITE_ORIGIN": {apply: strSetter(func(c *Config, v string) { c.PublicSite.Origin = v })},
	"INSTEADLY_GOOGLE_SITE_VERIFICATION": {
		apply: strSetter(func(c *Config, v string) { c.PublicSite.GoogleSiteVerification = v }),
	},
	"INSTEADLY_BING_SITE_VERIFICATION": {
		apply: strSetter(func(c *Config, v string) { c.PublicSite.BingSiteVerification = v }),
	},
	"INSTEADLY_PUBLIC_ANALYTICS_PROVIDER": {
		apply: strSetter(func(c *Config, v string) { c.PublicSite.AnalyticsProvider = v }),
	},
	"INSTEADLY_PUBLIC_GA4_MEASUREMENT_ID": {
		apply: strSetter(func(c *Config, v string) { c.PublicSite.GA4MeasurementID = v }),
	},
	"INSTEADLY_PAYMENTS_PROVIDER": {apply: strSetter(func(c *Config, v string) { c.Payments.Provider = v })},
	"INSTEADLY_STRIPE_SECRET_KEY": {
		apply:  strSetter(func(c *Config, v string) { c.Payments.Stripe.SecretKey = v }),
		secret: true,
	},
	"INSTEADLY_STRIPE_WEBHOOK_SECRET": {
		apply:  strSetter(func(c *Config, v string) { c.Payments.Stripe.WebhookSecret = v }),
		secret: true,
	},
	"INSTEADLY_STRIPE_PRICE_ID": {
		apply: strSetter(func(c *Config, v string) { c.Payments.Stripe.PriceID = v }),
	},
	"INSTEADLY_RECORDING_ENABLED":  {apply: boolSetter(func(c *Config, v bool) { c.Recording.RecordingEnabled = v })},
	"INSTEADLY_TRANSCRIPT_ENABLED": {apply: boolSetter(func(c *Config, v bool) { c.Recording.TranscriptEnabled = v })},
	"INSTEADLY_AUDIO_ENABLED":      {apply: boolSetter(func(c *Config, v bool) { c.Recording.AudioEnabled = v })},
	"INSTEADLY_OPENAI_API_KEY": {
		apply:  strSetter(func(c *Config, v string) { c.OpenAI.APIKey = v }),
		secret: true,
	},
	"INSTEADLY_OPENAI_BASE_URL": {
		apply: strSetter(func(c *Config, v string) { c.OpenAI.BaseURL = v }),
	},
	"INSTEADLY_OPENAI_DIALOGUE_MODEL": {
		apply: strSetter(func(c *Config, v string) { c.OpenAI.DialogueModel = v }),
	},
	"INSTEADLY_DEEPSEEK_API_KEY": {
		apply:  strSetter(func(c *Config, v string) { c.DeepSeek.APIKey = v }),
		secret: true,
	},
	"INSTEADLY_DEEPSEEK_API_BASE_URL": {
		apply: strSetter(func(c *Config, v string) { c.DeepSeek.BaseURL = v }),
	},
	"INSTEADLY_DEEPSEEK_DIALOGUE_MODEL": {
		apply: strSetter(func(c *Config, v string) { c.DeepSeek.DialogueModel = v }),
	},
	"INSTEADLY_NOTIFY_PROVIDER": {
		apply: strSetter(func(c *Config, v string) { c.Notify.Provider = v }),
	},
	"INSTEADLY_NOTIFY_WEBHOOK_URL": {
		apply:  strSetter(func(c *Config, v string) { c.Notify.Webhook.URL = v }),
		secret: true,
	},
	"INSTEADLY_NOTIFY_WEBHOOK_CHANNEL": {
		apply: strSetter(func(c *Config, v string) { c.Notify.Webhook.Channel = v }),
	},
	"INSTEADLY_GIGGY_API_KEY": {apply: strSetter(func(c *Config, v string) { c.Giggy.APIKey = v }), secret: true},
	"INSTEADLY_GIGGY_API_BASE_URL": {
		apply: strSetter(func(c *Config, v string) { c.Giggy.BaseURL = v }),
	},
	"INSTEADLY_GIGGY_TTS_VOICE": {
		apply: strSetter(func(c *Config, v string) { c.Giggy.TTS.DefaultVoice = v }),
	},
	"INSTEADLY_GIGGY_TTS_MODE": {
		apply: strSetter(func(c *Config, v string) { c.Giggy.TTS.Mode = v }),
	},
	"INSTEADLY_INTAKE_ASSISTANT_PROVIDER": {
		apply: strSetter(func(c *Config, v string) { c.IntakeAssistant.Provider = v }),
	},
	"INSTEADLY_INTAKE_ASSISTANT_HEALTH_DATA_APPROVED": {
		apply: boolSetter(func(c *Config, v bool) { c.IntakeAssistant.HealthDataApproved = v }),
	},
	"INSTEADLY_INTAKE_ASSISTANT_RATE_LIMIT_PER_HOUR": {
		apply: intSetter(func(c *Config, v int) { c.IntakeAssistant.RateLimitPerHour = v }),
	},
	"INSTEADLY_INTAKE_ASSISTANT_MAX_CONCURRENT": {
		apply: intSetter(func(c *Config, v int) { c.IntakeAssistant.MaxConcurrent = v }),
	},
	"INSTEADLY_INTAKE_ASSISTANT_TIMEOUT": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.IntakeAssistant.Timeout = v }),
	},
	"INSTEADLY_CALL_CARD_MAX_CREDIT_SPEND": {
		apply: intSetter(func(c *Config, v int) { c.CallCards.MaxCreditSpend = v }),
	},
	"INSTEADLY_CALLS_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.Calls.Enabled = v }),
	},
	"INSTEADLY_CALLS_TICK": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Calls.Tick = v }),
	},
	"INSTEADLY_CALLS_MAX_CONCURRENT": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxConcurrent = v }),
	},
	"INSTEADLY_CALLS_MAX_CANDIDATES": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxCandidates = v }),
	},
	"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_CANDIDATE": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxAttemptsPerCandidate = v }),
	},
	"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_REQUEST": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxAttemptsPerRequest = v }),
	},
	"INSTEADLY_CALLS_LEASE": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Calls.Lease = v }),
	},
	"INSTEADLY_CALLS_BUSY_BACKOFF": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Calls.BusyBackoff = v }),
	},
	"INSTEADLY_CALLS_NO_ANSWER_BACKOFF": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Calls.NoAnswerBackoff = v }),
	},
	"INSTEADLY_CALLS_ERROR_BACKOFF": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Calls.ErrorBackoff = v }),
	},
	"INSTEADLY_CALLS_MAX_ACTIVE_PER_USER": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxActivePerUser = v }),
	},
	"INSTEADLY_CALLS_MAX_ACTIVE_PER_PRACTICE": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxActivePerPractice = v }),
	},
	"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_USER_24H": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxAttemptsPerUser24h = v }),
	},
	"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_USER_PRACTICE_24H": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxAttemptsPerUserPractice24h = v }),
	},
	"INSTEADLY_CALLS_MAX_ATTEMPTS_PER_PRACTICE_24H": {
		apply: intSetter(func(c *Config, v int) { c.Calls.MaxAttemptsPerPractice24h = v }),
	},
	"INSTEADLY_CALLS_WINDOW_HORIZON_DAYS": {
		apply: intSetter(func(c *Config, v int) { c.Calls.WindowHorizonDays = v }),
	},
	"INSTEADLY_CALLS_CREDIT_RETRY": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Calls.CreditRetry = v }),
	},
	"INSTEADLY_CALL_LANGUAGE_PROFILES": {
		apply: strSetter(func(c *Config, v string) { c.Calls.LanguageProfilesJSON = v }),
	},
	"INSTEADLY_CALL_TRANSCRIPT_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.Transcript.Enabled = v }),
	},
	"INSTEADLY_CALL_TRANSCRIPT_RETENTION": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Transcript.Retention = v }),
	},
	// Plan-compatible retention alias. Setting the legacy recording transcript flag
	// together with this value enables Stage 4B capture; the legacy flag alone keeps its
	// original C7 meaning and does not enable call-request capture.
	"INSTEADLY_TRANSCRIPT_RETENTION": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Transcript.Retention = v }),
	},
	"INSTEADLY_NOTIFICATIONS_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.Notifications.Enabled = v }),
	},
	"INSTEADLY_NOTIFICATIONS_POLICY_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Notifications.PolicyFile = v }),
	},
	"INSTEADLY_NOTIFICATIONS_APPROVAL_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Notifications.ApprovalFile = v }),
	},
	"INSTEADLY_NOTIFICATIONS_TICK": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Notifications.Tick = v }),
	},
	"INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER": {
		apply: strSetter(func(c *Config, v string) { c.Notifications.EmailProvider = v }),
	},
	"INSTEADLY_NOTIFICATIONS_EMAIL_FROM": {
		apply: strSetter(func(c *Config, v string) { c.Notifications.EmailFrom = v }),
	},
	"INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY": {
		apply:  strSetter(func(c *Config, v string) { c.Notifications.EmailHashKey = v }),
		secret: true,
	},
	"INSTEADLY_RESEND_API_KEY": {
		apply:  strSetter(func(c *Config, v string) { c.Notifications.ResendAPIKey = v }),
		secret: true,
	},
	"INSTEADLY_RESEND_WEBHOOK_SECRET": {
		apply:  strSetter(func(c *Config, v string) { c.Notifications.ResendWebhookSecret = v }),
		secret: true,
	},
	"INSTEADLY_CREDIT_EXPIRY_INTERVAL": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Notifications.CreditExpiryInterval = v }),
	},
	"INSTEADLY_SUPPORT_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.Support.Enabled = v }),
	},
	"INSTEADLY_SUPPORT_MAX_GRANT_TTL": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Support.MaxGrantTTL = v }),
	},
	"INSTEADLY_SUPPORT_NOTICE_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Support.NoticeFile = v }),
	},
	"INSTEADLY_RETENTION_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.Retention.Enabled = v }),
	},
	"INSTEADLY_RETENTION_POLICY_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Retention.PolicyFile = v }),
	},
	"INSTEADLY_RETENTION_APPROVAL_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Retention.ApprovalFile = v }),
	},
	"INSTEADLY_RETENTION_TICK": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Retention.Tick = v }),
	},
	"INSTEADLY_RETENTION_BATCH": {
		apply: intSetter(func(c *Config, v int) { c.Retention.Batch = v }),
	},
	"INSTEADLY_ACCOUNT_DELETION_TICK": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Retention.AccountDeletionTick = v }),
	},
	"INSTEADLY_METRICS_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.Metrics.Enabled = v }),
	},
	"INSTEADLY_METRICS_ADDR": {
		apply: strSetter(func(c *Config, v string) { c.Metrics.Addr = v }),
	},
	"INSTEADLY_BACKUP_MARKER_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Backup.MarkerFile = v }),
	},
	"INSTEADLY_BACKUP_MAX_AGE": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Backup.MaxAge = v }),
	},
	"INSTEADLY_RATE_LIMITS_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.RateLimits.Enabled = v }),
	},
	"INSTEADLY_RATE_LIMITS_JSON": {
		apply: strSetter(func(c *Config, v string) { c.RateLimits.JSON = v }),
	},
	"INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES": {
		apply: strSetter(func(c *Config, v string) { c.RateLimits.TrustedProxies = v }),
	},
	"INSTEADLY_TRANSLATOR_PROVIDER": {
		apply: strSetter(func(c *Config, v string) { c.Translator.Provider = v }),
	},
	"INSTEADLY_TRANSLATOR_HEALTH_DATA_APPROVED": {
		apply: boolSetter(func(c *Config, v bool) { c.Translator.HealthDataApproved = v }),
	},
	"INSTEADLY_TRANSLATOR_TIMEOUT": {
		apply: durationSetter(func(c *Config, v time.Duration) { c.Translator.Timeout = v }),
	},
	"INSTEADLY_TRANSLATOR_MAX_ATTEMPTS": {
		apply: intSetter(func(c *Config, v int) { c.Translator.MaxAttempts = v }),
	},
	"INSTEADLY_WITHDRAWALS_ENABLED": {
		apply: boolSetter(func(c *Config, v bool) { c.Withdrawals.Enabled = v }),
	},
	"INSTEADLY_WITHDRAWALS_APPROVAL_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Withdrawals.ApprovalFile = v }),
	},
	"INSTEADLY_LAUNCH_AUTHORIZATION_FILE": {
		apply: strSetter(func(c *Config, v string) { c.Launch.AuthorizationFile = v }),
	},
	"INSTEADLY_CALL_PACKS_MODE": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.Mode = v }),
	},
	"INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.LivePriceCalls5 = v }),
	},
	"INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_10": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.LivePriceCalls10 = v }),
	},
	"INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_20": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.LivePriceCalls20 = v }),
	},
	"INSTEADLY_CALL_PACKS_TAX_TREATMENT": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.TaxTreatment = v }),
	},
	"INSTEADLY_CALL_PACKS_STRIPE_TAX": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.StripeTax = v }),
	},
	"INSTEADLY_CALL_PACKS_INVOICE_CREATION": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.InvoiceCreation = v }),
	},
	"INSTEADLY_CALL_PACKS_TAX_DISPLAY": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.TaxDisplay = v }),
	},
	"INSTEADLY_CALL_PACKS_PRODUCT_TAX_CODE": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.ProductTaxCode = v }),
	},
	"INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE": {
		apply: strSetter(func(c *Config, v string) { c.CallPacks.PreCallNotice = v }),
	},
	"INSTEADLY_CATALOGUE_MODE": {
		apply: strSetter(func(c *Config, v string) { c.Catalogue.Mode = v }),
	},
	"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET": {
		apply:  strSetter(func(c *Config, v string) { c.CallPacks.StripeCreditsWebhookSecret = v }),
		secret: true,
	},
	"INSTEADLY_STRIPE_CREDITS_LIVE_WEBHOOK_SECRET": {
		apply:  strSetter(func(c *Config, v string) { c.CallPacks.StripeCreditsLiveWebhookSecret = v }),
		secret: true,
	},
}

func methodsSetter(fn func(*Config, []string)) func(*Config, string) error {
	return func(c *Config, v string) error {
		methods := make([]string, 0, 4)
		seen := make(map[string]struct{}, 4)
		for _, part := range strings.Split(v, ",") {
			method := strings.ToLower(strings.TrimSpace(part))
			if method == "" {
				continue
			}
			if _, dup := seen[method]; dup {
				continue
			}
			seen[method] = struct{}{}
			methods = append(methods, method)
		}
		fn(c, methods)
		return nil
	}
}

func strSetter(fn func(*Config, string)) func(*Config, string) error {
	return func(c *Config, v string) error { fn(c, v); return nil }
}

func boolSetter(fn func(*Config, bool)) func(*Config, string) error {
	return func(c *Config, v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return fmt.Errorf("expected true/false, got %q", v)
		}
		fn(c, b)
		return nil
	}
}

func intSetter(fn func(*Config, int)) func(*Config, string) error {
	return func(c *Config, v string) error {
		n, err := strconv.Atoi(v)
		if err != nil {
			return fmt.Errorf("expected an integer, got %q", v)
		}
		fn(c, n)
		return nil
	}
}

func durationSetter(fn func(*Config, time.Duration)) func(*Config, string) error {
	return func(c *Config, v string) error {
		d, err := time.ParseDuration(v)
		if err != nil {
			return fmt.Errorf("expected a duration like 5s or 2m, got %q", v)
		}
		fn(c, d)
		return nil
	}
}

func defaults() Config {
	return Config{
		Environment: "development",
		HTTP:        HTTP{Addr: "127.0.0.1:8080"},
		Telephony:   Telephony{Provider: "stub", Twilio: Twilio{Mode: "voice-api"}},
		STT:         STT{Provider: "stub"},
		TTS:         TTS{Provider: "stub"},
		Dialogue:    Dialogue{Provider: "stub"},
		Storage:     Storage{Provider: "local", Local: Local{Dir: "./data"}},
		Scheduler: Scheduler{
			Enabled:         true,
			Tick:            5 * time.Second,
			MaxAttempts:     3,
			MaxConcurrent:   8,
			Lease:           2 * time.Minute,
			BusyBackoff:     15 * time.Minute,
			NoAnswerBackoff: 30 * time.Minute,
			ErrorBackoff:    5 * time.Minute,
			WindowsJSON:     DefaultSchedulerWindows,
		},
		API: API{IdempotencyTTL: 10 * time.Minute},
		Auth: Auth{
			Mode:       "off",
			SessionTTL: 24 * time.Hour,
			CookieName: "insteadly_session",
			BcryptCost: 12,
			Methods:    []string{"password"},
		},
		PublicSite: PublicSite{AnalyticsProvider: "off"},
		Payments:   Payments{Provider: "stub"},
		Notify:     Notify{Provider: "off", Webhook: NotifyWebhook{Channel: "email"}},
		IntakeAssistant: IntakeAssistant{
			Provider:         "off",
			RateLimitPerHour: 30,
			MaxConcurrent:    4,
			Timeout:          20 * time.Second,
		},
		CallCards: CallCards{MaxCreditSpend: 1},
		CallPacks: CallPacks{Mode: "disabled"},
		Catalogue: Catalogue{Mode: "shipping"},
		Calls: Calls{
			Enabled:                       false,
			Tick:                          5 * time.Second,
			MaxConcurrent:                 4,
			MaxCandidates:                 5,
			MaxAttemptsPerCandidate:       3,
			MaxAttemptsPerRequest:         6,
			Lease:                         10 * time.Minute,
			BusyBackoff:                   15 * time.Minute,
			NoAnswerBackoff:               30 * time.Minute,
			ErrorBackoff:                  5 * time.Minute,
			MaxActivePerUser:              1,
			MaxActivePerPractice:          1,
			MaxAttemptsPerUser24h:         10,
			MaxAttemptsPerUserPractice24h: 3,
			MaxAttemptsPerPractice24h:     5,
			WindowHorizonDays:             28,
			CreditRetry:                   5 * time.Minute,
			LanguageProfilesJSON:          DefaultCallLanguageProfiles,
		},
		Transcript: Transcript{Enabled: false},
		Translator: Translator{Provider: "off", Timeout: 20 * time.Second, MaxAttempts: 3},
		Notifications: Notifications{
			Enabled: false, Tick: 30 * time.Second, EmailProvider: "off",
		},
		Support: Support{Enabled: false, MaxGrantTTL: time.Hour},
		Retention: Retention{
			Enabled: false, Tick: 30 * time.Second, Batch: 100,
			AccountDeletionTick: 30 * time.Second,
		},
		Metrics:    Metrics{Enabled: false, Addr: "127.0.0.1:9090"},
		Backup:     Backup{},
		RateLimits: RateLimits{Enabled: false},
		OpenAI: OpenAI{
			BaseURL:       "https://api.openai.com/v1",
			DialogueModel: "gpt-4o-mini",
		},
		DeepSeek: DeepSeek{
			BaseURL:       "https://api.deepseek.com",
			DialogueModel: "deepseek-flash",
		},
		Giggy: Giggy{
			BaseURL: "https://api.giggy.ai",
			TTS:     GiggyTTS{DefaultVoice: "912cc55b-d819-5eda-9d89-df2ec59bb565", Mode: "fast"},
		},
		Log: Log{Level: "info", Format: "text"},
	}
}

// Load applies defaults, then ./.env (if present), then the process environment,
// then validates. Strict about unknown INSTEADLY_* names.
func Load() (Config, error) {
	return load(dotEnvPath, os.Environ())
}

// load is the testable core of Load. An empty dotEnvPath means "no .env file".
func load(path string, environ []string) (Config, error) {
	c := defaults()
	if path != "" {
		if err := applyDotEnv(&c, path); err != nil {
			return c, err
		}
	}
	if err := applyEnviron(&c, environ); err != nil {
		return c, err
	}
	// Plan-compatible alias: the approved plan calls the pair
	// INSTEADLY_TRANSCRIPT_ENABLED + INSTEADLY_TRANSCRIPT_RETENTION. The enabled name is
	// shared with the legacy C7 recording flag, so it enables Stage 4B only when a
	// retention value is also configured. The dedicated CALL_TRANSCRIPT pair always works.
	if !c.Transcript.Enabled && c.Recording.TranscriptEnabled && c.Transcript.Retention > 0 {
		c.Transcript.Enabled = true
	}
	// The standard Firebase Admin SDK selector is outside the INSTEADLY_* namespace.
	c.Firebase.EmulatorHost = strings.TrimSpace(environValue(environ, "FIREBASE_AUTH_EMULATOR_HOST"))
	// A trailing slash is a common copy/paste artifact from tunnel tools and would turn
	// webhook URLs into "https://host//webhooks/...". Normalize once, before validation.
	c.HTTP.PublicURL = strings.TrimRight(c.HTTP.PublicURL, "/")
	c.Giggy.BaseURL = strings.TrimRight(strings.TrimSpace(c.Giggy.BaseURL), "/")
	c.OpenAI.BaseURL = strings.TrimRight(strings.TrimSpace(c.OpenAI.BaseURL), "/")
	c.DeepSeek.BaseURL = strings.TrimRight(strings.TrimSpace(c.DeepSeek.BaseURL), "/")
	// Secret-safe normalization: trim every new C6/C7 string before validation. Values
	// are never logged or echoed in errors.
	c.Environment = strings.TrimSpace(c.Environment)
	c.Auth.Mode = strings.TrimSpace(c.Auth.Mode)
	c.Auth.CookieName = strings.TrimSpace(c.Auth.CookieName)
	c.Firebase.ProjectID = strings.TrimSpace(c.Firebase.ProjectID)
	c.Firebase.APIKey = strings.TrimSpace(c.Firebase.APIKey)
	c.Firebase.AuthDomain = strings.TrimSpace(c.Firebase.AuthDomain)
	c.Firebase.AppID = strings.TrimSpace(c.Firebase.AppID)
	c.Firebase.CredentialsFile = strings.TrimSpace(c.Firebase.CredentialsFile)
	c.Payments.Provider = strings.TrimSpace(c.Payments.Provider)
	c.Payments.Stripe.SecretKey = strings.TrimSpace(c.Payments.Stripe.SecretKey)
	c.Payments.Stripe.WebhookSecret = strings.TrimSpace(c.Payments.Stripe.WebhookSecret)
	c.Payments.Stripe.PriceID = strings.TrimSpace(c.Payments.Stripe.PriceID)
	c.PublicSite.Origin = strings.TrimRight(strings.TrimSpace(c.PublicSite.Origin), "/")
	c.PublicSite.GoogleSiteVerification = strings.TrimSpace(c.PublicSite.GoogleSiteVerification)
	c.PublicSite.BingSiteVerification = strings.TrimSpace(c.PublicSite.BingSiteVerification)
	c.PublicSite.AnalyticsProvider = strings.TrimSpace(c.PublicSite.AnalyticsProvider)
	c.PublicSite.GA4MeasurementID = strings.TrimSpace(c.PublicSite.GA4MeasurementID)
	c.IntakeAssistant.Provider = strings.TrimSpace(c.IntakeAssistant.Provider)
	c.Translator.Provider = strings.TrimSpace(c.Translator.Provider)
	c.Telephony.Telnyx.APIKey = strings.TrimSpace(c.Telephony.Telnyx.APIKey)
	c.Telephony.Telnyx.ConnectionID = strings.TrimSpace(c.Telephony.Telnyx.ConnectionID)
	c.Telephony.Telnyx.FromNumber = strings.TrimSpace(c.Telephony.Telnyx.FromNumber)
	c.Telephony.Telnyx.WebhookPublicKey = strings.TrimSpace(c.Telephony.Telnyx.WebhookPublicKey)
	c.OpenAI.APIKey = strings.TrimSpace(c.OpenAI.APIKey)
	c.DeepSeek.APIKey = strings.TrimSpace(c.DeepSeek.APIKey)
	// The model is compared verbatim to a provider id; trim would hide a copy/paste
	// error, so it is validated with checkNonEmptyTrim instead of normalized here.
	c.CallPacks.Mode = strings.TrimSpace(c.CallPacks.Mode)
	c.CallPacks.StripeCreditsWebhookSecret = strings.TrimSpace(c.CallPacks.StripeCreditsWebhookSecret)
	c.CallPacks.StripeCreditsLiveWebhookSecret = strings.TrimSpace(c.CallPacks.StripeCreditsLiveWebhookSecret)
	c.CallPacks.LivePriceCalls5 = strings.TrimSpace(c.CallPacks.LivePriceCalls5)
	c.CallPacks.LivePriceCalls10 = strings.TrimSpace(c.CallPacks.LivePriceCalls10)
	c.CallPacks.LivePriceCalls20 = strings.TrimSpace(c.CallPacks.LivePriceCalls20)
	c.CallPacks.TaxTreatment = strings.TrimSpace(c.CallPacks.TaxTreatment)
	c.CallPacks.StripeTax = strings.TrimSpace(c.CallPacks.StripeTax)
	c.CallPacks.InvoiceCreation = strings.TrimSpace(c.CallPacks.InvoiceCreation)
	c.CallPacks.TaxDisplay = strings.TrimSpace(c.CallPacks.TaxDisplay)
	c.CallPacks.ProductTaxCode = strings.TrimSpace(c.CallPacks.ProductTaxCode)
	c.CallPacks.PreCallNotice = strings.TrimSpace(c.CallPacks.PreCallNotice)
	c.Catalogue.Mode = strings.TrimSpace(c.Catalogue.Mode)
	c.Notify.Provider = strings.TrimSpace(c.Notify.Provider)
	c.Notifications.PolicyFile = strings.TrimSpace(c.Notifications.PolicyFile)
	c.Notifications.EmailProvider = strings.TrimSpace(c.Notifications.EmailProvider)
	c.Notifications.EmailFrom = strings.TrimSpace(c.Notifications.EmailFrom)
	c.Notifications.EmailHashKey = strings.TrimSpace(c.Notifications.EmailHashKey)
	c.Notifications.ResendAPIKey = strings.TrimSpace(c.Notifications.ResendAPIKey)
	c.Notify.Webhook.URL = strings.TrimSpace(c.Notify.Webhook.URL)
	c.Notify.Webhook.Channel = strings.TrimSpace(c.Notify.Webhook.Channel)
	// Config only trims the DSN; parsing/validating it belongs to the adapter, keeping
	// this package free of pgx.
	c.Storage.Postgres.DSN = strings.TrimSpace(c.Storage.Postgres.DSN)
	if err := c.Validate(); err != nil {
		return c, err
	}
	return c, nil
}

// applyDotEnv parses path and applies INSTEADLY_* assignments. The format is one
// KEY=VALUE per line; blank lines and # comments are skipped. Quotes and escapes are
// deliberately not supported (tokens are plain alphanumerics) — a quoted value keeps
// its quotes, so loud breakage beats a silent half-parse.
func applyDotEnv(c *Config, path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("config: open %s: %w", path, err)
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if !ok {
			// Never include the line text: it may hold a secret.
			return fmt.Errorf("config: %s: line %d: expected KEY=VALUE", path, lineNo)
		}
		name = strings.TrimSpace(name)
		value = strings.TrimSpace(value)
		if !strings.HasPrefix(name, envPrefix) {
			continue // unrelated variables (e.g. TWILIO_* without prefix) are ignored
		}
		if err := applyOne(c, name, value); err != nil {
			return fmt.Errorf("config: %s: line %d: %w", path, lineNo, err)
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("config: read %s: %w", path, err)
	}
	return nil
}

// applyEnviron applies INSTEADLY_* variables from environ last, so the real process
// environment always wins over .env.
func applyEnviron(c *Config, environ []string) error {
	for _, kv := range environ {
		name, value, _ := strings.Cut(kv, "=")
		if !strings.HasPrefix(name, envPrefix) {
			continue
		}
		if err := applyOne(c, name, value); err != nil {
			return fmt.Errorf("config: %w", err)
		}
	}
	return nil
}

// applyOne routes one name/value pair through the registry. Strict mode: an unknown
// INSTEADLY_* name is a hard error, because a typo silently changing policy (e.g. a
// recording toggle) is worse than a crash.
func environValue(environ []string, name string) string {
	for _, kv := range environ {
		key, value, ok := strings.Cut(kv, "=")
		if ok && key == name {
			return value
		}
	}
	return ""
}

func applyOne(c *Config, name, value string) error {
	s, ok := registry[name]
	if !ok {
		return fmt.Errorf("unknown variable %q (not an Insteadly setting)", name)
	}
	if err := s.apply(c, value); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
