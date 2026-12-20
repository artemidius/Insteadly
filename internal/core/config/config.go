// Package config holds the typed configuration surface and the environment loader.
//
// The config mirrors DESIGN.md §2.3: providers are swappable by name, and only the
// composition root (internal/app) resolves those names into concrete adapters. Secrets
// (telephony, speech, dialogue providers) live in this struct but must never reach logs —
// see Summary.
package config

import (
	"encoding/json"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/artemidius/insteadly/internal/core/ratelimit"
)

// Config is the complete, validated configuration of the binary.
type Config struct {
	Environment     string
	HTTP            HTTP
	Telephony       Telephony
	STT             STT
	TTS             TTS
	Dialogue        Dialogue
	Storage         Storage
	Scheduler       Scheduler
	API             API
	Recording       Policy
	Giggy           Giggy    // speech provider (TTS and STT)
	OpenAI          OpenAI   // Dialogue alternative provider (C7)
	DeepSeek        DeepSeek // Dialogue alternative provider
	Auth            Auth
	Firebase        Firebase
	Payments        Payments
	Notify          Notify
	PublicSite      PublicSite
	IntakeAssistant IntakeAssistant
	CallCards       CallCards
	CallPacks       CallPacks
	Catalogue       Catalogue
	Demo            Demo
	Calls           Calls
	Transcript      Transcript
	Translator      Translator
	Notifications   Notifications
	Support         Support
	Retention       Retention
	Withdrawals     Withdrawals
	Launch          Launch
	Metrics         Metrics
	Backup          Backup
	RateLimits      RateLimits
	Log             Log
}

// HTTP configures the API listener.
type HTTP struct {
	Addr string // host:port
	// PublicURL is the externally reachable https origin of this process (for example a
	// tunnel URL). Telephony webhooks use it to build the URLs Twilio is told to call,
	// and webhook signatures are validated against it. Empty when no public provider is
	// selected.
	PublicURL string
}

// Telephony selects the telephony adapter and holds its settings.
type Telephony struct {
	Provider string // "stub" | "twilio" | "telnyx"
	Twilio   Twilio
	Telnyx   Telnyx
}

// Telnyx holds the Telnyx Call Control adapter settings. APIKey is a secret.
type Telnyx struct {
	APIKey             string // secret
	ConnectionID       string // Call Control connection/app id (not a credential)
	FromNumber         string // caller-id number, E.164
	RingTimeoutSeconds int    // 0 = Telnyx default, else 5..600
	// WebhookPublicKey is the account's Ed25519 public key (base64 raw key or PEM) used
	// to verify Telnyx's webhook and media-stream signatures. Optional: when unset,
	// signed requests are rejected (fail closed) and only the unguessable per-call path
	// guards the callback. It is a public key, not a secret.
	WebhookPublicKey string
}

// Twilio holds the Twilio adapter settings. AccountSID and AuthToken are secrets.
type Twilio struct {
	AccountSID         string // secret
	AuthToken          string // secret
	PhoneNumber        string // caller-id number bought in Twilio console
	Mode               string // "voice-api" | "sip-trunk"
	RingTimeoutSeconds int    // Twilio call Timeout; 0 = Twilio default, else 5..600
}

// STT selects the speech-to-text adapter.
type STT struct{ Provider string } // "stub" | "giggy"

// TTS selects the text-to-speech adapter.
type TTS struct{ Provider string } // "stub" | "giggy"

// Dialogue selects the dialogue (LLM) adapter.
type Dialogue struct{ Provider string } // "stub" | "openai" | "deepseek"

// Storage selects the persistence adapter.
type Storage struct {
	Provider string // "local" | "postgres"
	Local    Local
	Postgres Postgres
}

// Local configures the local-disk storage adapter. In postgres mode it still hosts
// blobs (C5 does not build a Postgres blob store).
type Local struct {
	Dir string // data dir, default "./data"
}

// Postgres configures the Postgres order/scheduler store. DSN is a secret; config only
// trims and checks non-empty, while the adapter parses it (keeping config dependency-free).
type Postgres struct {
	DSN string // secret; full libpq/URL connstring
}

// DefaultSchedulerWindows is the no-env opening window: Mon–Fri 08:00–18:00 in the
// scheduler's configured location (Europe/Vienna). It is config, not hardcoded policy.
const DefaultSchedulerWindows = `[{"dow":"mon","start":"08:00","end":"18:00"},` +
	`{"dow":"tue","start":"08:00","end":"18:00"},` +
	`{"dow":"wed","start":"08:00","end":"18:00"},` +
	`{"dow":"thu","start":"08:00","end":"18:00"},` +
	`{"dow":"fri","start":"08:00","end":"18:00"}]`

// Scheduler configures the in-process orchestration loop.
type Scheduler struct {
	Enabled         bool
	Tick            time.Duration
	MaxAttempts     int
	MaxConcurrent   int
	Lease           time.Duration
	BusyBackoff     time.Duration
	NoAnswerBackoff time.Duration
	ErrorBackoff    time.Duration
	WindowsJSON     string // JSON array: [{"dow":"mon","start":"08:00","end":"18:00"}, …]
}

// API configures the prototype place-call surface. Key is a secret; an empty key
// disables auth (development only, never production security).
type API struct {
	Key            string // secret
	IdempotencyTTL time.Duration
}

// Policy holds the global recording defaults (DESIGN.md §3.4).
type Policy struct {
	RecordingEnabled  bool
	TranscriptEnabled bool
	AudioEnabled      bool
}

// Giggy holds the Giggy speech settings. APIKey is a secret; the base URL and default
// voice are non-secret. It is shared by the TTS and STT adapters.
type Giggy struct {
	APIKey  string // secret; required only when a giggy provider is selected
	BaseURL string // https origin, no path
	TTS     GiggyTTS
}

// GiggyTTS holds the Giggy text-to-speech settings.
type GiggyTTS struct {
	DefaultVoice string // Giggy voice UUID; non-secret
	Mode         string // "fast" | "streaming"
}

// OpenAI holds the OpenAI ChatGPT settings used by the alternative Dialogue adapter.
// APIKey is a secret; the base URL and model are non-secret protocol settings.
type OpenAI struct {
	APIKey        string // secret
	BaseURL       string
	DialogueModel string
}

// DeepSeek holds the DeepSeek chat settings used by the alternative Dialogue adapter.
// APIKey is a secret; the base URL and model are non-secret protocol settings.
type DeepSeek struct {
	APIKey        string // secret
	BaseURL       string // https origin, no path/query/userinfo/fragment
	DialogueModel string
}

// Notify selects the notification adapter and holds its settings. Provider "off" is
// the default: no notifier is built and no worker starts.
type Notify struct {
	Provider string // "off" | "log" | "webhook"
	Webhook  NotifyWebhook
}

// NotifyWebhook configures the HTTP webhook notifier. URL is a secret (it may carry a
// bearer-like query token) and is always redacted from Summary.
type NotifyWebhook struct {
	URL     string // secret
	Channel string // "email" | "sms"
}

// Auth configures user-facing authentication. Mode "off" (the default) preserves the
// C5 unauthenticated API; "cookie" is the legacy development/test password path;
// "firebase" enables server-verified Firebase identities and opaque app sessions.
type Auth struct {
	Mode       string        // "off" | "cookie" | "firebase"
	SessionTTL time.Duration // login lifetime, also the cookie Max-Age
	CookieName string        // session cookie name
	BcryptCost int           // password hash cost, 4..31 (default 12)
	Methods    []string      // configured Firebase methods: password,phone,google,apple
}

// Firebase holds the server-only Admin SDK settings and the public browser config. The
// API key is a public Firebase client identifier, never a server credential; it is still
// never emitted by Summary. CredentialsFile is optional (empty means ADC).
type Firebase struct {
	ProjectID       string
	APIKey          string
	AuthDomain      string
	AppID           string
	CredentialsFile string
	// EmulatorHost mirrors the standard FIREBASE_AUTH_EMULATOR_HOST selector. It is
	// development/test only and rejected in production.
	EmulatorHost string
}

// Payments selects the payment adapter.
type Payments struct {
	Provider string // "stub" | "stripe"
	Stripe   Stripe
}

// Stripe holds the Stripe adapter settings. SecretKey and WebhookSecret are secrets and
// are never logged; config only trims and non-empty-checks them (the adapter parses them).
type Stripe struct {
	SecretKey     string // secret
	WebhookSecret string // secret
	PriceID       string // one Stripe Price id for the prototype
}

// PublicSite configures the server-rendered public site. All values are non-secret.
// An empty Origin is the fail-closed default: pages are noindex and no sitemap is served.
type PublicSite struct {
	Origin                 string // canonical site origin; empty => noindex
	GoogleSiteVerification string // owner-supplied Search Console meta token; empty allowed
	BingSiteVerification   string // owner-supplied Bing meta token; empty allowed
	AnalyticsProvider      string // "off" | "ga4"
	GA4MeasurementID       string // public id; required only for ga4
}

// IntakeAssistant configures the optional AI draft assistant. Provider "off" is the
// default: no assistant adapter is built and no health data can leave the server. A real
// provider requires an explicit health-data approval and that provider's existing config.
type IntakeAssistant struct {
	Provider           string // "off" | "openai" | "deepseek"
	HealthDataApproved bool
	RateLimitPerHour   int
	MaxConcurrent      int // process-wide in-flight provider calls; positive
	Timeout            time.Duration
}

// CallCards configures the call-card limits. MaxCreditSpend is the hard cap for an
// "any suitable practice" maximum; a specific practice always uses 1. Changing the
// default cap is a product-review decision.
type CallCards struct {
	MaxCreditSpend int
}

