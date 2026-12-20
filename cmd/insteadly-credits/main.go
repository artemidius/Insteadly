// Command insteadly-credits is the operator-only Stage 3B credit CLI. It uses direct
// store/DB access, is not mounted in the HTTP app, and requires explicit actor, reason
// and idempotency on every write. It never prints secrets or card/health data.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	cataloguelive "github.com/artemidius/insteadly/internal/adapters/catalogue/live"
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/launch"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/publicsite"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-credits:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: insteadly-credits <grant|adjust|inspect|expire|reserve|consume|release|reconcile|report|live-check|withdrawal-inspect|withdrawal-intake|withdrawal-approve|withdrawal-reject|withdrawal-refund|withdrawal-execute> [flags]")
	}
	switch args[0] {
	case "grant":
		return runGrant(args[1:], stdout, stderr)
	case "adjust":
		return runAdjust(args[1:], stdout, stderr)
	case "inspect":
		return runInspect(args[1:], stdout, stderr)
	case "expire":
		return runExpire(args[1:], stdout, stderr)
	case "reserve":
		return runReserve(args[1:], stdout, stderr)
	case "consume":
		return runConsume(args[1:], stdout, stderr)
	case "release":
		return runRelease(args[1:], stdout, stderr)
	case "reconcile":
		return runReconcile(args[1:], stdout, stderr)
	case "report":
		return runReport(args[1:], stdout, stderr)
	case "live-check":
		return runLiveCheck(args[1:], stdout, stderr)
	case "withdrawal-inspect":
		return runWithdrawalInspect(args[1:], stdout, stderr)
	case "withdrawal-intake":
		return runWithdrawalIntake(args[1:], stdout, stderr)
	case "withdrawal-approve":
		return runWithdrawalApprove(args[1:], stdout, stderr)
	case "withdrawal-reject":
		return runWithdrawalReject(args[1:], stdout, stderr)
	case "withdrawal-refund", "withdrawal-execute":
		return runWithdrawalRefund(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func loadConfig() (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return config.Config{}, fmt.Errorf("configuration: %w", err)
	}
	return cfg, nil
}

func openCatalogue(mode string, cfg config.Config) (ports.CatalogueSource, error) {
	switch strings.TrimSpace(mode) {
	case "", "shipping":
		return catalogueembedded.New()
	case "payment_test":
		return paymenttest.New()
	case "live":
		return cataloguelive.New(cataloguelive.Config{
			Prices: cfg.CallPacks.LivePriceIDs(), TaxTreatment: domain.TaxTreatment(cfg.CallPacks.TaxTreatment),
		})
	default:
		return nil, fmt.Errorf("unknown catalogue mode %q", mode)
	}
}

func packMode(cfg config.Config) domain.PaymentMode {
	mode := domain.PaymentMode(strings.TrimSpace(cfg.CallPacks.Mode))
	if mode == "" {
		return domain.PaymentModeDisabled
	}
	return mode
}

func buildPackAdapter(cfg config.Config) (*paymentsstripe.PackAdapter, error) {
	mode := packMode(cfg)
	webhookSecret := cfg.CallPacks.StripeCreditsWebhookSecret
	if mode == domain.PaymentModeLive {
		webhookSecret = cfg.CallPacks.StripeCreditsLiveWebhookSecret
	}
	return paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
		Mode: mode, SecretKey: cfg.Payments.Stripe.SecretKey, WebhookSecret: webhookSecret,
		PublicURL:       cfg.HTTP.PublicURL,
		AutomaticTax:    cfg.CallPacks.StripeTax == "enabled",
		InvoiceCreation: cfg.CallPacks.InvoiceCreation == "enabled",
		ProductTaxCode:  cfg.CallPacks.ProductTaxCode,
		TaxTreatment:    domain.TaxTreatment(cfg.CallPacks.TaxTreatment),
	})
}

