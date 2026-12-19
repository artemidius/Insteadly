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
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-credits:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: insteadly-credits <grant|adjust|inspect|expire|reserve|consume|release|reconcile|report> [flags]")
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

func openCatalogue(mode string) (ports.CatalogueSource, error) {
	switch strings.TrimSpace(mode) {
	case "", "shipping":
		return catalogueembedded.New()
	case "payment_test":
		return paymenttest.New()
	default:
		return nil, fmt.Errorf("unknown catalogue mode %q", mode)
	}
}

func openService(cfg config.Config) (*credits.Service, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	catalogue, err := openCatalogue(cfg.Catalogue.Mode)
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
		if err := store.Migrate(ctx); err != nil {
			_ = store.Close()
			return nil, err
		}
		creditStore, requestStore = store, store
	default:
		return nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
	return &credits.Service{
		Store: creditStore, Catalogue: catalogue, Requests: requestStore,
		TestMode: cfg.CallPacks.Mode == "test",
	}, nil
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

func runReconcile(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("reconcile", stderr)
	user := fs.String("user", "", "optional owner user id; empty reconciles all purchases")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	if cfg.CallPacks.Mode != "test" {
		return errors.New("reconcile requires test pack mode (INSTEADLY_CALL_PACKS_MODE=test)")
	}
	svc, err := openService(cfg)
	if err != nil {
		return err
	}
	adapter, err := paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
		SecretKey: cfg.Payments.Stripe.SecretKey, WebhookSecret: cfg.CallPacks.StripeCreditsWebhookSecret,
		PublicURL: cfg.HTTP.PublicURL,
	})
	if err != nil {
		return err
	}
	svc.Reconciler = adapter
	var userID *domain.UserID
	if strings.TrimSpace(*user) != "" {
		id := domain.UserID(strings.TrimSpace(*user))
		userID = &id
	}
	items, err := svc.Reconcile(context.Background(), userID)
	if err != nil {
		return err
	}
	for _, item := range items {
		fmt.Fprintf(stdout, "purchase %s status=%s provider_payment_status=%s mismatches=%s\n",
			item.Purchase.ID, item.Purchase.Status, item.Provider.PaymentStatus, strings.Join(item.Mismatches, ","))
	}
	fmt.Fprintf(stdout, "reconciled %d purchases\n", len(items))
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
		if err := pg.Migrate(ctx); err != nil {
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
	lots, err := store.ListAllLots(ctx)
	if err != nil {
		return err
	}
	ledger, err := store.ListAllLedger(ctx)
	if err != nil {
		return err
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