// CallPacks configures call-pack checkout. Mode "disabled" is the default; "test" is
// development-only and "live" is production-only. Each active mode has its own Stripe
// key, webhook secret, catalogue and explicit owner inputs; neither falls back to the
// other. Live pricing/tax/receipt choices have no defaults.
type CallPacks struct {
	Mode                           string // "disabled" | "test" | "live"
	StripeCreditsWebhookSecret     string // secret; separate test pack endpoint secret
	StripeCreditsLiveWebhookSecret string // secret; separate live pack endpoint secret
	LivePriceCalls5                string // live Price ID for calls-5 (never public)
	LivePriceCalls10               string // live Price ID for calls-10 (never public)
	LivePriceCalls20               string // live Price ID for calls-20 (never public)
	TaxTreatment                   string // "inclusive" | "exclusive" required in live
	StripeTax                      string // "enabled" | "disabled" required in live
	InvoiceCreation                string // "enabled" | "disabled" required in live
	TaxDisplay                     string // owner/counsel-approved live tax display text
	ProductTaxCode                 string // approved Stripe product tax code for live tax
}

// LivePriceIDs returns the explicit offer -> live Price binding map. Missing values stay
// empty so validation and the live catalogue fail closed.
func (c CallPacks) LivePriceIDs() map[string]string {
	return map[string]string{
		"calls-5":  strings.TrimSpace(c.LivePriceCalls5),
		"calls-10": strings.TrimSpace(c.LivePriceCalls10),
		"calls-20": strings.TrimSpace(c.LivePriceCalls20),
	}
}

// Catalogue selects the server pack/market source. "shipping" is the default embedded
// seed. "payment_test" is the development-only payment-test overlay (test-mode checkout
// and a labelled test market). "live" is the production-only live binding overlay over
// the same seed. Neither is selectable per request.
type Catalogue struct {
	Mode string // "shipping" | "payment_test" | "live"
}

// Demo selects the dev-only mock customer-flow composition. Mode "off" is the default:
// the shipping product is composed. "mock" is development-only, requires the 6D
// payment_test catalogue and refuses real providers. It is never a production selector.
// The mode forces the mock call runner, scheduler, transcript and in-app notifications
// at composition; no second catalogue or real provider is selectable.
type Demo struct {
	Mode string // "off" | "mock"
}

// Calls configures the Stage 4A call-request scheduler. Enabled is the master feature
// switch and defaults false; missing legal/directory/market gates still fail closed.
type Calls struct {
	Enabled                       bool
	Tick                          time.Duration
	MaxConcurrent                 int
	MaxCandidates                 int
	MaxAttemptsPerCandidate       int
	MaxAttemptsPerRequest         int
	Lease                         time.Duration
	BusyBackoff                   time.Duration
	NoAnswerBackoff               time.Duration
	ErrorBackoff                  time.Duration
	MaxActivePerUser              int
	MaxActivePerPractice          int
	MaxAttemptsPerUser24h         int
	MaxAttemptsPerUserPractice24h int
	MaxAttemptsPerPractice24h     int
	WindowHorizonDays             int
	CreditRetry                   time.Duration
	LanguageProfilesJSON          string
}

// DefaultCallLanguageProfiles is the one certified profile extracted from the existing
// German behavior. No new language or provider is claimed.
const DefaultCallLanguageProfiles = `[{"call_language":"de","prompt_pack":"de","stt_language":"de-AT","tts_voice":""}]`

// Withdrawals configures the consumer withdrawal function. It is fail-closed: disabled
// (the default) means no route, no UI and no operator workflow. Enabling it requires an
// explicit approval file whose versions must match the published final legal documents;
// a configuration flag alone is never treated as legal approval. The approval file is
// read and validated by the composition root.
type Withdrawals struct {
	Enabled      bool
	ApprovalFile string // owner/counsel approval record; required when enabled
}

// Launch configures the Stage 7F temporary launch authorization. It is production-only
// and has no default: an empty file leaves the existing strict 7A production legal gate
// as the only production path. The file is strict JSON read by the composition root.
type Launch struct {
	AuthorizationFile string // version-pinned owner launch authorization; no default
}

// Transcript configures the Stage 4B owner transcript. Enabled defaults false and a
// positive reviewed Retention is required when enabled; there is no invented default.
type Transcript struct {
	Enabled   bool
	Retention time.Duration
}

// Translator configures the provider-gated real translator. Provider "off" is the
// default; a real provider also requires explicit health-data approval plus that
// provider's existing configuration and credential. The test fake is never selectable.
type Translator struct {
	Provider           string // "off" | "openai" | "deepseek"
	HealthDataApproved bool
	Timeout            time.Duration
	MaxAttempts        int
}

// Notifications configures the Stage 5A durable notification dispatcher/email worker.
// Enabled defaults false and requires a policy file (the only committed one is the
// provisional, unreviewed Stage 6F development fixture). Email provider "off" is the
// default; "log" is no-network and "resend" is the development transactional sender.
// A test-only fake sender is never config-selectable. Production additionally requires
// an explicit owner/counsel approval record, the versioned final policy and the Resend
// sender/feedback secret; a configuration flag alone opens nothing.
type Notifications struct {
	Enabled              bool
	PolicyFile           string // notification policy JSON; required when enabled
	ApprovalFile         string // owner/counsel approval record; required in production
	Tick                 time.Duration
	EmailProvider        string        // "off" | "log" | "resend"
	EmailFrom            string        // owner-supplied sender address; required for email
	EmailHashKey         string        // secret; required for bounce/suppression hashing
	ResendAPIKey         string        // secret; required when email_provider=resend
	ResendWebhookSecret  string        // secret; required for signed feedback in production
	CreditExpiryInterval time.Duration // 0 = off; positive wires ExpireDueAll
}

// Support configures the Stage 5A audited read path. Enabled defaults false and requires
// Firebase auth mode; staff allowlist/grant state is DB state created by the operator
// CLI. MaxGrantTTL is a hard grant ceiling, not a legal retention period.
type Support struct {
	Enabled     bool
	MaxGrantTTL time.Duration
	NoticeFile  string // explicitly versioned notice artifact; no built-in customer copy
}

// Retention configures the Stage 5B fail-closed retention/account-deletion workers and
// owner export. Enabled defaults false and requires an owner/counsel policy file; no
// period is built in. In production the export path and workers additionally require an
// explicit owner/counsel approval record matched to the final 7A legal versions; a
// configuration flag alone opens nothing.
type Retention struct {
	Enabled             bool
	PolicyFile          string
	ApprovalFile        string // owner/counsel approval record; required in production
	Tick                time.Duration
	Batch               int
	AccountDeletionTick time.Duration
}

// Metrics configures the separate loopback-only metrics listener. It defaults off and
// accepts loopback addresses only.
type Metrics struct {
	Enabled bool
	Addr    string
}

// Backup configures the owner/ops-supplied backup success marker read by the loopback
// readiness check and backup-age metric. MaxAge is an owner threshold with no default;
// it is required when a marker is configured. The config is optional, but a missing
// marker is reported as readiness not_configured (503) so green readiness asserts backup
// freshness.
type Backup struct {
	MarkerFile string
	MaxAge     time.Duration
}

// RateLimits configures the in-process HTTP rate-limit middleware. It defaults off so
// existing behavior/tests are unchanged. JSON holds per-class overrides. TrustedProxies
// is the explicit comma-separated IP/CIDR list whose X-Forwarded-For headers are
// trusted; empty trusts no proxy.
type RateLimits struct {
	Enabled        bool
	JSON           string
	TrustedProxies string
}

// Log configures structured logging.
type Log struct {
	Level  string // debug|info|warn|error
	Format string // text|json
}

var (
	telephonyProviders = []string{"twilio", "stub", "telnyx"}
	twilioModes        = []string{"voice-api", "sip-trunk"}
	aiProviders        = []string{"stub", "giggy"}
	ttsProviders       = []string{"stub", "giggy"}
	// dialogueProviders is deliberately separate from aiProviders: alternative dialogue
	// providers stay on the Dialogue port only.
	dialogueProviders          = []string{"stub", "openai", "deepseek"}
	giggyTTSModes              = []string{"fast", "streaming"}
	storageProviders           = []string{"local", "postgres"}
	authModes                  = []string{"off", "cookie", "firebase"}
	paymentProviders           = []string{"stub", "stripe"}
	notifyProviders            = []string{"off", "log", "webhook"}
	intakeAssistantProviders   = []string{"off", "openai", "deepseek"}
	callPackModes              = []string{"disabled", "test", "live"}
	catalogueModes             = []string{"shipping", "payment_test", "live"}
	demoModes                  = []string{"off", "mock"}
	notifyChannels             = []string{"email", "sms"}
	translatorProviders        = []string{"off", "openai", "deepseek"}
	notificationEmailProviders = []string{"off", "log", "resend"}
	logLevels                  = []string{"debug", "info", "warn", "error"}
	logFormats                 = []string{"text", "json"}
	publicAnalyticsProviders   = []string{"off", "ga4"}
	ga4MeasurementIDPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	environments               = []string{"development", "production"}
	authMethods                = []string{"password", "phone", "google", "apple"}

	accountSIDPattern = regexp.MustCompile(`^AC[0-9a-fA-F]{32}$`)
	e164Pattern       = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)
	cookieNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// Validate checks enum values and required fields. It does NOT check whether an