func openService(cfg config.Config) (*credits.Service, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	catalogue, err := openCatalogue(cfg.Catalogue.Mode, cfg)
	if err != nil {
		return nil, fmt.Errorf("catalogue: %w", err)
	}
	var (
		creditStore  ports.CreditStore
		requestStore ports.CallCardStore
	)
	switch cfg.Storage.Provider {
	case "local":
		store, err := local.New(cfg.Storage.Local.Dir)
		if err != nil {
			return nil, err
		}
		creditStore, requestStore = store, store
	case "postgres":
		store, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return nil, err
		}
		if cfg.Environment == "production" {
			if err := store.VerifyProductionReady(ctx); err != nil {
				_ = store.Close()
				return nil, err
			}
		} else if err := store.Migrate(ctx); err != nil {
			_ = store.Close()
			return nil, err
		}
		creditStore, requestStore = store, store
	default:
		return nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
	svc := &credits.Service{
		Store: creditStore, Catalogue: catalogue, Requests: requestStore,
		Mode: packMode(cfg), TaxDisplay: cfg.CallPacks.TaxDisplay,
	}
	if cfg.Withdrawals.Enabled {
		site, err := publicsite.New(cfg.PublicSite, catalogue)
		if err != nil {
			return nil, fmt.Errorf("withdrawal policy: %w", err)
		}
		approval, err := credits.LoadWithdrawalApproval(cfg.Withdrawals.ApprovalFile)
		if err != nil {
			return nil, err
		}
		status := site.WithdrawalPolicyStatus(site.DefaultLocaleCode())
		gate, err := credits.NewWithdrawalGate(approval, status.PolicyVersion, status.TermsVersion, status.PolicyFinal, status.TermsFinal)
		if err != nil {
			return nil, err
		}
		svc.Withdrawals = gate
	} else if strings.TrimSpace(cfg.Launch.AuthorizationFile) != "" {
		auth, err := launch.LoadAuthorization(cfg.Launch.AuthorizationFile)
		if err != nil {
			return nil, err
		}
		site, err := publicsite.New(cfg.PublicSite, catalogue)
		if err != nil {
			return nil, fmt.Errorf("withdrawal policy: %w", err)
		}
		if err := site.ValidateProductionLegalWithAuthorization(&auth); err != nil {
			return nil, err
		}
		if auth.Withdrawal != nil && auth.Withdrawal.Covered != nil && *auth.Withdrawal.Covered {
			status := site.WithdrawalPolicyStatus(site.DefaultLocaleCode())
			gate, err := credits.NewTemporaryWithdrawalGate(credits.TemporaryWithdrawalApproval{
				PolicyVersion: auth.Withdrawal.PolicyVersion, TermsVersion: auth.Withdrawal.TermsVersion,
				CalculationVersion: auth.Withdrawal.CalculationVersion, WindowDays: auth.Withdrawal.WindowDays,
				ApprovedBy: auth.Owner, ApprovedAt: auth.AuthorizedAt,
				CounselReviewed: auth.Withdrawal.CounselReviewed != nil && *auth.Withdrawal.CounselReviewed,
			}, status.PolicyVersion, status.TermsVersion, status.WindowDays, status.PolicyFinal, status.TermsFinal)
			if err != nil {
				return nil, err
			}
			svc.Withdrawals = gate
		}
	}
	if svc.Mode == domain.PaymentModeLive {
		if err := svc.ValidateLiveStore(ctx); err != nil {
			return nil, err
		}
	}
	return svc, nil
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func runGrant(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("grant", stderr)
	user := fs.String("user", "", "owner user id (required)")
	creditsCount := fs.Int("credits", 0, "credits to grant (required)")
	market := fs.String("market", "", "market id (required)")
	timezone := fs.String("timezone", "Europe/Vienna", "market timezone (required)")
	offerID := fs.String("offer-id", "", "optional offer id for the audit record")
	offerVersion := fs.String("offer-version", "", "optional offer version")
	expiresAt := fs.String("expires-at", "", "explicit expiry RFC3339 instant (required)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique idempotency key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	expiry, err := time.Parse(time.RFC3339, strings.TrimSpace(*expiresAt))
	if err != nil {
		return errors.New("-expires-at must be an RFC3339 instant")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	lot, err := svc.GrantAdmin(context.Background(), credits.AdminGrantInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), Credits: *creditsCount,
		MarketID: *market, MarketTimezone: *timezone, OfferID: *offerID, OfferVersion: *offerVersion,
		ExpiresAt: expiry.UTC(), Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "granted lot %s: credits=%d market=%s expires_at=%s\n",
		lot.ID, lot.CreditsGranted, lot.MarketID, lot.ExpiresAt.Format(time.RFC3339))
	return nil
}

func runAdjust(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("adjust", stderr)
	user := fs.String("user", "", "owner user id (required)")
	lotID := fs.String("lot", "", "credit lot id (required)")
	creditsCount := fs.Int("credits", 0, "signed adjustment (required, e.g. -1 or 2)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique idempotency key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	entry, err := svc.Adjust(context.Background(), credits.AdjustInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), LotID: domain.CreditLotID(strings.TrimSpace(*lotID)),
		Credits: *creditsCount, Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "adjustment %s: lot=%s credits=%d\n", entry.ID, entry.LotID, entry.Credits)
	return nil
}

type inspectReport struct {
	Balance   domain.CreditBalance       `json:"balance"`
	Purchases []domain.Purchase          `json:"purchases"`
	Ledger    []domain.CreditLedgerEntry `json:"ledger"`
}

func runInspect(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("inspect", stderr)
	user := fs.String("user", "", "owner user id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*user) == "" {
		return errors.New("-user is required")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	ctx := context.Background()
	userID := domain.UserID(strings.TrimSpace(*user))
	balance, err := svc.Balance(ctx, userID)
	if err != nil {
		return err
	}
	purchases, err := svc.Purchases(ctx, userID)
	if err != nil {
		return err
	}
	var ledger []domain.CreditLedgerEntry
	cursor := ""
	for {
		entries, next, err := svc.Ledger(ctx, userID, credits.MaxLedgerLimit, cursor)
		if err != nil {
			return err
		}
		ledger = append(ledger, entries...)
		if next == "" || len(entries) == 0 {
			break
		}
		cursor = next
	}
	report := inspectReport{Balance: balance, Purchases: purchases, Ledger: ledger}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, string(data))
	return nil
}

func runExpire(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("expire", stderr)
	user := fs.String("user", "", "owner user id; empty sweeps every user with due lots")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*actor) == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("-actor and -reason are required")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if strings.TrimSpace(*user) != "" {
		if err := svc.ExpireDueAs(ctx, domain.UserID(strings.TrimSpace(*user)), *actor, *reason); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "expired due lots for user %s\n", *user)
		return nil
	}
	count, err := svc.ExpireDueAllAs(ctx, *actor, *reason)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "expired due lots for %d users\n", count)
	return nil
}

