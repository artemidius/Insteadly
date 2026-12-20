package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	dialoguedeepseek "github.com/artemidius/insteadly/internal/adapters/dialogue/deepseek"
	dialogueopenai "github.com/artemidius/insteadly/internal/adapters/dialogue/openai"
	emaillog "github.com/artemidius/insteadly/internal/adapters/email/log"
	emailresend "github.com/artemidius/insteadly/internal/adapters/email/resend"
	identityfirebase "github.com/artemidius/insteadly/internal/adapters/identity/firebase"
	"github.com/artemidius/insteadly/internal/adapters/intake/llm"
	notifylog "github.com/artemidius/insteadly/internal/adapters/notify/log"
	notifywebhook "github.com/artemidius/insteadly/internal/adapters/notify/webhook"
	"github.com/artemidius/insteadly/internal/adapters/password/bcrypt"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	paymentsstub "github.com/artemidius/insteadly/internal/adapters/payments/stub"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	sttgiggy "github.com/artemidius/insteadly/internal/adapters/stt/giggy"
	"github.com/artemidius/insteadly/internal/adapters/stub"
	"github.com/artemidius/insteadly/internal/adapters/telephony/telnyx"
	"github.com/artemidius/insteadly/internal/adapters/telephony/twilio"
	translatorllm "github.com/artemidius/insteadly/internal/adapters/translator/llm"
	ttsgiggy "github.com/artemidius/insteadly/internal/adapters/tts/giggy"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/recorder"
)

// Each builder is one switch: adding a provider means one new case and one adapter
// package, never a core edit (DESIGN.md §2.3).