// adapter for a provider exists yet — app.New does that (so "twilio" passes here
// and fails with ErrNotImplemented in the composition root until C1).
//
// The first violation is returned, prefixed with "config: ".
func (c Config) Validate() error {
	environment := c.Environment
	if environment == "" {
		environment = "development"
	}
	if err := checkEnum("environment", environment, environments); err != nil {
		return err
	}
	if environment == "production" && c.Calls.Enabled && (!c.Transcript.Enabled || c.Transcript.Retention <= 0) {
		return fmt.Errorf("config: production calls require call transcript capture with a reviewed retention value")
	}
	if strings.TrimSpace(c.HTTP.Addr) == "" {
		return fmt.Errorf("config: http.addr is required")
	}
	if err := validatePublicURL(c.HTTP.PublicURL); err != nil {
		return err
	}
	if err := checkEnum("storage.provider", c.Storage.Provider, storageProviders); err != nil {
		return err
	}
	if strings.TrimSpace(c.Storage.Local.Dir) == "" {
		return fmt.Errorf("config: storage.local.dir is required")
	}
	if c.Storage.Provider == "postgres" && strings.TrimSpace(c.Storage.Postgres.DSN) == "" {
		return fmt.Errorf("config: postgres.dsn: required when storage.provider is postgres")
	}
	if err := checkEnum("log.level", c.Log.Level, logLevels); err != nil {
		return err
	}
	if err := checkEnum("log.format", c.Log.Format, logFormats); err != nil {
		return err
	}
	if err := checkEnum("telephony.provider", c.Telephony.Provider, telephonyProviders); err != nil {
		return err
	}
	if err := checkEnum("telephony.twilio.mode", c.Telephony.Twilio.Mode, twilioModes); err != nil {
		return err
	}
	if c.Telephony.Twilio.RingTimeoutSeconds != 0 &&
		(c.Telephony.Twilio.RingTimeoutSeconds < 5 || c.Telephony.Twilio.RingTimeoutSeconds > 600) {
		return fmt.Errorf("config: telephony.twilio.ring_timeout_seconds: must be 0 (Twilio default) or between 5 and 600")
	}
	if c.Telephony.Provider == "twilio" {
		if err := validateTwilio(c.Telephony.Twilio, c.HTTP.PublicURL); err != nil {
			return err
		}
	}
	if c.Telephony.Telnyx.RingTimeoutSeconds != 0 &&
		(c.Telephony.Telnyx.RingTimeoutSeconds < 5 || c.Telephony.Telnyx.RingTimeoutSeconds > 600) {
		return fmt.Errorf("config: telephony.telnyx.ring_timeout_seconds: must be 0 (Telnyx default) or between 5 and 600")
	}
	if c.Telephony.Provider == "telnyx" {
		if err := validateTelnyx(c.Telephony.Telnyx, c.HTTP.PublicURL); err != nil {
			return err
		}
	}
	if err := checkEnum("stt.provider", c.STT.Provider, aiProviders); err != nil {
		return err
	}
	if err := checkEnum("tts.provider", c.TTS.Provider, ttsProviders); err != nil {
		return err
	}
	if err := checkEnum("dialogue.provider", c.Dialogue.Provider, dialogueProviders); err != nil {
		return err
	}
	if err := c.validateOpenAI(); err != nil {
		return err
	}
	if err := c.validateDeepSeek(); err != nil {
		return err
	}
	if err := c.validateScheduler(); err != nil {
		return err
	}
	if c.API.IdempotencyTTL <= 0 {
		return fmt.Errorf("config: api.idempotency_ttl: must be positive")
	}
	if err := c.validateAuth(); err != nil {
		return err
	}
	if err := c.validatePayments(); err != nil {
		return err
	}
	if err := c.validateNotify(); err != nil {
		return err
	}
	if err := c.validatePublicSite(); err != nil {
		return err
	}
	if err := c.validateIntakeAssistant(); err != nil {
		return err
	}
	if c.CallCards.MaxCreditSpend < 1 {
		return fmt.Errorf("config: call_cards.max_credit_spend: must be at least 1")
	}
	if err := c.validateCallPacks(); err != nil {
		return err
	}
	if err := c.validateWithdrawals(); err != nil {
		return err
	}
	if err := c.validateLaunch(); err != nil {
		return err
	}
	if err := c.validateDemo(); err != nil {
		return err
	}
	if err := c.validateCatalogue(); err != nil {
		return err
	}
	if err := c.validateCalls(); err != nil {
		return err
	}
	if err := c.validateTranscript(); err != nil {
		return err
	}
	if err := c.validateNotifications(); err != nil {
		return err
	}
	if err := c.validateSupport(); err != nil {
		return err
	}
	if err := c.validateStage5B(); err != nil {
		return err
	}
	if err := c.ValidateMonitoring(); err != nil {
		return err
	}
	if err := c.ValidateProductionGates(); err != nil {
		return err
	}
	return c.validateGiggy()
}

// ValidateProductionGates enforces the Stage 7B production session and cookie
// prerequisites. Production sessions live in Postgres and secure cookies require an
// https public origin. It is separate from Validate so the composition root can call
// it when tests or embedding code build a Config without the environment loader.
func (c Config) ValidateProductionGates() error {
	if c.Environment != "production" {
		return nil
	}
	if c.Storage.Provider != "postgres" {
		return fmt.Errorf("config: production requires storage.provider=postgres (durable sessions)")
	}
	if strings.TrimSpace(c.Storage.Postgres.DSN) == "" {
		return fmt.Errorf("config: postgres.dsn: required when storage.provider is postgres")
	}
	if strings.TrimSpace(c.HTTP.PublicURL) == "" {
		return fmt.Errorf("config: production requires http.public_url with an https origin (secure cookies)")
	}
	if err := validatePublicURL(c.HTTP.PublicURL); err != nil {
		return err
	}
	return nil
}

// ValidateMonitoring enforces the Stage 7E monitoring/rate-limit configuration contract:
// the backup marker requires a positive owner threshold and the metrics listener; trusted
// proxies must parse; production rate limits require explicit proxy and per-class values.
// The values themselves (threshold, proxy addresses, limits) are owner/ops inputs.
func (c Config) ValidateMonitoring() error {
	if _, err := ratelimit.ParseTrustedProxies(c.RateLimits.TrustedProxies); err != nil {
		return fmt.Errorf("config: rate_limits.trusted_proxies: %w", err)
	}
	marker := strings.TrimSpace(c.Backup.MarkerFile)
	switch {
	case c.Backup.MaxAge < 0:
		return fmt.Errorf("config: backup.max_age: must be positive")
	case marker != "" && c.Backup.MaxAge <= 0:
		return fmt.Errorf("config: backup.max_age: required when backup.marker_file is set")
	case marker == "" && c.Backup.MaxAge > 0:
		return fmt.Errorf("config: backup.max_age requires backup.marker_file")
	case marker != "" && !c.Metrics.Enabled:
		return fmt.Errorf("config: backup.marker_file requires metrics.enabled")
	}
	if c.Environment == "production" && c.RateLimits.Enabled {
		overrides, err := ratelimit.ParseOverrides(c.RateLimits.JSON)
		if err != nil {
			return fmt.Errorf("config: rate_limits.json: %w", err)
		}
		if strings.TrimSpace(c.RateLimits.TrustedProxies) == "" {
			return fmt.Errorf("config: rate_limits.trusted_proxies: required for production rate limits behind the reverse proxy")
		}
		for _, class := range ratelimit.Classes() {
			if _, ok := overrides[class]; !ok {
				return fmt.Errorf("config: rate_limits.json: production requires an explicit limit for class %q", class)
			}
		}
	}
	return nil
}

// validateNotifications fails closed. Enabling requires the reviewed policy file and
// valid settings; the test-only fake sender is not an enum value. Email requires a
// sender address, hash key and the configured public origin for generic app links.
func (c Config) validateNotifications() error {
	if c.Notifications.Tick <= 0 {
		return fmt.Errorf("config: notifications.tick: must be positive")
	}
	if c.Notifications.CreditExpiryInterval < 0 {
		return fmt.Errorf("config: credit_expiry_interval: must be zero (off) or positive")
	}
	if err := checkEnum("notifications.email_provider", c.Notifications.EmailProvider, notificationEmailProviders); err != nil {
		return err
	}
	if c.Notifications.Enabled && strings.TrimSpace(c.Notifications.PolicyFile) == "" {
		return fmt.Errorf("config: notifications.policy_file: required when notifications are enabled")
	}
	if !c.Notifications.Enabled && strings.TrimSpace(c.Notifications.ApprovalFile) != "" {
		return fmt.Errorf("config: notifications.approval_file requires notifications.enabled")
	}
	if c.Environment == "production" && c.Notifications.Enabled && strings.TrimSpace(c.Notifications.ApprovalFile) == "" {
		return fmt.Errorf("config: notifications.approval_file: required when notifications are enabled in production")
	}
	if c.Environment == "production" && c.Notifications.Enabled && c.Notifications.EmailProvider != "resend" {
		return fmt.Errorf("config: notifications.email_provider: production requires resend")
	}
	email := c.Notifications.EmailProvider != "" && c.Notifications.EmailProvider != "off"
	if email {
		if !c.Notifications.Enabled {
			return fmt.Errorf("config: notifications.email_provider requires notifications.enabled")
		}
		if !validEmailFrom(c.Notifications.EmailFrom) {
			return fmt.Errorf("config: notifications.email_from: required and must be a valid address when email is enabled")
		}
		if strings.TrimSpace(c.Notifications.EmailHashKey) == "" {
			return fmt.Errorf("config: notifications.email_hash_key: required when email is enabled")
		}
		if strings.TrimSpace(c.PublicSite.Origin) == "" {
			return fmt.Errorf("config: public_site.origin: required for generic app links when email is enabled")
		}
		if c.Notifications.EmailProvider == "resend" {
			key := strings.TrimSpace(c.Notifications.ResendAPIKey)
			if key == "" {
				return fmt.Errorf("config: notifications.resend_api_key: required when notifications.email_provider=resend")
			}
			if strings.IndexFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
				return fmt.Errorf("config: notifications.resend_api_key: must not contain whitespace or control characters")
			}
		}
	}
	webhookSecret := strings.TrimSpace(c.Notifications.ResendWebhookSecret)
	if webhookSecret != "" {
		if c.Notifications.EmailProvider != "resend" {
			return fmt.Errorf("config: notifications.resend_webhook_secret requires notifications.email_provider=resend")
		}
		if strings.IndexFunc(webhookSecret, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
			return fmt.Errorf("config: notifications.resend_webhook_secret: must not contain whitespace or control characters")
		}
	}
	if c.Environment == "production" && c.Notifications.Enabled && c.Notifications.EmailProvider == "resend" &&
		webhookSecret == "" {
		return fmt.Errorf("config: notifications.resend_webhook_secret: required when notifications are enabled in production")
	}
	return nil
}