func runReserve(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("reserve", stderr)
	user := fs.String("user", "", "owner user id (required)")
	request := fs.String("request", "", "confirmed call request id (required)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique idempotency key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	reservation, err := svc.Reserve(context.Background(), credits.ReserveInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), RequestID: domain.CallRequestID(strings.TrimSpace(*request)),
		Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "reserved %s: lot=%s state=%s\n", reservation.ID, reservation.LotID, reservation.State)
	return nil
}

func runConsume(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("consume", stderr)
	user := fs.String("user", "", "owner user id (required)")
	reservationID := fs.String("reservation", "", "credit reservation id (required)")
	callID := fs.String("call", "", "optional call id for the audit record")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique idempotency key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	input := credits.ConsumeInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), ReservationID: domain.CreditReservationID(strings.TrimSpace(*reservationID)),
		Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	}
	if strings.TrimSpace(*callID) != "" {
		call := domain.CallID(strings.TrimSpace(*callID))
		input.CallID = &call
	}
	reservation, err := svc.Consume(context.Background(), input)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "consumed reservation %s: lot=%s state=%s\n", reservation.ID, reservation.LotID, reservation.State)
	return nil
}

func runRelease(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("release", stderr)
	user := fs.String("user", "", "owner user id (required)")
	reservationID := fs.String("reservation", "", "credit reservation id (required)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique idempotency key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	reservation, err := svc.Release(context.Background(), credits.ReleaseInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), ReservationID: domain.CreditReservationID(strings.TrimSpace(*reservationID)),
		Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "released reservation %s: lot=%s state=%s\n", reservation.ID, reservation.LotID, reservation.State)
	return nil
}

type reconcileDependencies struct {
	loadConfig   func() (config.Config, error)
	openService  func(config.Config) (*credits.Service, error)
	buildAdapter func(config.Config) (*paymentsstripe.PackAdapter, error)
}