// buildStorage returns the order/blob storage, the scheduler store, the auth store, and a
// closer for the durable handle. In postgres mode blobs stay on the local adapter (C5 does
// not build a Postgres blob store), so Local.Dir remains required. Development applies
// pending migrations; production verifies the controlled compiled schema and never
// migrates.
func buildStorage(ctx context.Context, c config.Storage, log *slog.Logger, production bool) (ports.Storage, ports.SchedulerStore, ports.AuthStore, ports.IdentityStore, ports.DirectoryStore, ports.CallCardStore, ports.CreditStore, ports.CallStoreFactory, io.Closer, error) {
	switch c.Provider {
	case "local":
		store, err := local.New(c.Local.Dir)
		if err != nil {
			return nil, nil, nil, nil, nil, nil, nil, nil, nil, err
		}
		return store, store, store, store, store, store, store, store, nopCloser{}, nil
	case "postgres":
		blobs, err := local.New(c.Local.Dir)
		if err != nil {
			return nil, nil, nil, nil, nil, nil, nil, nil, nil, err
		}
		openCtx, cancel := context.WithTimeout(ctx, storageOpenTimeout)
		defer cancel()
		store, err := postgres.New(openCtx, postgres.Config{DSN: c.Postgres.DSN, Logger: log})
		if err != nil {
			return nil, nil, nil, nil, nil, nil, nil, nil, nil, err
		}
		if production {
			if err := store.VerifyProductionReady(openCtx); err != nil {
				_ = store.Close()
				return nil, nil, nil, nil, nil, nil, nil, nil, nil, err
			}
		} else if err := store.Migrate(openCtx); err != nil {
			_ = store.Close()
			return nil, nil, nil, nil, nil, nil, nil, nil, nil, err
		}
		return compositeStorage{orders: store, blobs: blobs}, store, store, store, store, store, store, store, store, nil
	default:
		return nil, nil, nil, nil, nil, nil, nil, nil, nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

// compositeStorage is the postgres-mode ports.Storage: orders on Postgres, blobs local.
type compositeStorage struct {
	orders ports.OrderStore
	blobs  ports.BlobStore
}

func (s compositeStorage) Orders() ports.OrderStore { return s.orders }

func (s compositeStorage) Blobs() ports.BlobStore { return s.blobs }

// nopCloser is the local-storage closer: there is nothing to release.
type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// buildEmailSender wires the no-network log sender or the development Resend adapter.
// "fake" is never selectable through configuration; only test composition imports the
// fake package. The Resend API key is passed straight to the adapter and never logged.
func buildEmailSender(c config.Notifications, log *slog.Logger) (ports.EmailSender, error) {
	switch c.EmailProvider {
	case "", "off":
		return nil, nil
	case "log":
		return emaillog.New(log), nil
	case "resend":
		return emailresend.New(emailresend.Config{APIKey: c.ResendAPIKey, From: c.EmailFrom, Logger: log})
	default:
		return nil, fmt.Errorf("unsupported email provider %q", c.EmailProvider)
	}
}

func buildTelephony(c config.Telephony, publicURL string, log *slog.Logger) (ports.Telephony, http.Handler, error) {
	switch c.Provider {
	case "stub":
		return stub.NewTelephony(log), nil, nil
	case "telnyx":
		adapter, err := telnyx.New(telnyx.Config{
			APIKey:           c.Telnyx.APIKey,
			ConnectionID:     c.Telnyx.ConnectionID,
			FromNumber:       c.Telnyx.FromNumber,
			PublicBaseURL:    publicURL,
			WebhookPublicKey: c.Telnyx.WebhookPublicKey,
			RingTimeout:      time.Duration(c.Telnyx.RingTimeoutSeconds) * time.Second,
			Logger:           log,
		})
		if err != nil {
			return nil, nil, err
		}
		return adapter, adapter.Handler(), nil
	case "twilio":
		if c.Twilio.Mode != "voice-api" {
			return nil, nil, fmt.Errorf("twilio mode %q: %w (lands in chunk C7)", c.Twilio.Mode, ports.ErrNotImplemented)
		}
		adapter, err := twilio.New(twilio.Config{
			AccountSID:    c.Twilio.AccountSID,
			AuthToken:     c.Twilio.AuthToken,
			FromNumber:    c.Twilio.PhoneNumber,
			PublicBaseURL: publicURL,
			RingTimeout:   time.Duration(c.Twilio.RingTimeoutSeconds) * time.Second,
			Logger:        log,
		})
		if err != nil {
			return nil, nil, err
		}
		return adapter, adapter.Handler(), nil
	default:
		return nil, nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

func buildSTT(c config.STT, giggy config.Giggy, log *slog.Logger) (ports.SpeechToText, error) {
	switch c.Provider {
	case "stub":
		return stub.NewSTT(), nil
	case "giggy":
		adapter, err := sttgiggy.New(sttgiggy.Config{
			APIKey:  giggy.APIKey,
			BaseURL: giggy.BaseURL,
			Logger:  log,
		})
		if err != nil {
			return nil, err
		}
		return adapter, nil
	default:
		return nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

func buildTTS(c config.TTS, giggy config.Giggy, log *slog.Logger) (ports.TextToSpeech, error) {
	switch c.Provider {
	case "stub":
		return stub.NewTTS(), nil
	case "giggy":
		adapter, err := ttsgiggy.New(ttsgiggy.Config{
			APIKey:       giggy.APIKey,
			BaseURL:      giggy.BaseURL,
			DefaultVoice: giggy.TTS.DefaultVoice,
			Mode:         giggy.TTS.Mode,
			Logger:       log,
		})
		if err != nil {
			return nil, err
		}
		return adapter, nil
	default:
		return nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

func buildDialogue(c config.Dialogue, openai config.OpenAI, deepseek config.DeepSeek, log *slog.Logger) (ports.Dialogue, error) {
	switch c.Provider {
	case "stub":
		return stub.NewDialogue(), nil
	case "openai":
		adapter, err := dialogueopenai.New(dialogueopenai.Config{
			APIKey:  openai.APIKey,
			BaseURL: openai.BaseURL,
			Model:   openai.DialogueModel,
			Logger:  log,
		})
		if err != nil {
			return nil, err
		}
		return adapter, nil
	case "deepseek":
		adapter, err := dialoguedeepseek.New(dialoguedeepseek.Config{
			APIKey:  deepseek.APIKey,
			BaseURL: deepseek.BaseURL,
			Model:   deepseek.DialogueModel,
			Logger:  log,
		})
		if err != nil {
			return nil, err
		}
		return adapter, nil
	default:
		return nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

// buildRecorder selects the recording capture seam. It is always wired: with every flag
// off (the default) recorder.Wrap returns the dialed session unchanged, and a per-order
// override can still enable capture. A nil recorder would make per-order overrides
// impossible.
func buildRecorder(policy config.Policy, stt ports.SpeechToText, blobs ports.BlobStore, log *slog.Logger) recorder.Recorder {
	return recorder.New(stt, blobs, recorder.Policy{
		Recording:  policy.RecordingEnabled,
		Transcript: policy.TranscriptEnabled,
		Audio:      policy.AudioEnabled,
	}, log)
}

// buildNotifier selects the notification adapter. "off" (the default) returns nil: no
// notifier, no worker, no behavior change.
func buildNotifier(c config.Notify, log *slog.Logger) (ports.Notifier, error) {
	switch c.Provider {
	case "off", "":
		return nil, nil
	case "log":
		return notifylog.New(log), nil
	case "webhook":
		return notifywebhook.New(c.Webhook.URL, c.Webhook.Channel, log)
	default:
		return nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

// identityProviderBuilder is a test seam for the composition root. It is unexported and
// no environment switch can select the fake; production always uses the Admin SDK.
var identityProviderBuilder = func(ctx context.Context, cfg config.Firebase) (ports.IdentityProvider, error) {
	return identityfirebase.New(ctx, identityfirebase.Config{
		ProjectID:       cfg.ProjectID,
		CredentialsFile: cfg.CredentialsFile,
	})
}

func buildIdentityProvider(ctx context.Context, cfg config.Firebase) (ports.IdentityProvider, error) {
	return identityProviderBuilder(ctx, cfg)
}

// validateFirebaseAdminCredentials makes the production Admin credential prerequisite
// explicit without leaking the path or contents. A configured credentials file must be
// readable; an empty value deliberately selects Application Default Credentials, and the
// mandatory Admin initialization after this check still aborts startup when ADC is
// unavailable.
func validateFirebaseAdminCredentials(cfg config.Firebase) error {
	path := strings.TrimSpace(cfg.CredentialsFile)
	if path == "" {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("firebase admin credentials file is not readable")
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil || info.IsDir() {
		return fmt.Errorf("firebase admin credentials file is not readable")
	}
	return nil
}

// buildPasswordHasher selects the password hasher. bcrypt lives in the adapter layer; the
// core auth service only sees ports.PasswordHasher. A zero cost means the default (12).
func buildPasswordHasher(c config.Auth, log *slog.Logger) (ports.PasswordHasher, error) {
	hasher, err := bcrypt.New(c.BcryptCost)
	if err != nil {
		return nil, err
	}
	cost := c.BcryptCost
	if cost == 0 {
		cost = bcrypt.DefaultCost
	}
	if log != nil {
		log.Debug("auth: password hasher configured", "bcrypt_cost", cost)
	}
	return hasher, nil
}

// buildPayments selects the payments adapter. Stripe keys are consumed only here and in
// the adapter; config merely trimmed and non-empty-checked them.
func buildPayments(c config.Payments, publicURL string, log *slog.Logger) (ports.Payments, error) {
	switch c.Provider {
	case "stub", "":
		return paymentsstub.New(log), nil
	case "stripe":
		base := strings.TrimRight(strings.TrimSpace(publicURL), "/")
		if base == "" {
			return nil, fmt.Errorf("stripe: http.public_url is required for checkout redirect URLs")
		}
		adapter, err := paymentsstripe.New(paymentsstripe.Config{
			SecretKey:     c.Stripe.SecretKey,
			WebhookSecret: c.Stripe.WebhookSecret,
			PriceID:       c.Stripe.PriceID,
			SuccessURL:    base + "/dashboard",
			CancelURL:     base + "/orders",
			Logger:        log,
		})
		if err != nil {
			return nil, err
		}
		return adapter, nil
	default:
		return nil, fmt.Errorf("unknown provider %q", c.Provider)
	}
}

// buildIntakeAssistant selects the optional assistant adapter. "off" (the default)
// returns nil: no adapter is constructed and no data can leave the server. A real
// provider is built only with the explicit health-data approval and that provider's
// existing configuration; the test fake is never selectable here.
func buildIntakeAssistant(c config.IntakeAssistant, openai config.OpenAI, deepseek config.DeepSeek) (ports.IntakeAssistant, error) {
	switch c.Provider {
	case "off", "":
		return nil, nil
	case "openai":
		if !c.HealthDataApproved || strings.TrimSpace(openai.APIKey) == "" {
			return nil, fmt.Errorf("openai intake assistant requires health-data approval and an existing openai api key")
		}
		return llm.New(llm.Config{Provider: "openai", APIKey: openai.APIKey, BaseURL: openai.BaseURL, Model: openai.DialogueModel})
	case "deepseek":
		if !c.HealthDataApproved || strings.TrimSpace(deepseek.APIKey) == "" {
			return nil, fmt.Errorf("deepseek intake assistant requires health-data approval and an existing deepseek api key")
		}
		return llm.New(llm.Config{Provider: "deepseek", APIKey: deepseek.APIKey, BaseURL: deepseek.BaseURL, Model: deepseek.DialogueModel})
	default:
		return nil, fmt.Errorf("unknown intake assistant provider %q", c.Provider)
	}
}

// buildTranslator selects the provider-gated real translator. "off" (the default)
// returns nil: no adapter is constructed and no utterance can leave the server. A real
// provider requires explicit health-data approval plus that existing provider's api key;
// the deterministic fake is never selectable here.
func buildTranslator(c config.Translator, openai config.OpenAI, deepseek config.DeepSeek) (ports.Translator, error) {
	switch c.Provider {
	case "off", "":
		return nil, nil
	case "openai":
		if !c.HealthDataApproved || strings.TrimSpace(openai.APIKey) == "" {
			return nil, fmt.Errorf("openai translator requires health-data approval and an existing openai api key")
		}
		return translatorllm.New(translatorllm.Config{
			Provider: "openai", APIKey: openai.APIKey, BaseURL: openai.BaseURL,
			Model: openai.DialogueModel, Timeout: c.Timeout,
		})
	case "deepseek":
		if !c.HealthDataApproved || strings.TrimSpace(deepseek.APIKey) == "" {
			return nil, fmt.Errorf("deepseek translator requires health-data approval and an existing deepseek api key")
		}
		return translatorllm.New(translatorllm.Config{
			Provider: "deepseek", APIKey: deepseek.APIKey, BaseURL: deepseek.BaseURL,
			Model: deepseek.DialogueModel, Timeout: c.Timeout,
		})
	default:
		return nil, fmt.Errorf("unknown translator provider %q", c.Provider)
	}
}

// buildPackPayments builds the separate pack adapter for the explicit mode. The config
// gate has already rejected cross-mode keys; the adapter re-checks the key prefix and
// mode-specific live tax/invoice inputs.
func buildPackPayments(cfg config.Config, mode domain.PaymentMode, log *slog.Logger) (*paymentsstripe.PackAdapter, error) {
	webhookSecret := cfg.CallPacks.StripeCreditsWebhookSecret
	if mode == domain.PaymentModeLive {
		webhookSecret = cfg.CallPacks.StripeCreditsLiveWebhookSecret
	}
	adapter, err := paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
		Mode:            mode,
		SecretKey:       cfg.Payments.Stripe.SecretKey,
		WebhookSecret:   webhookSecret,
		PublicURL:       cfg.HTTP.PublicURL,
		AutomaticTax:    cfg.CallPacks.StripeTax == "enabled",
		InvoiceCreation: cfg.CallPacks.InvoiceCreation == "enabled",
		ProductTaxCode:  cfg.CallPacks.ProductTaxCode,
		TaxTreatment:    domain.TaxTreatment(cfg.CallPacks.TaxTreatment),
		Logger:          log,
	})
	if err != nil {
		return nil, err
	}
	return adapter, nil
}