// validEmailFrom accepts a bare address or an RFC 5322 display-name form such as
// "Insteadly <contact@insteadly.org>". The configured value is passed to the provider
// verbatim, so line breaks and other control characters are rejected explicitly.
func validEmailFrom(value string) bool {
	if value == "" || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return false
	}
	addr, err := mail.ParseAddress(value)
	if err != nil || addr.Address == "" || !strings.Contains(addr.Address, "@") ||
		strings.ContainsAny(addr.Address, " \t\r\n") {
		return false
	}
	if value == addr.Address {
		return true
	}
	return strings.HasSuffix(value, "<"+addr.Address+">") &&
		strings.TrimSpace(strings.TrimSuffix(value, "<"+addr.Address+">")) != ""
}

// validateSupport fails closed: support requires the existing Firebase session mode and
// a bounded positive grant TTL ceiling.
func (c Config) validateSupport() error {
	// The grant TTL ceiling is a hard cap regardless of enablement: the support CLI
	// reads this value even when the HTTP support path is disabled.
	if c.Support.MaxGrantTTL <= 0 || c.Support.MaxGrantTTL > 24*time.Hour {
		return fmt.Errorf("config: support.max_grant_ttl: must be positive and at most 24h")
	}
	if c.Environment == "production" && c.Support.Enabled {
		return fmt.Errorf("config: support is refused in production (production staff/credentials remain an owner gate)")
	}
	if c.Support.Enabled && c.Auth.Mode != "firebase" {
		return fmt.Errorf("config: support.enabled requires auth.mode=firebase")
	}
	return nil
}

// validateStage5B fails closed. Retention/deletion require the reviewed policy file
// and explicit enablement; metrics is loopback-only; rate-limit overrides must name
// known classes. Production export/retention/deletion additionally require an explicit
// approval record; the composition root matches it to the final legal versions.
func (c Config) validateStage5B() error {
	if strings.TrimSpace(c.Retention.ApprovalFile) != "" && strings.TrimSpace(c.Retention.PolicyFile) == "" {
		return fmt.Errorf("config: retention.approval_file requires retention.policy_file")
	}
	if c.Environment == "production" && (c.Retention.Enabled || strings.TrimSpace(c.Retention.PolicyFile) != "") &&
		strings.TrimSpace(c.Retention.ApprovalFile) == "" {
		return fmt.Errorf("config: retention.approval_file: required for production retention/export")
	}
	if c.Retention.Enabled {
		if strings.TrimSpace(c.Retention.PolicyFile) == "" {
			return fmt.Errorf("config: retention.policy_file: required when retention is enabled")
		}
		if c.Retention.Tick <= 0 {
			return fmt.Errorf("config: retention.tick: must be positive")
		}
		if c.Retention.AccountDeletionTick <= 0 {
			return fmt.Errorf("config: retention.account_deletion_tick: must be positive")
		}
		if c.Retention.Batch <= 0 || c.Retention.Batch > 1000 {
			return fmt.Errorf("config: retention.batch: must be between 1 and 1000")
		}
	}
	if c.Metrics.Enabled {
		if strings.TrimSpace(c.Metrics.Addr) == "" {
			return fmt.Errorf("config: metrics.addr: required when metrics is enabled")
		}
	}
	if strings.TrimSpace(c.Metrics.Addr) != "" {
		if err := validateLoopbackAddr(c.Metrics.Addr); err != nil {
			return fmt.Errorf("config: metrics.addr: %w", err)
		}
	}
	if _, err := ratelimit.ParseOverrides(c.RateLimits.JSON); err != nil {
		return fmt.Errorf("config: rate_limits.json: %w", err)
	}
	return nil
}

func validateLoopbackAddr(addr string) error {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return fmt.Errorf("must be host:port")
	}
	if port == "" {
		return fmt.Errorf("port is required")
	}
	if host == "localhost" {
		return nil
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("must be a loopback address")
	}
	return nil
}

// validateTelnyx checks the fields the Call Control adapter cannot run without. It never
// includes a secret value in its errors.
func validateTelnyx(t Telnyx, publicURL string) error {
	if publicURL == "" {
		return fmt.Errorf("config: http.public_url is required when telephony.provider is telnyx (call-control webhooks)")
	}
	if strings.TrimSpace(t.APIKey) == "" {
		return fmt.Errorf("config: telnyx.api_key: required when telephony.provider is telnyx")
	}
	if strings.TrimSpace(t.ConnectionID) == "" {
		return fmt.Errorf("config: telnyx.connection_id: required when telephony.provider is telnyx")
	}
	if !e164Pattern.MatchString(t.FromNumber) {
		return fmt.Errorf("config: telephony.telnyx.from_number: must be E.164 like +15551234567")
	}
	return nil
}

// validateOpenAI checks the alternative Dialogue provider selection. The base URL and
// model are validated unconditionally (an explicit bad setting fails even while the
// provider is stub); only the API key is conditional on the provider being selected.
func (c Config) validateOpenAI() error {
	if err := validateOpenAIBaseURL(c.OpenAI.BaseURL); err != nil {
		return err
	}
	if err := checkNonEmptyTrim("openai.dialogue_model", c.OpenAI.DialogueModel); err != nil {
		return err
	}
	if c.Dialogue.Provider == "openai" && strings.TrimSpace(c.OpenAI.APIKey) == "" {
		return fmt.Errorf("config: openai.api_key: required when dialogue.provider is openai")
	}
	return nil
}

// validateOpenAIBaseURL accepts only an absolute https URL with no query, credentials,
// or fragment. Unlike the DeepSeek origin, a path is allowed because the OpenAI API base
// itself ends in /v1 (`POST {base}/chat/completions`); loopback http is permitted by the
// adapter for tests, never here, so a real key never travels over plaintext.
func validateOpenAIBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("config: openai.base_url: invalid URL: %w", err)
	}
	if u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("config: openai.base_url: must be an https URL like https://api.openai.com/v1")
	}
	return nil
}

// validateDeepSeek checks the alternative Dialogue provider selection. The base URL and
// model are validated unconditionally (an explicit bad setting fails even while the
// provider is stub); only the API key is conditional on the provider being selected.
func (c Config) validateDeepSeek() error {
	if err := validateDeepSeekBaseURL(c.DeepSeek.BaseURL); err != nil {
		return err
	}
	if err := checkNonEmptyTrim("deepseek.dialogue_model", c.DeepSeek.DialogueModel); err != nil {
		return err
	}
	if c.Dialogue.Provider == "deepseek" && strings.TrimSpace(c.DeepSeek.APIKey) == "" {
		return fmt.Errorf("config: deepseek.api_key: required when dialogue.provider is deepseek")
	}
	return nil
}

// validateDeepSeekBaseURL accepts only an absolute https origin with no path, query,
// credentials, or fragment. It is never empty (defaults supply it); trailing slashes are
// trimmed by load.
func validateDeepSeekBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("config: deepseek.base_url: invalid URL: %w", err)
	}
	if u.Scheme != "https" || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("config: deepseek.base_url: must be an https origin like https://api.deepseek.com")
	}
	return nil
}

// validateNotify checks the notification adapter selection. The channel is validated
// unconditionally; the webhook URL is required only for the webhook adapter.
func (c Config) validateNotify() error {
	if err := checkEnum("notify.provider", c.Notify.Provider, notifyProviders); err != nil {
		return err
	}
	if err := checkEnum("notify.webhook.channel", c.Notify.Webhook.Channel, notifyChannels); err != nil {
		return err
	}
	if c.Notify.Provider == "webhook" && strings.TrimSpace(c.Notify.Webhook.URL) == "" {
		return fmt.Errorf("config: notify.webhook.url: required when notify.provider is webhook")
	}
	return nil
}

// validateIntakeAssistant enforces the D6 gate: a selected provider requires explicit
// health-data approval and that existing provider's configured credentials. The provider
// "off" default never constructs an adapter.
func (c Config) validateIntakeAssistant() error {
	if err := checkEnum("intake_assistant.provider", c.IntakeAssistant.Provider, intakeAssistantProviders); err != nil {
		return err
	}
	if c.IntakeAssistant.RateLimitPerHour <= 0 {
		return fmt.Errorf("config: intake_assistant.rate_limit_per_hour: must be positive")
	}
	if c.IntakeAssistant.MaxConcurrent <= 0 {
		return fmt.Errorf("config: intake_assistant.max_concurrent: must be positive")
	}
	if c.IntakeAssistant.Timeout <= 0 {
		return fmt.Errorf("config: intake_assistant.timeout: must be positive")
	}
	switch c.IntakeAssistant.Provider {
	case "off", "":
		return nil
	case "openai":
		if !c.IntakeAssistant.HealthDataApproved {
			return fmt.Errorf("config: intake_assistant.health_data_approved: required when intake_assistant.provider is openai")
		}
		if strings.TrimSpace(c.OpenAI.APIKey) == "" {
			return fmt.Errorf("config: openai.api_key: required when intake_assistant.provider is openai")
		}
	case "deepseek":
		if !c.IntakeAssistant.HealthDataApproved {
			return fmt.Errorf("config: intake_assistant.health_data_approved: required when intake_assistant.provider is deepseek")
		}
		if strings.TrimSpace(c.DeepSeek.APIKey) == "" {
			return fmt.Errorf("config: deepseek.api_key: required when intake_assistant.provider is deepseek")
		}
	}
	return nil
}