func defaultReconcileDependencies() reconcileDependencies {
	return reconcileDependencies{loadConfig: loadConfig, openService: openService, buildAdapter: buildPackAdapter}
}

func runReconcile(args []string, stdout, stderr io.Writer) error {
	return runReconcileWithDependencies(args, stdout, stderr, defaultReconcileDependencies())
}

func runReconcileWithDependencies(args []string, stdout, stderr io.Writer, deps reconcileDependencies) error {
	fs := newFlagSet("reconcile", stderr)
	user := fs.String("user", "", "optional owner user id; empty reconciles all purchases")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := deps.loadConfig()
	if err != nil {
		return err
	}
	if !packMode(cfg).CheckoutEnabled() {
		return errors.New("reconcile requires test or live pack mode (INSTEADLY_CALL_PACKS_MODE=test|live)")
	}
	svc, err := deps.openService(cfg)
	if err != nil {
		return err
	}
	ctx := context.Background()
	if svc.Mode == domain.PaymentModeLive {
		if err := svc.ValidateLiveStore(ctx); err != nil {
			return err
		}
	}
	adapter, err := deps.buildAdapter(cfg)
	if err != nil {
		return err
	}
	svc.Reconciler = adapter
	var userID *domain.UserID
	if strings.TrimSpace(*user) != "" {
		id := domain.UserID(strings.TrimSpace(*user))
		userID = &id
	}
	items, err := svc.Reconcile(ctx, userID)
	if err != nil {
		return err
	}
	requestCount := 0
	refundCount := 0
	mismatchedRequests := 0
	providerRefundByID := func(item credits.ReconcileItem, id string) domain.PackRefundInspection {
		for _, refund := range item.Provider.Refunds {
			if refund.RefundID == id {
				return refund
			}
		}
		return domain.PackRefundInspection{}
	}
	for _, item := range items {
		fmt.Fprintf(stdout, "purchase %s status=%s provider_payment_status=%s mismatches=%s\n",
			item.Purchase.ID, item.Purchase.Status, item.Provider.PaymentStatus, strings.Join(item.Mismatches, ","))
		for _, request := range item.WithdrawalRequests {
			requestCount++
			unsettled := false
			for _, mismatch := range item.Mismatches {
				if strings.Contains(mismatch, ":"+string(request.ID)) {
					unsettled = true
					break
				}
			}
			if unsettled {
				mismatchedRequests++
			}
			fmt.Fprintf(stdout, "withdrawal request=%s purchase=%s status=%s amount=%d %s unused=%d provider_refunds=%d mismatched=%t\n",
				request.ID, request.PurchaseID, request.Status, request.RefundAmountMinor, request.Currency,
				request.UnusedCredits, len(item.LocalRefunds), unsettled)
		}
		for _, refund := range item.LocalRefunds {
			refundCount++
			provider := providerRefundByID(item, refund.ProviderRefundID)
			fmt.Fprintf(stdout, "provider_refund id=%s request=%s purchase=%s status=%s provider_status=%s amount=%d %s provider_currency=%s provider_amount=%d\n",
				refund.ProviderRefundID, refund.RequestID, refund.PurchaseID, refund.Status,
				provider.Status, refund.AmountMinor, refund.Currency, provider.Currency, provider.AmountMinor)
		}
		for _, attempt := range item.RefundAttempts {
			fmt.Fprintf(stdout, "refund_attempt id=%s request=%s purchase=%s number=%d state=%s provider_refund_id=%s\n",
				attempt.ID, attempt.RequestID, attempt.PurchaseID, attempt.AttemptNumber, attempt.State, attempt.ProviderRefundID)
		}
	}
	fmt.Fprintf(stdout, "reconciled %d purchases\n", len(items))
	fmt.Fprintf(stdout, "withdrawal_requests=%d provider_refunds=%d mismatched_requests=%d\n",
		requestCount, refundCount, mismatchedRequests)
	return nil
}