// validateAuth checks the cookie-auth surface. It rejects a TTL or bcrypt cost that would
// create unusable sessions or hashes.
func (c Config) validateAuth() error {
	if c.Auth.SessionTTL <= 0 {
		return fmt.Errorf("config: auth.session_ttl: must be positive")
	}
	if !cookieNamePattern.MatchString(c.Auth.CookieName) {
		return fmt.Errorf("config: auth.cookie_name: must be 1-64 letters, digits, underscores, or hyphens")
	}
	if c.Auth.BcryptCost < 4 || c.Auth.BcryptCost > 31 {
		return fmt.Errorf("config: auth.bcrypt_cost: must be between 4 and 31")
	}
	mode := c.Auth.Mode
	if mode == "" {
		mode = "off"
	}
	if err := checkEnum("auth.mode", mode, authModes); err != nil {
		return err
	}
	environment := c.Environment
	if environment == "" {
		environment = "development"
	}
	if environment == "production" && mode != "firebase" {
		return fmt.Errorf("config: production requires auth.mode=firebase")
	}
	seen := make(map[string]struct{}, len(c.Auth.Methods))
	for _, method := range c.Auth.Methods {
		if err := checkEnum("auth.methods", method, authMethods); err != nil {
			return err
		}
		if _, dup := seen[method]; dup {
			return fmt.Errorf("config: auth.methods: duplicate value %q", method)
		}
		seen[method] = struct{}{}
	}
	if mode == "firebase" {
		if len(c.Auth.Methods) == 0 {
			return fmt.Errorf("config: auth.methods: at least one method is required in firebase mode")
		}
		if strings.TrimSpace(c.Firebase.ProjectID) == "" {
			return fmt.Errorf("config: firebase.project_id: required in firebase mode")
		}
		if strings.TrimSpace(c.Firebase.APIKey) == "" {
			return fmt.Errorf("config: firebase.api_key: required in firebase mode")
		}
		if strings.TrimSpace(c.Firebase.AuthDomain) == "" {
			return fmt.Errorf("config: firebase.auth_domain: required in firebase mode")
		}
		if strings.TrimSpace(c.Firebase.AppID) == "" {
			return fmt.Errorf("config: firebase.app_id: required in firebase mode")
		}
		if environment == "production" && strings.TrimSpace(c.Firebase.EmulatorHost) != "" {
			return fmt.Errorf("config: firebase.emulator_host: refused in production")
		}
	}
	return nil
}

// validatePayments checks the payments adapter selection. Stripe mode requires all three
// settings and a public origin, because Checkout needs absolute success/cancel URLs.
func (c Config) validatePayments() error {
	if err := checkEnum("payments.provider", c.Payments.Provider, paymentProviders); err != nil {
		return err
	}
	if c.Payments.Provider != "stripe" {
		return nil
	}
	if strings.TrimSpace(c.Payments.Stripe.SecretKey) == "" {
		return fmt.Errorf("config: stripe.secret_key: required when payments.provider is stripe")
	}
	if strings.TrimSpace(c.Payments.Stripe.WebhookSecret) == "" {
		return fmt.Errorf("config: stripe.webhook_secret: required when payments.provider is stripe")
	}
	if strings.TrimSpace(c.Payments.Stripe.PriceID) == "" {
		return fmt.Errorf("config: stripe.price_id: required when payments.provider is stripe")
	}
	if c.HTTP.PublicURL == "" {
		return fmt.Errorf("config: http.public_url is required when payments.provider is stripe (checkout redirect URLs)")
	}
	return nil
}

// embeddedTestPriceIDs are the three shipping-seed Stripe test Price IDs. Live bindings
// must never reuse them; the live catalogue adapter also rejects them from the seed.
var embeddedTestPriceIDs = map[string]bool{
	"price_1UoBN4V05U9fZyxlPgkSbUXB": true,
	"price_1UoBN6V05U9fZyxlahfyz52y": true,
	"price_1UoBN7V05U9fZyxlGq8tWRhR": true,
}

// validateCallPacks enforces the explicit pack mode. Test is development-only and live is
// production-only; each requires its own scope of key, webhook secret, catalogue and
// owner inputs. Disabled never activates checkout.
func (c Config) validateCallPacks() error {
	if err := checkEnum("call_packs.mode", c.CallPacks.Mode, callPackModes); err != nil {
		return err
	}
	environment := c.Environment
	if environment == "" {
		environment = "development"
	}
	switch c.CallPacks.Mode {
	case "disabled":
		if c.hasLiveOnlyPackInputs() {
			return fmt.Errorf("config: call_packs.mode=disabled refuses live-only pack settings")
		}
		return nil
	case "test":
		return c.validateTestCallPacks(environment)
	case "live":
		return c.validateLiveCallPacks(environment)
	default:
		return nil
	}
}

func (c Config) validateTestCallPacks(environment string) error {
	if environment == "production" {
		return fmt.Errorf("config: call_packs.mode=test is refused in production")
	}
	if strings.HasPrefix(strings.TrimSpace(c.Payments.Stripe.SecretKey), "sk_live_") ||
		strings.HasPrefix(strings.TrimSpace(c.Payments.Stripe.SecretKey), "rk_live_") ||
		strings.HasPrefix(strings.TrimSpace(c.Payments.Stripe.SecretKey), "rk_test_") {
		return fmt.Errorf("config: call_packs.mode=test requires a test-mode stripe.secret_key with prefix sk_test_")
	}
	if !strings.HasPrefix(strings.TrimSpace(c.Payments.Stripe.SecretKey), "sk_test_") {
		return fmt.Errorf("config: call_packs.mode=test requires a test-mode stripe.secret_key with prefix sk_test_")
	}
	if strings.TrimSpace(c.CallPacks.StripeCreditsWebhookSecret) == "" {
		return fmt.Errorf("config: call_packs mode test requires stripe.credits_webhook_secret")
	}
	if strings.TrimSpace(c.HTTP.PublicURL) == "" {
		return fmt.Errorf("config: call_packs mode test requires http.public_url for checkout redirect URLs")
	}
	if c.hasLiveOnlyPackInputs() {
		return fmt.Errorf("config: call_packs.mode=test refuses live-only pack settings")
	}
	return nil
}

func (c Config) validateLiveCallPacks(environment string) error {
	if environment != "production" {
		return fmt.Errorf("config: call_packs.mode=live is allowed only in production")
	}
	if !isLiveStripeKey(c.Payments.Stripe.SecretKey) {
		return fmt.Errorf("config: call_packs.mode=live requires a live-mode stripe.secret_key with prefix sk_live_ or rk_live_")
	}
	if strings.TrimSpace(c.CallPacks.StripeCreditsLiveWebhookSecret) == "" {
		return fmt.Errorf("config: call_packs mode live requires stripe.credits_live_webhook_secret")
	}
	if strings.TrimSpace(c.CallPacks.StripeCreditsLiveWebhookSecret) == strings.TrimSpace(c.CallPacks.StripeCreditsWebhookSecret) {
		return fmt.Errorf("config: call_packs mode live requires a separate live pack webhook secret")
	}
	if err := validateLivePublicURL(c.HTTP.PublicURL); err != nil {
		return err
	}
	if strings.TrimSpace(c.Catalogue.Mode) != "live" {
		return fmt.Errorf("config: call_packs.mode=live requires catalogue.mode=live")
	}
	prices := c.CallPacks.LivePriceIDs()
	seen := make(map[string]string, len(prices))
	for _, offerID := range []string{"calls-5", "calls-10", "calls-20"} {
		priceID := prices[offerID]
		if priceID == "" {
			return fmt.Errorf("config: call_packs mode live requires a live Price ID for %s", offerID)
		}
		if !strings.HasPrefix(priceID, "price_") || strings.TrimSpace(priceID) != priceID || strings.ContainsAny(priceID, " \t\r\n") {
			return fmt.Errorf("config: call_packs live Price ID for %s must start with price_", offerID)
		}
		if embeddedTestPriceIDs[priceID] {
			return fmt.Errorf("config: call_packs live Price ID for %s must not reuse an embedded test Price ID", offerID)
		}
		if other, dup := seen[priceID]; dup {
			return fmt.Errorf("config: call_packs live Price IDs for %s and %s must be distinct", other, offerID)
		}
		seen[priceID] = offerID
	}
	if c.CallPacks.TaxTreatment != "inclusive" && c.CallPacks.TaxTreatment != "exclusive" {
		return fmt.Errorf("config: call_packs mode live requires explicit tax_treatment inclusive or exclusive")
	}
	if c.CallPacks.StripeTax != "enabled" && c.CallPacks.StripeTax != "disabled" {
		return fmt.Errorf("config: call_packs mode live requires stripe_tax enabled or disabled")
	}
	if c.CallPacks.InvoiceCreation != "enabled" && c.CallPacks.InvoiceCreation != "disabled" {
		return fmt.Errorf("config: call_packs mode live requires invoice_creation enabled or disabled")
	}
	if c.CallPacks.StripeTax == "enabled" && strings.TrimSpace(c.CallPacks.ProductTaxCode) == "" {
		return fmt.Errorf("config: call_packs mode live with stripe_tax enabled requires an approved product_tax_code")
	}
	if strings.TrimSpace(c.CallPacks.TaxDisplay) == "" {
		return fmt.Errorf("config: call_packs mode live requires an approved tax_display")
	}
	return nil
}