// runLiveCheck is the read-only live readiness inspection. It contacts Stripe only for
// GET/list inspection of the configured live Prices, product tax codes, webhook endpoint,
// tax settings/registrations and account receipt settings. It never charges, refunds,
// creates or updates anything and never prints keys, webhook secrets or Price IDs.
func runLiveCheck(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("live-check", stderr)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if packMode(cfg) != domain.PaymentModeLive || cfg.Catalogue.Mode != "live" {
		return errors.New("live-check requires call_packs.mode=live and catalogue.mode=live")
	}
	catalogue, err := openCatalogue(cfg.Catalogue.Mode, cfg)
	if err != nil {
		return fmt.Errorf("catalogue: %w", err)
	}
	snapshot, err := catalogue.Snapshot(context.Background())
	if err != nil {
		return err
	}
	adapter, err := buildPackAdapter(cfg)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	report, err := adapter.CheckLiveReadiness(ctx, snapshot.Packs)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "live_key_mode_verified=%t\n", report.KeyLiveModeVerified)
	for _, price := range report.Prices {
		fmt.Fprintf(stdout, "price offer=%s ok=%t live_mode=%t active=%t one_time=%t currency=%t amount=%t tax_behavior=%t product=%t tax_code=%t\n",
			price.OfferID, price.OK, price.LiveMode, price.Active, price.OneTime, price.Currency,
			price.Amount, price.TaxBehavior, price.Product, price.ProductTaxCode)
	}
	fmt.Fprintf(stdout, "webhook url=%s found=%t live_mode=%t status=%s events_ok=%t missing_events=%s\n",
		report.Webhook.URL, report.Webhook.Found, report.Webhook.LiveMode, report.Webhook.Status,
		report.Webhook.EventsOK, strings.Join(report.Webhook.MissingEvents, ","))
	fmt.Fprintf(stdout, "tax_settings checked=%t live_mode=%t status=%s provider=%s default_tax_behavior=%s default_tax_code_configured=%t head_office_country=%s registrations=%s\n",
		report.Tax.Checked, report.Tax.LiveMode, report.Tax.Status, report.Tax.Provider,
		report.Tax.DefaultTaxBehavior, report.Tax.DefaultTaxCode != "", report.Tax.HeadOfficeCountry,
		strings.Join(report.Tax.Registrations, ","))
	fmt.Fprintf(stdout, "receipt_settings checked=%t country=%s default_currency=%s charges_enabled=%t payouts_enabled=%t details_submitted=%t invoice_hosted_payment_method_save=%s default_account_tax_ids=%d\n",
		report.Receipts.Checked, report.Receipts.Country, report.Receipts.DefaultCurrency,
		report.Receipts.ChargesEnabled, report.Receipts.PayoutsEnabled, report.Receipts.DetailsSubmitted,
		report.Receipts.InvoiceHostedPaymentMethodSet, report.Receipts.DefaultAccountTaxIDCount)
	for _, issue := range report.Issues {
		fmt.Fprintf(stdout, "issue=%s\n", issue)
	}
	fmt.Fprintf(stdout, "ready=%t\n", report.Ready)
	if !report.Ready {
		return errors.New("live readiness check found issues; no live charge, refund or enablement was performed")
	}
	fmt.Fprintln(stdout, "note=readiness presence is not legal, tax, accountant or counsel approval; no charge, refund or enablement was performed")
	return nil
}