// validateWithdrawals keeps the legal gate closed unless explicitly enabled with an
// approval record. Live checkout additionally requires the withdrawal gate to be enabled
// so a live key/Price configuration alone cannot expose live checkout while counsel's
// digital-withdrawal decision is unresolved.
func (c Config) validateWithdrawals() error {
	if c.Withdrawals.Enabled {
		if strings.TrimSpace(c.Withdrawals.ApprovalFile) == "" {
			return fmt.Errorf("config: withdrawals.approval_file: required when withdrawals are enabled")
		}
	} else if strings.TrimSpace(c.Withdrawals.ApprovalFile) != "" {
		return fmt.Errorf("config: withdrawals.approval_file requires withdrawals.enabled")
	}
	if c.CallPacks.Mode == "live" && !c.Withdrawals.Enabled && strings.TrimSpace(c.Launch.AuthorizationFile) == "" {
		return fmt.Errorf("config: call_packs.mode=live requires withdrawals.enabled or launch.authorization_file (a withdrawal gate must be authorized)")
	}
	return nil
}

// validateLaunch keeps the temporary authorization production-only. The file itself is
// read and matched by the composition root; configuration alone never opens the gate.
func (c Config) validateLaunch() error {
	if strings.TrimSpace(c.Launch.AuthorizationFile) == "" {
		return nil
	}
	if c.Environment != "production" {
		return fmt.Errorf("config: launch.authorization_file is production-only")
	}
	return nil
}

func (c Config) hasLiveOnlyPackInputs() bool {
	return strings.TrimSpace(c.CallPacks.StripeCreditsLiveWebhookSecret) != "" ||
		strings.TrimSpace(c.CallPacks.LivePriceCalls5) != "" ||
		strings.TrimSpace(c.CallPacks.LivePriceCalls10) != "" ||
		strings.TrimSpace(c.CallPacks.LivePriceCalls20) != "" ||
		strings.TrimSpace(c.CallPacks.TaxTreatment) != "" ||
		strings.TrimSpace(c.CallPacks.StripeTax) != "" ||
		strings.TrimSpace(c.CallPacks.InvoiceCreation) != "" ||
		strings.TrimSpace(c.CallPacks.TaxDisplay) != "" ||
		strings.TrimSpace(c.CallPacks.ProductTaxCode) != ""
}

// isLiveStripeKey accepts a live-scoped secret or restricted key. Restricted keys let the
// application run with least privilege; a test-scoped key is never a live key. The key
// prefix selects nothing by itself: the explicit mode and the adapter's livemode checks
// still decide, and test mode continues to require sk_test_.
func isLiveStripeKey(key string) bool {
	key = strings.TrimSpace(key)
	return strings.HasPrefix(key, "sk_live_") || strings.HasPrefix(key, "rk_live_")
}

func validateLivePublicURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return fmt.Errorf("config: call_packs mode live requires an https http.public_url")
	}
	if err := validatePublicURL(raw); err != nil {
		return err
	}
	return nil
}

// validateDemo enforces the dev-only mock customer-flow boundary. The mode is a single
// selector: it requires 6D's payment_test catalogue (no second catalogue exists), refuses
// production and refuses every real provider so a misplaced credential cannot produce
// real egress while the UI promises mock data. Calls are forced by the composition, not
// refused here; the mock runner is the only call path in the mode. Non-mock configs are
// unchanged.
func (c Config) validateDemo() error {
	mode := strings.TrimSpace(c.Demo.Mode)
	if mode == "" {
		mode = "off"
	}
	if err := checkEnum("demo.mode", mode, demoModes); err != nil {
		return err
	}
	if mode != "mock" {
		return nil
	}
	environment := c.Environment
	if environment == "" {
		environment = "development"
	}
	if environment == "production" {
		return fmt.Errorf("config: demo.mode=mock is refused in production")
	}
	if strings.TrimSpace(c.Catalogue.Mode) != "payment_test" {
		return fmt.Errorf("config: demo.mode=mock requires catalogue.mode=payment_test (Stage 6D payment-test catalogue)")
	}
	if c.Telephony.Provider != "stub" {
		return fmt.Errorf("config: demo.mode=mock refuses a real telephony provider %q (use stub)", c.Telephony.Provider)
	}
	if c.STT.Provider != "stub" {
		return fmt.Errorf("config: demo.mode=mock refuses a real STT provider %q (use stub)", c.STT.Provider)
	}
	if c.TTS.Provider != "stub" {
		return fmt.Errorf("config: demo.mode=mock refuses a real TTS provider %q (use stub)", c.TTS.Provider)
	}
	if c.Dialogue.Provider != "stub" {
		return fmt.Errorf("config: demo.mode=mock refuses a real dialogue provider %q (use stub)", c.Dialogue.Provider)
	}
	if c.Translator.Provider != "" && c.Translator.Provider != "off" {
		return fmt.Errorf("config: demo.mode=mock refuses the real translator provider %q", c.Translator.Provider)
	}
	if c.IntakeAssistant.Provider != "" && c.IntakeAssistant.Provider != "off" {
		return fmt.Errorf("config: demo.mode=mock refuses the external intake provider %q (the deterministic demo assistant is used)", c.IntakeAssistant.Provider)
	}
	return nil
}

// validateCatalogue enforces the catalogue-mode boundaries. The default shipping source
// is always valid; payment_test requires development and test pack mode; live requires
// production and live pack mode. Neither overlay is selectable per request.
func (c Config) validateCatalogue() error {
	mode := strings.TrimSpace(c.Catalogue.Mode)
	if mode == "" {
		mode = "shipping"
	}
	if err := checkEnum("catalogue.mode", mode, catalogueModes); err != nil {
		return err
	}
	environment := c.Environment
	if environment == "" {
		environment = "development"
	}
	switch mode {
	case "shipping":
		return nil
	case "payment_test":
		if environment == "production" {
			return fmt.Errorf("config: catalogue.mode=payment_test is refused in production")
		}
		if c.CallPacks.Mode != "test" {
			return fmt.Errorf("config: catalogue.mode=payment_test requires call_packs.mode=test")
		}
		if !strings.HasPrefix(strings.TrimSpace(c.Payments.Stripe.SecretKey), "sk_test_") {
			return fmt.Errorf("config: catalogue.mode=payment_test requires a test-mode stripe.secret_key with prefix sk_test_")
		}
		if strings.TrimSpace(c.CallPacks.StripeCreditsWebhookSecret) == "" {
			return fmt.Errorf("config: catalogue.mode=payment_test requires stripe.credits_webhook_secret")
		}
		if strings.TrimSpace(c.HTTP.PublicURL) == "" {
			return fmt.Errorf("config: catalogue.mode=payment_test requires http.public_url")
		}
		if c.Calls.Enabled && strings.TrimSpace(c.Demo.Mode) != "mock" {
			return fmt.Errorf("config: catalogue.mode=payment_test is refused while calls are enabled")
		}
		return nil
	case "live":
		if environment != "production" {
			return fmt.Errorf("config: catalogue.mode=live is allowed only in production")
		}
		if c.CallPacks.Mode != "live" {
			return fmt.Errorf("config: catalogue.mode=live requires call_packs.mode=live")
		}
		if !isLiveStripeKey(c.Payments.Stripe.SecretKey) {
			return fmt.Errorf("config: catalogue.mode=live requires a live-mode stripe.secret_key with prefix sk_live_ or rk_live_")
		}
		if strings.TrimSpace(c.CallPacks.StripeCreditsLiveWebhookSecret) == "" {
			return fmt.Errorf("config: catalogue.mode=live requires stripe.credits_live_webhook_secret")
		}
		if err := validateLivePublicURL(c.HTTP.PublicURL); err != nil {
			return err
		}
		return nil
	default:
		return nil
	}
}

// validatePublicSite checks the public-site origin and analytics selection. An empty
// provider is treated as "off" so a hand-built zero Config remains valid.
func (c Config) validatePublicSite() error {
	p := c.PublicSite
	if err := validateSiteOrigin(p.Origin); err != nil {
		return err
	}
	provider := p.AnalyticsProvider
	if provider == "" {
		provider = "off"
	}
	if err := checkEnum("public_site.analytics_provider", provider, publicAnalyticsProviders); err != nil {
		return err
	}
	if provider == "ga4" {
		id := strings.TrimSpace(p.GA4MeasurementID)
		if id == "" {
			return fmt.Errorf("config: public_site.ga4_measurement_id: required when public_site.analytics_provider is ga4")
		}
		if !ga4MeasurementIDPattern.MatchString(id) {
			return fmt.Errorf("config: public_site.ga4_measurement_id: must be a public measurement id (letters, digits, _ or -)")
		}
	}
	return nil
}