// runReport prints read-only, PII-free operation counts. It never calls a payment
// provider and never prints actor/reason, emails, Stripe identifiers or health data.
func runReport(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("report", stderr)
	horizon := fs.Duration("horizon", 30*24*time.Hour, "lot-expiry warning horizon")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var (
		store  ports.CreditStore
		closer io.Closer
	)
	switch cfg.Storage.Provider {
	case "local":
		localStore, err := local.New(cfg.Storage.Local.Dir)
		if err != nil {
			return err
		}
		store, closer = localStore, nopCloser{}
	case "postgres":
		pg, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return err
		}
		if cfg.Environment == "production" {
			if err := pg.VerifyProductionReady(ctx); err != nil {
				_ = pg.Close()
				return err
			}
		} else if err := pg.Migrate(ctx); err != nil {
			_ = pg.Close()
			return err
		}
		store, closer = pg, pg
	default:
		return fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
	defer func() { _ = closer.Close() }()
	purchases, err := store.ListAllPurchases(ctx)
	if err != nil {
		return err
	}
	mode := packMode(cfg)
	if mode == domain.PaymentModeLive {
		if err := credits.ValidateLiveStore(ctx, store); err != nil {
			return err
		}
	}
	lots, err := store.ListAllLots(ctx)
	if err != nil {
		return err
	}
	ledger, err := store.ListAllLedger(ctx)
	if err != nil {
		return err
	}
	if mode.CheckoutEnabled() {
		purchaseModes := make(map[domain.PurchaseID]domain.PaymentMode, len(purchases))
		for _, p := range purchases {
			purchaseModes[p.ID] = p.Mode
		}
		filteredPurchases := make([]domain.Purchase, 0, len(purchases))
		for _, p := range purchases {
			if p.Mode == mode {
				filteredPurchases = append(filteredPurchases, p)
			}
		}
		purchases = filteredPurchases
		filteredLots := make([]domain.CreditLot, 0, len(lots))
		for _, lot := range lots {
			if lot.PurchaseID == nil || purchaseModes[*lot.PurchaseID] == mode {
				filteredLots = append(filteredLots, lot)
			}
		}
		lots = filteredLots
		filteredLedger := make([]domain.CreditLedgerEntry, 0, len(ledger))
		for _, entry := range ledger {
			if entry.PurchaseID == nil || purchaseModes[*entry.PurchaseID] == mode {
				filteredLedger = append(filteredLedger, entry)
			}
		}
		ledger = filteredLedger
	}
	now := time.Now().UTC()
	statusCounts := map[string]int{}
	taxCounts := map[string]int{}
	needsReview := 0
	refunded := 0
	disputes := 0
	for _, p := range purchases {
		statusCounts[string(p.Status)]++
		taxCounts[string(p.TaxTreatment)]++
		if p.Status == domain.PurchaseNeedsReview {
			needsReview++
		}
		if p.RefundedAmountMinor > 0 {
			refunded++
		}
		if p.StripeDisputeStatus != "" {
			disputes++
		}
	}
	ledgerCounts := map[domain.CreditLedgerKind]int{}
	ledgerCredits := map[domain.CreditLedgerKind]int{}
	for _, entry := range ledger {
		ledgerCounts[entry.Kind]++
		ledgerCredits[entry.Kind] += entry.Credits
	}
	approaching := 0
	lotState := map[string]int{}
	hasLot := map[domain.PurchaseID]bool{}
	for _, lot := range lots {
		if lot.PurchaseID != nil {
			hasLot[*lot.PurchaseID] = true
		}
		if lot.ExpiresAt.After(now) && !lot.ExpiresAt.After(now.Add(*horizon)) {
			approaching++
		}
		state := "active"
		if !lot.ExpiresAt.After(now) {
			state = "expired"
		}
		lotState[state]++
	}
	mismatches := 0
	for _, p := range purchases {
		switch p.Status {
		case domain.PurchasePaid, domain.PurchasePartiallyRefunded, domain.PurchaseRefunded,
			domain.PurchaseChargebackOpen, domain.PurchaseChargebackWon, domain.PurchaseChargebackLost:
			if !hasLot[p.ID] {
				mismatches++
			}
		}
	}
	fmt.Fprintf(stdout, "purchases_total=%d needs_review=%d refunded_any=%d disputes=%d\n",
		len(purchases), needsReview, refunded, disputes)
	for _, key := range sortedKeys(statusCounts) {
		fmt.Fprintf(stdout, "purchase_status_%s=%d\n", key, statusCounts[key])
	}
	for _, key := range sortedKeys(taxCounts) {
		fmt.Fprintf(stdout, "purchase_tax_%s=%d\n", key, taxCounts[key])
	}
	for _, kind := range []domain.CreditLedgerKind{domain.CreditGrant, domain.CreditReserve,
		domain.CreditConsume, domain.CreditRelease, domain.CreditExpire, domain.CreditRefund, domain.CreditAdjustment} {
		fmt.Fprintf(stdout, "ledger_%s_count=%d credits=%d\n", kind, ledgerCounts[kind], ledgerCredits[kind])
	}
	fmt.Fprintf(stdout, "lots_total=%d lots_approaching_expiry=%d lots_active=%d lots_expired=%d\n",
		len(lots), approaching, lotState["active"], lotState["expired"])
	fmt.Fprintf(stdout, "reconciliation_mismatches=%d\n", mismatches)
	return nil
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func sortedKeys(in map[string]int) []string {
	keys := make([]string, 0, len(in))
	for key := range in {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

type withdrawalInspectReport struct {
	Requests []domain.WithdrawalRequest       `json:"requests"`
	Events   []domain.WithdrawalRequestEvent  `json:"events"`
	Refunds  []domain.ProviderRefundRecord    `json:"provider_refunds"`
	Attempts []domain.WithdrawalRefundAttempt `json:"refund_attempts"`
}

func runWithdrawalInspect(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("withdrawal-inspect", stderr)
	user := fs.String("user", "", "owner user id (required)")
	requestID := fs.String("request", "", "optional withdrawal request id")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*user) == "" {
		return errors.New("-user is required")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	ctx := context.Background()
	userID := domain.UserID(strings.TrimSpace(*user))
	requests, err := svc.WithdrawalRequests(ctx, userID)
	if err != nil {
		return err
	}
	events, err := svc.WithdrawalEvents(ctx, userID)
	if err != nil {
		return err
	}
	refunds, err := svc.WithdrawalRefunds(ctx, userID)
	if err != nil {
		return err
	}
	attempts, err := svc.WithdrawalRefundAttempts(ctx, userID)
	if err != nil {
		return err
	}
	if strings.TrimSpace(*requestID) != "" {
		id := domain.WithdrawalRequestID(strings.TrimSpace(*requestID))
		filtered := requests[:0]
		for _, req := range requests {
			if req.ID == id {
				filtered = append(filtered, req)
			}
		}
		requests = filtered
		filteredEvents := events[:0]
		for _, event := range events {
			if event.RequestID == id {
				filteredEvents = append(filteredEvents, event)
			}
		}
		events = filteredEvents
		filteredRefunds := refunds[:0]
		for _, refund := range refunds {
			if refund.RequestID == id {
				filteredRefunds = append(filteredRefunds, refund)
			}
		}
		refunds = filteredRefunds
		filteredAttempts := attempts[:0]
		for _, attempt := range attempts {
			if attempt.RequestID == id {
				filteredAttempts = append(filteredAttempts, attempt)
			}
		}
		attempts = filteredAttempts
	}
	report := withdrawalInspectReport{Requests: requests, Events: events, Refunds: refunds, Attempts: attempts}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, string(data))
	return nil
}

func runWithdrawalIntake(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("withdrawal-intake", stderr)
	user := fs.String("user", "", "owner user id (required)")
	purchase := fs.String("purchase", "", "purchase id (required)")
	source := fs.String("source", "", "request channel: email or post (required)")
	evidence := fs.String("evidence", "", "operator evidence reference (required)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique idempotency key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	request, duplicate, err := svc.RecordOperatorWithdrawal(context.Background(), credits.OperatorWithdrawalInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), PurchaseID: domain.PurchaseID(strings.TrimSpace(*purchase)),
		Source: domain.WithdrawalSource(strings.TrimSpace(*source)), Evidence: *evidence,
		Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	})
	if err != nil {
		return err
	}
	printWithdrawal(stdout, "recorded", request, duplicate)
	return nil
}

func runWithdrawalApprove(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("withdrawal-approve", stderr)
	user := fs.String("user", "", "owner user id (required)")
	requestID := fs.String("request", "", "withdrawal request id (required)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique operator action key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	request, err := svc.ApproveWithdrawal(context.Background(), credits.WithdrawalDecisionInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), RequestID: domain.WithdrawalRequestID(strings.TrimSpace(*requestID)),
		Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	})
	if err != nil {
		return err
	}
	printWithdrawal(stdout, "approved", request, false)
	return nil
}

// withdrawalRefundCommandTimeout bounds the explicit provider refund execution command.
// It is a variable so tests can exercise the deadline without sleeping for the default.
var withdrawalRefundCommandTimeout = 30 * time.Second

type withdrawalRefundDependencies struct {
	loadConfig   func() (config.Config, error)
	openService  func(config.Config) (*credits.Service, error)
	buildAdapter func(config.Config) (*paymentsstripe.PackAdapter, error)
}

func defaultWithdrawalRefundDependencies() withdrawalRefundDependencies {
	return withdrawalRefundDependencies{loadConfig: loadConfig, openService: openService, buildAdapter: buildPackAdapter}
}

func runWithdrawalRefund(args []string, stdout, stderr io.Writer) error {
	return runWithdrawalRefundWithDependencies(args, stdout, stderr, defaultWithdrawalRefundDependencies())
}

// runWithdrawalRefund is the explicit provider refund execution command. Approval
// (withdrawal-approve) is a separate action and never calls the provider. This command
// requires -confirm and a test/live pack mode; it prints the purchase, request, approved
// amount/currency, original-method target (the stored PaymentIntent) and provider status.
func runWithdrawalRefundWithDependencies(args []string, stdout, stderr io.Writer, deps withdrawalRefundDependencies) error {
	fs := newFlagSet("withdrawal-refund", stderr)
	user := fs.String("user", "", "owner user id (required)")
	requestID := fs.String("request", "", "withdrawal request id (required)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique operator action key (required)")
	confirm := fs.Bool("confirm", false, "explicitly confirm creating the provider refund (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*confirm {
		return errors.New("withdrawal-refund requires -confirm; no provider refund was executed")
	}
	cfg, err := deps.loadConfig()
	if err != nil {
		return err
	}
	if !packMode(cfg).CheckoutEnabled() {
		return errors.New("withdrawal-refund requires test or live pack mode (INSTEADLY_CALL_PACKS_MODE=test|live)")
	}
	svc, err := deps.openService(cfg)
	if err != nil {
		return err
	}
	if svc.Mode == domain.PaymentModeLive {
		if err := svc.ValidateLiveStore(context.Background()); err != nil {
			return err
		}
	}
	adapter, err := deps.buildAdapter(cfg)
	if err != nil {
		return err
	}
	svc.Refunder = adapter
	ctx, cancel := context.WithTimeout(context.Background(), withdrawalRefundCommandTimeout)
	defer cancel()
	request, err := svc.ExecuteWithdrawalRefund(ctx, credits.WithdrawalRefundInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), RequestID: domain.WithdrawalRequestID(strings.TrimSpace(*requestID)),
		Actor: *actor, Reason: *reason, IdempotencyKey: *idem, Confirm: true,
	})
	if err != nil {
		return err
	}
	userID := request.UserID
	purchase, err := svc.Purchase(ctx, userID, request.PurchaseID)
	if err != nil {
		return err
	}
	refunds, err := svc.WithdrawalRefunds(ctx, userID)
	if err != nil {
		return err
	}
	latest, found := credits.SelectProviderRefund(refunds, request.ID)
	providerStatus := "unknown"
	if found {
		providerStatus = latest.Status
	}
	fmt.Fprintf(stdout, "withdrawal refund request=%s purchase=%s status=%s amount=%d %s target=original_payment_method payment_intent=%s provider_status=%s provider_refund_id=%s\n",
		request.ID, purchase.ID, request.Status, request.RefundAmountMinor, request.Currency,
		purchase.StripePaymentIntentID, providerStatus, latest.ProviderRefundID)
	if found && (latest.Status == "failed" || latest.Status == "canceled") {
		return fmt.Errorf("provider refund %s status is %s; the hold is retained for explicit retry or abandonment", latest.ProviderRefundID, latest.Status)
	}
	return nil
}

func runWithdrawalReject(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("withdrawal-reject", stderr)
	user := fs.String("user", "", "owner user id (required)")
	requestID := fs.String("request", "", "withdrawal request id (required)")
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	idem := fs.String("idempotency-key", "", "unique operator action key (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	request, err := svc.RejectWithdrawal(context.Background(), credits.WithdrawalDecisionInput{
		UserID: domain.UserID(strings.TrimSpace(*user)), RequestID: domain.WithdrawalRequestID(strings.TrimSpace(*requestID)),
		Actor: *actor, Reason: *reason, IdempotencyKey: *idem,
	})
	if err != nil {
		return err
	}
	printWithdrawal(stdout, "rejected", request, false)
	return nil
}

func printWithdrawal(stdout io.Writer, action string, request domain.WithdrawalRequest, duplicate bool) {
	note := ""
	if duplicate {
		note = " (duplicate: same receipt)"
	}
	fmt.Fprintf(stdout, "%s withdrawal %s receipt=%s purchase=%s status=%s amount=%d %s unused=%d granted=%d%s\n",
		action, request.ID, request.ReceiptReference, request.PurchaseID, request.Status,
		request.RefundAmountMinor, request.Currency, request.UnusedCredits, request.GrantedCredits, note)
}