// validateSiteOrigin accepts empty (fail-closed noindex) or an absolute origin without
// path/query/fragment/credentials. https is required except loopback http for local tests.
func validateSiteOrigin(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("config: public_site.origin: invalid URL: %w", err)
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || u.Host == "" {
		return fmt.Errorf("config: public_site.origin: must be an origin without path, query, fragment or credentials")
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("config: public_site.origin: host is required")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if host == "localhost" {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("config: public_site.origin: http is allowed only for loopback hosts; use https")
	default:
		return fmt.Errorf("config: public_site.origin: must be an https origin like https://example.org")
	}
}

// validateCalls checks the Stage 4A scheduler knobs and the certified call-language
// profile JSON. Unknown prompt packs are a startup error; no new provider/language is
// introduced here.
func (c Config) validateCalls() error {
	for _, d := range []struct {
		name  string
		value time.Duration
	}{
		{"calls.tick", c.Calls.Tick},
		{"calls.lease", c.Calls.Lease},
		{"calls.busy_backoff", c.Calls.BusyBackoff},
		{"calls.no_answer_backoff", c.Calls.NoAnswerBackoff},
		{"calls.error_backoff", c.Calls.ErrorBackoff},
		{"calls.credit_retry", c.Calls.CreditRetry},
	} {
		if d.value <= 0 {
			return fmt.Errorf("config: %s: must be positive", d.name)
		}
	}
	for _, n := range []struct {
		name  string
		value int
	}{
		{"calls.max_concurrent", c.Calls.MaxConcurrent},
		{"calls.max_candidates", c.Calls.MaxCandidates},
		{"calls.max_attempts_per_candidate", c.Calls.MaxAttemptsPerCandidate},
		{"calls.max_attempts_per_request", c.Calls.MaxAttemptsPerRequest},
		{"calls.max_active_per_user", c.Calls.MaxActivePerUser},
		{"calls.max_active_per_practice", c.Calls.MaxActivePerPractice},
		{"calls.max_attempts_per_user_24h", c.Calls.MaxAttemptsPerUser24h},
		{"calls.max_attempts_per_user_practice_24h", c.Calls.MaxAttemptsPerUserPractice24h},
		{"calls.max_attempts_per_practice_24h", c.Calls.MaxAttemptsPerPractice24h},
		{"calls.window_horizon_days", c.Calls.WindowHorizonDays},
	} {
		if n.value < 1 {
			return fmt.Errorf("config: %s: must be at least 1", n.name)
		}
	}
	var profiles []struct {
		CallLanguage string `json:"call_language"`
		PromptPack   string `json:"prompt_pack"`
		STTLanguage  string `json:"stt_language"`
		TTSVoice     string `json:"tts_voice"`
	}
	if err := json.Unmarshal([]byte(c.Calls.LanguageProfilesJSON), &profiles); err != nil {
		return fmt.Errorf("config: call_language_profiles: invalid JSON: %w", err)
	}
	if len(profiles) == 0 {
		return fmt.Errorf("config: call_language_profiles: at least one certified profile is required")
	}
	seen := map[string]bool{}
	for i, p := range profiles {
		lang := strings.ToLower(strings.TrimSpace(p.CallLanguage))
		if lang == "" || strings.TrimSpace(p.PromptPack) != "de" || strings.TrimSpace(p.STTLanguage) == "" {
			return fmt.Errorf("config: call_language_profiles[%d]: unsupported or incomplete profile", i)
		}
		if strings.TrimSpace(p.TTSVoice) != "" && strings.ContainsAny(p.TTSVoice, " \t\r\n") {
			return fmt.Errorf("config: call_language_profiles[%d].tts_voice: invalid", i)
		}
		if seen[lang] {
			return fmt.Errorf("config: call_language_profiles[%d]: duplicate call language", i)
		}
		seen[lang] = true
	}
	return nil
}

// validateScheduler rejects zero/negative timing knobs and malformed opening windows.
// It is unconditional: a disabled scheduler still holds values that a future start would
// trust, and the defaults keep a no-env boot valid.
// validateTranscript requires a positive reviewed retention value when capture is
// enabled and gates a real translator behind explicit health-data approval plus the
// existing provider configuration. The fake is never selectable here.
func (c Config) validateTranscript() error {
	if c.Transcript.Retention < 0 {
		return fmt.Errorf("config: transcript.retention: must not be negative")
	}
	if c.Transcript.Enabled && c.Transcript.Retention <= 0 {
		return fmt.Errorf("config: transcript.retention: required when transcript.enabled is true")
	}
	if err := checkEnum("translator.provider", c.Translator.Provider, translatorProviders); err != nil {
		return err
	}
	if c.Translator.Timeout <= 0 {
		return fmt.Errorf("config: translator.timeout: must be positive")
	}
	if c.Translator.MaxAttempts < 1 {
		return fmt.Errorf("config: translator.max_attempts: must be at least 1")
	}
	switch c.Translator.Provider {
	case "off", "":
		return nil
	case "openai":
		if !c.Translator.HealthDataApproved {
			return fmt.Errorf("config: translator.health_data_approved: required when translator.provider is openai")
		}
		if strings.TrimSpace(c.OpenAI.APIKey) == "" {
			return fmt.Errorf("config: openai.api_key: required when translator.provider is openai")
		}
	case "deepseek":
		if !c.Translator.HealthDataApproved {
			return fmt.Errorf("config: translator.health_data_approved: required when translator.provider is deepseek")
		}
		if strings.TrimSpace(c.DeepSeek.APIKey) == "" {
			return fmt.Errorf("config: deepseek.api_key: required when translator.provider is deepseek")
		}
	}
	return nil
}

func (c Config) validateScheduler() error {
	s := c.Scheduler
	for _, d := range []struct {
		name  string
		value time.Duration
	}{
		{"scheduler.tick", s.Tick},
		{"scheduler.lease", s.Lease},
		{"scheduler.busy_backoff", s.BusyBackoff},
		{"scheduler.no_answer_backoff", s.NoAnswerBackoff},
		{"scheduler.error_backoff", s.ErrorBackoff},
	} {
		if d.value <= 0 {
			return fmt.Errorf("config: %s: must be positive", d.name)
		}
	}
	if s.MaxAttempts < 1 {
		return fmt.Errorf("config: scheduler.max_attempts: must be at least 1")
	}
	if s.MaxConcurrent < 1 {
		return fmt.Errorf("config: scheduler.max_concurrent: must be at least 1")
	}
	if err := validateWindowsJSON(s.WindowsJSON); err != nil {
		return err
	}
	return nil
}

type windowSetting struct {
	Dow   string `json:"dow"`
	Start string `json:"start"`
	End   string `json:"end"`
}

var weekdayNames = map[string]time.Weekday{
	"sun": time.Sunday,
	"mon": time.Monday,
	"tue": time.Tuesday,
	"wed": time.Wednesday,
	"thu": time.Thursday,
	"fri": time.Friday,
	"sat": time.Saturday,
}

// validateWindowsJSON parses the opening-window array independently of the scheduler
// package, so config stays a dependency-free, fail-fast surface.
func validateWindowsJSON(raw string) error {
	var windows []windowSetting
	if err := json.Unmarshal([]byte(raw), &windows); err != nil {
		return fmt.Errorf("config: scheduler.windows: invalid JSON: %w", err)
	}
	if len(windows) == 0 {
		return fmt.Errorf("config: scheduler.windows: at least one window is required")
	}
	for i, w := range windows {
		if _, ok := weekdayNames[strings.ToLower(w.Dow)]; !ok {
			return fmt.Errorf("config: scheduler.windows[%d].dow: unknown day %q", i, w.Dow)
		}
		start, err := parseClockSetting(w.Start)
		if err != nil {
			return fmt.Errorf("config: scheduler.windows[%d].start: %w", i, err)
		}
		end, err := parseClockSetting(w.End)
		if err != nil {
			return fmt.Errorf("config: scheduler.windows[%d].end: %w", i, err)
		}
		if start >= end {
			return fmt.Errorf("config: scheduler.windows[%d]: start must be before end", i)
		}
	}
	return nil
}

func parseClockSetting(raw string) (int, error) {
	parts := strings.Split(raw, ":")
	if len(parts) != 2 || len(parts[0]) != 2 || len(parts[1]) != 2 {
		return 0, fmt.Errorf("invalid time %q (want HH:MM)", raw)
	}
	hour, err := strconv.Atoi(parts[0])
	if err != nil || hour < 0 || hour > 23 {
		return 0, fmt.Errorf("invalid time %q (want HH:MM)", raw)
	}
	minute, err := strconv.Atoi(parts[1])
	if err != nil || minute < 0 || minute > 59 {
		return 0, fmt.Errorf("invalid time %q (want HH:MM)", raw)
	}
	return hour*60 + minute, nil
}

// validateGiggy checks the Giggy settings. Voice/base-URL validation is unconditional
// (invalid explicit settings fail even when every provider is stub); only the API key is
// conditional on a giggy TTS or STT provider being selected.
func (c Config) validateGiggy() error {
	if err := validateGiggyBaseURL(c.Giggy.BaseURL); err != nil {
		return err
	}
	if err := checkNonEmptyTrim("giggy.tts.voice", c.Giggy.TTS.DefaultVoice); err != nil {
		return err
	}
	if err := checkEnum("giggy.tts.mode", c.Giggy.TTS.Mode, giggyTTSModes); err != nil {
		return err
	}
	if (c.TTS.Provider == "giggy" || c.STT.Provider == "giggy") && strings.TrimSpace(c.Giggy.APIKey) == "" {
		return fmt.Errorf("config: giggy.api_key: required when a giggy provider is selected")
	}
	return nil
}

// validateGiggyBaseURL accepts only an absolute https origin with no path, query,
// credentials, or fragment. It is never empty (defaults supply it); trailing slashes are
// trimmed by load.
func validateGiggyBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("config: giggy.api_base_url: invalid URL: %w", err)
	}
	if u.Scheme != "https" || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("config: giggy.api_base_url: must be an https origin like https://api.giggy.ai")
	}
	return nil
}

// checkNonEmptyTrim rejects an empty value or one with surrounding whitespace. Model and
// voice identifiers are compared verbatim to provider names, so silently trimming would
// hide a copy/paste error.
func checkNonEmptyTrim(name, value string) error {
	if strings.TrimSpace(value) != value {
		return fmt.Errorf("config: %s: must not have surrounding whitespace", name)
	}
	if value == "" {
		return fmt.Errorf("config: %s: is required", name)
	}
	return nil
}

// validatePublicURL accepts an empty value (no public webhooks) or an absolute https
// origin with no path, query, or credentials. Trailing slashes are trimmed by load.
func validatePublicURL(raw string) error {
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("config: http.public_url: invalid URL: %w", err)
	}
	if u.Scheme != "https" || u.Host == "" || u.User != nil ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("config: http.public_url: must be an https origin like https://abc.trycloudflare.com")
	}
	return nil
}

// validateTwilio checks the fields the voice-api adapter cannot run without. It never
// includes a secret value in its errors.
func validateTwilio(t Twilio, publicURL string) error {
	if t.Mode == "voice-api" && publicURL == "" {
		return fmt.Errorf("config: http.public_url is required when telephony.provider is twilio (voice-api webhooks)")
	}
	if !accountSIDPattern.MatchString(t.AccountSID) {
		return fmt.Errorf("config: telephony.twilio.account_sid: must look like AC followed by 32 hex characters")
	}
	if strings.TrimSpace(t.AuthToken) == "" {
		return fmt.Errorf("config: telephony.twilio.auth_token: required for twilio")
	}
	if !e164Pattern.MatchString(t.PhoneNumber) {
		return fmt.Errorf("config: telephony.twilio.phone_number: must be E.164 like +15551234567")
	}
	return nil
}

func checkEnum(name, value string, allowed []string) error {
	if slices.Contains(allowed, value) {
		return nil
	}
	return fmt.Errorf("config: %s: unknown value %q (want one of %s)", name, value, strings.Join(allowed, ", "))
}

// redacted reports only whether a secret is configured, never its value.
func redacted(value string) string {
	if strings.TrimSpace(value) == "" {
		return "<unset>"
	}
	return "<redacted>"
}

// Summary returns non-secret values for startup logging and /healthz.
// NEVER include AccountSID, AuthToken, APIKey, or the Postgres DSN.
func (c Config) Summary() map[string]any {
	return map[string]any{
		"http.addr":                               c.HTTP.Addr,
		"http.public_url":                         c.HTTP.PublicURL,
		"telephony.provider":                      c.Telephony.Provider,
		"telephony.twilio.mode":                   c.Telephony.Twilio.Mode,
		"telephony.twilio.ring_timeout_seconds":   c.Telephony.Twilio.RingTimeoutSeconds,
		"telephony.telnyx.connection_id":          c.Telephony.Telnyx.ConnectionID,
		"telephony.telnyx.from_number":            c.Telephony.Telnyx.FromNumber,
		"telephony.telnyx.ring_timeout_seconds":   c.Telephony.Telnyx.RingTimeoutSeconds,
		"telnyx.api_key":                          redacted(c.Telephony.Telnyx.APIKey),
		"stt.provider":                            c.STT.Provider,
		"tts.provider":                            c.TTS.Provider,
		"dialogue.provider":                       c.Dialogue.Provider,
		"openai.base_url":                         c.OpenAI.BaseURL,
		"openai.dialogue_model":                   c.OpenAI.DialogueModel,
		"openai.api_key":                          redacted(c.OpenAI.APIKey),
		"deepseek.base_url":                       c.DeepSeek.BaseURL,
		"deepseek.dialogue_model":                 c.DeepSeek.DialogueModel,
		"deepseek.api_key":                        redacted(c.DeepSeek.APIKey),
		"notify.provider":                         c.Notify.Provider,
		"notify.webhook.channel":                  c.Notify.Webhook.Channel,
		"notify.webhook.url":                      redacted(c.Notify.Webhook.URL),
		"notifications.enabled":                   c.Notifications.Enabled,
		"notifications.policy_file_configured":    strings.TrimSpace(c.Notifications.PolicyFile) != "",
		"notifications.approval_file_configured":  strings.TrimSpace(c.Notifications.ApprovalFile) != "",
		"notifications.email_provider":            c.Notifications.EmailProvider,
		"notifications.email_from":                c.Notifications.EmailFrom,
		"notifications.email_key_configured":      strings.TrimSpace(c.Notifications.ResendAPIKey) != "",
		"notifications.webhook_secret_configured": strings.TrimSpace(c.Notifications.ResendWebhookSecret) != "",
		"storage.provider":                        c.Storage.Provider,
		"storage.local.dir":                       c.Storage.Local.Dir,
		"postgres.dsn":                            redacted(c.Storage.Postgres.DSN),
		"scheduler.enabled":                       c.Scheduler.Enabled,
		"scheduler.tick":                          c.Scheduler.Tick.String(),
		"scheduler.max_attempts":                  c.Scheduler.MaxAttempts,
		"scheduler.max_concurrent":                c.Scheduler.MaxConcurrent,
		"scheduler.lease":                         c.Scheduler.Lease.String(),
		"scheduler.busy_backoff":                  c.Scheduler.BusyBackoff.String(),
		"scheduler.no_answer_backoff":             c.Scheduler.NoAnswerBackoff.String(),
		"scheduler.error_backoff":                 c.Scheduler.ErrorBackoff.String(),
		"scheduler.windows":                       c.Scheduler.WindowsJSON,
		"api.idempotency_ttl":                     c.API.IdempotencyTTL.String(),
		"environment":                             c.Environment,
		"auth.mode":                               c.Auth.Mode,
		"auth.session_ttl":                        c.Auth.SessionTTL.String(),
		"auth.cookie_name":                        c.Auth.CookieName,
		"auth.bcrypt_cost":                        c.Auth.BcryptCost,
		"auth.methods":                            strings.Join(c.Auth.Methods, ","),
		"firebase.project_id":                     c.Firebase.ProjectID,
		"firebase.credentials_configured":         strings.TrimSpace(c.Firebase.CredentialsFile) != "",
		"firebase.emulator_configured":            strings.TrimSpace(c.Firebase.EmulatorHost) != "",
		"public_site.origin":                      c.PublicSite.Origin,
		"public_site.google_site_verification":    c.PublicSite.GoogleSiteVerification,
		"public_site.bing_site_verification":      c.PublicSite.BingSiteVerification,
		"public_site.analytics_provider":          c.PublicSite.AnalyticsProvider,
		"public_site.ga4_measurement_id":          c.PublicSite.GA4MeasurementID,
		"payments.provider":                       c.Payments.Provider,
		"stripe.secret_key":                       redacted(c.Payments.Stripe.SecretKey),
		"stripe.webhook_secret":                   redacted(c.Payments.Stripe.WebhookSecret),
		"stripe.price_id":                         c.Payments.Stripe.PriceID,
		"recording.enabled":                       c.Recording.RecordingEnabled,
		"transcript.enabled":                      c.Recording.TranscriptEnabled,
		"audio.enabled":                           c.Recording.AudioEnabled,
		"log.level":                               c.Log.Level,
		"log.format":                              c.Log.Format,
		"giggy.api_base_url":                      c.Giggy.BaseURL,
		"giggy.tts.voice":                         c.Giggy.TTS.DefaultVoice,
		"giggy.tts.mode":                          c.Giggy.TTS.Mode,
		"giggy.api_key":                           redacted(c.Giggy.APIKey),
		"intake_assistant.provider":               c.IntakeAssistant.Provider,
		"intake_assistant.health_data_approved":   c.IntakeAssistant.HealthDataApproved,
		"intake_assistant.rate_limit_per_hour":    c.IntakeAssistant.RateLimitPerHour,
		"intake_assistant.max_concurrent":         c.IntakeAssistant.MaxConcurrent,
		"intake_assistant.timeout":                c.IntakeAssistant.Timeout.String(),
		"call_cards.max_credit_spend":             c.CallCards.MaxCreditSpend,
		"call_packs.mode":                         c.CallPacks.Mode,
		"call_packs.live_prices_configured":       c.CallPacks.LivePriceCalls5 != "" && c.CallPacks.LivePriceCalls10 != "" && c.CallPacks.LivePriceCalls20 != "",
		"call_packs.tax_treatment":                c.CallPacks.TaxTreatment,
		"call_packs.stripe_tax":                   c.CallPacks.StripeTax,
		"call_packs.invoice_creation":             c.CallPacks.InvoiceCreation,
		"call_packs.tax_display_configured":       strings.TrimSpace(c.CallPacks.TaxDisplay) != "",
		"call_packs.product_tax_code_configured":  strings.TrimSpace(c.CallPacks.ProductTaxCode) != "",
		"call_packs.live_webhook_secret":          redacted(c.CallPacks.StripeCreditsLiveWebhookSecret),
		"catalogue.mode":                          c.Catalogue.Mode,
		"demo.mode":                               c.Demo.Mode,
		"calls.enabled":                           c.Calls.Enabled,
		"calls.tick":                              c.Calls.Tick.String(),
		"calls.max_concurrent":                    c.Calls.MaxConcurrent,
		"calls.max_candidates":                    c.Calls.MaxCandidates,
		"calls.lease":                             c.Calls.Lease.String(),
		"calls.window_horizon_days":               c.Calls.WindowHorizonDays,
		"call_transcript.enabled":                 c.Transcript.Enabled,
		"call_transcript.retention":               c.Transcript.Retention.String(),
		"translator.provider":                     c.Translator.Provider,
		"translator.health_data_approved":         c.Translator.HealthDataApproved,
		"translator.timeout":                      c.Translator.Timeout.String(),
		"translator.max_attempts":                 c.Translator.MaxAttempts,
		"stripe.credits_webhook_secret":           redacted(c.CallPacks.StripeCreditsWebhookSecret),
		"retention.enabled":                       c.Retention.Enabled,
		"retention.policy_file_configured":        strings.TrimSpace(c.Retention.PolicyFile) != "",
		"retention.approval_file_configured":      strings.TrimSpace(c.Retention.ApprovalFile) != "",
		"retention.tick":                          c.Retention.Tick.String(),
		"retention.batch":                         c.Retention.Batch,
		"retention.account_deletion_tick":         c.Retention.AccountDeletionTick.String(),
		"withdrawals.enabled":                     c.Withdrawals.Enabled,
		"withdrawals.approval_file_configured":    strings.TrimSpace(c.Withdrawals.ApprovalFile) != "",
		"launch.authorization_file_configured":    strings.TrimSpace(c.Launch.AuthorizationFile) != "",
		"metrics.enabled":                         c.Metrics.Enabled,
		"metrics.addr":                            c.Metrics.Addr,
		"backup.marker_file_configured":           strings.TrimSpace(c.Backup.MarkerFile) != "",
		"backup.max_age":                          c.Backup.MaxAge.String(),
		"rate_limits.enabled":                     c.RateLimits.Enabled,
		"rate_limits.overrides_configured":        strings.TrimSpace(c.RateLimits.JSON) != "",
		"rate_limits.trusted_proxies_configured":  strings.TrimSpace(c.RateLimits.TrustedProxies) != "",
	}
}
