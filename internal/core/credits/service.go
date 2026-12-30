// Package credits is the Stage 3B credit use-case layer: server-catalogue checkout,
// purchases, expiring per-purchase lots, the append-only ledger, reservations, expiry,
// refunds/adjustments and derived owner balances. It never uses the legacy order payment
// path and never schedules or places calls.
package credits

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/validity"
)

const (
	DefaultLedgerLimit = 50
	MaxLedgerLimit     = 100
)

// ErrWebhookRejected wraps signature/decode failures. The HTTP layer maps it to 400.
var ErrWebhookRejected = errors.New("credits: webhook rejected")

// Pack is the owner-facing pack fact projection. It never includes a Stripe Price ID.
type Pack struct {
	OfferID        string `json:"offer_id"`
	Credits        int    `json:"credits"`
	PriceMinor     int64  `json:"price_minor"`
	Currency       string `json:"currency"`
	ValidityMonths int    `json:"validity_months"`
	TaxTreatment   string `json:"tax_treatment"`
	Version        string `json:"version"`
}

// PacksResult is the GET /credits/packs payload. test_mode is exposed only in test mode;
// tax_display is the owner/counsel-approved live copy and is never synthesized here.
type PacksResult struct {
	Packs             []Pack `json:"packs"`
	TestMode          bool   `json:"test_mode,omitempty"`
	CheckoutAvailable bool   `json:"checkout_available"`
	TaxDisplay        string `json:"tax_display,omitempty"`
	PreCallNotice     string `json:"pre_call_notice,omitempty"`
}

// CheckoutResult is the server-derived Checkout redirect and purchase identity.
type CheckoutResult struct {
	URL        string
	PurchaseID domain.PurchaseID
}

// CheckoutInput is the owner checkout request. Amounts/prices/price IDs are never input.
type CheckoutInput struct {
	UserID         domain.UserID
	OfferID        string
	MarketID       string
	IdempotencyKey string
}

// AdminGrantInput is the operator/pilot grant command.
type AdminGrantInput struct {
	UserID         domain.UserID
	Credits        int
	MarketID       string
	MarketTimezone string
	OfferID        string
	OfferVersion   string
	ExpiresAt      time.Time
	Actor          string
	Reason         string
	IdempotencyKey string
}

// AdjustInput is an operator signed adjustment to available credits on an active lot.
type AdjustInput struct {
	UserID         domain.UserID
	LotID          domain.CreditLotID
	Credits        int
	Actor          string
	Reason         string
	IdempotencyKey string
}

// ReserveInput reserves one credit for a confirmed request owned by the user.
type ReserveInput struct {
	UserID         domain.UserID
	RequestID      domain.CallRequestID
	CallID         *domain.CallID
	Actor          string
	Reason         string
	IdempotencyKey string
}

// ConsumeInput consumes an outstanding reservation.
type ConsumeInput struct {
	UserID         domain.UserID
	ReservationID  domain.CreditReservationID
	CallID         *domain.CallID
	Actor          string
	Reason         string
	IdempotencyKey string
}

// ReleaseInput releases an outstanding reservation.
type ReleaseInput struct {
	UserID         domain.UserID
	ReservationID  domain.CreditReservationID
	Actor          string
	Reason         string
	IdempotencyKey string
}

// ReconcileItem is one local purchase compared with the provider state, including its
// withdrawal requests, local provider-refund rows and credit-refund ledger entries.
type ReconcileItem struct {
	Purchase           domain.Purchase
	Provider           domain.PackPaymentInspection
	WithdrawalRequests []domain.WithdrawalRequest
	RefundAttempts     []domain.WithdrawalRefundAttempt
	LocalRefunds       []domain.ProviderRefundRecord
	RefundLedger       []domain.CreditLedgerEntry
	Mismatches         []string
}

// Service is the Stage 3B credit use-case layer.
type Service struct {
	Store        ports.CreditStore
	Catalogue    ports.CatalogueSource
	Payments     ports.CallPackPayments
	Reconciler   ports.PackPaymentReconciler
	Requests     ports.CallCardStore
	Restrictions ports.AccountRestrictionReader
	Metrics      *metrics.Registry
	// Mode is the explicit payment mode. disabled means no checkout, while test/live
	// isolate purchases, owner reads and reconciliation.
	Mode        domain.PaymentMode
	TaxDisplay  string
	Withdrawals *WithdrawalGate
	// TemporaryCheckout activates only the Stage 7F scoped at-vienna/three-offer
	// checkout exception. It never changes the call/directory market gates.
	TemporaryCheckout bool
	// PreCallNotice is the owner-approved temporary notice shown with the Buy path.
	PreCallNotice string
	// Refunder is the explicit provider refund port. It is only used by the operator
	// withdrawal-refund action; approval never calls it and no automatic refund exists.
	Refunder ports.CallPackRefunds
	Now      func() time.Time
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) checkoutEnabled() bool {
	return s != nil && s.Mode.CheckoutEnabled() && s.Payments != nil && s.Store != nil &&
		(!s.TemporaryCheckout || strings.TrimSpace(s.PreCallNotice) != "")
}

// ValidateLiveStore is the production live-mode guard: a live composition must not start
// over a store containing any test-mode purchase (including legacy rows without a mode).
func ValidateLiveStore(ctx context.Context, store ports.CreditStore) error {
	if store == nil {
		return ports.ErrInvalidInput
	}
	purchases, err := store.ListAllPurchases(ctx)
	if err != nil {
		return err
	}
	for _, p := range purchases {
		if p.Mode != domain.PaymentModeLive {
			return fmt.Errorf("credits: live mode refuses a store containing test-mode purchase %s", p.ID)
		}
	}
	return nil
}

// ValidateLiveStore runs the live-mode store guard through this service's store.
func (s *Service) ValidateLiveStore(ctx context.Context) error {
	if s == nil || s.Mode != domain.PaymentModeLive {
		return nil
	}
	return ValidateLiveStore(ctx, s.Store)
}

// modeVisible reports whether a purchase belongs to the service's active mode. With
// checkout disabled (no active payment mode) historical purchases stay visible so an
// emergency disable does not hide records; active test/live modes are strictly isolated.
func (s *Service) modeVisible(p domain.Purchase) bool {
	if s == nil || !s.Mode.CheckoutEnabled() {
		return true
	}
	return p.Mode == s.Mode
}

func (s *Service) visiblePurchases(purchases []domain.Purchase) []domain.Purchase {
	out := make([]domain.Purchase, 0, len(purchases))
	for _, p := range purchases {
		if s.modeVisible(p) {
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) cataloguePacks(ctx context.Context, marketID string) (domain.CatalogueSnapshot, []domain.PackOffer, error) {
	svc := &catalogue.Service{Source: s.Catalogue}
	if s.TemporaryCheckout && marketID != "" {
		return svc.ActiveTemporaryCheckoutPacks(ctx, marketID, s.now())
	}
	return svc.ActivePacks(ctx, marketID, s.now())
}

func marketByID(snapshot domain.CatalogueSnapshot, id string) (domain.Market, bool) {
	for i := range snapshot.Markets {
		if snapshot.Markets[i].ID == id {
			return snapshot.Markets[i], true
		}
	}
	return domain.Market{}, false
}

// Packs returns the active server catalogue offers for a market plus the test-mode
// checkout gate. It is unavailable when pack checkout mode is disabled.
func (s *Service) Packs(ctx context.Context, marketID string) (PacksResult, error) {
	if !s.checkoutEnabled() {
		return PacksResult{}, ports.ErrPaymentsUnavailable
	}
	snapshot, packs, err := s.cataloguePacks(ctx, marketID)
	if err != nil {
		if errors.Is(err, catalogue.ErrMarketUnavailable) {
			return PacksResult{}, catalogue.ErrMarketUnavailable
		}
		if errors.Is(err, catalogue.ErrUnavailable) {
			return PacksResult{}, ports.ErrPaymentsUnavailable
		}
		return PacksResult{}, err
	}
	res := PacksResult{Packs: make([]Pack, 0, len(packs))}
	if s.Mode == domain.PaymentModeTest {
		res.TestMode = true
	}
	if s.Mode == domain.PaymentModeLive {
		res.TaxDisplay = s.TaxDisplay
	}
	if s.TemporaryCheckout {
		res.PreCallNotice = s.PreCallNotice
	}
	var market domain.Market
	if marketID != "" {
		if m, ok := marketByID(snapshot, marketID); ok {
			market = m
		}
	}
	for _, p := range packs {
		res.Packs = append(res.Packs, Pack{
			OfferID: p.OfferID, Credits: p.Credits, PriceMinor: p.PriceMinor,
			Currency: p.Currency, ValidityMonths: p.ValidityMonths,
			TaxTreatment: string(p.TaxTreatment), Version: p.Version,
		})
		purchasable := catalogue.PackPurchasable(p, market)
		if s.TemporaryCheckout {
			purchasable = catalogue.TemporaryCheckoutPurchasable(p, market)
		}
		if marketID != "" && purchasable {
			res.CheckoutAvailable = true
		}
	}
	return res, nil
}

// Checkout validates the server catalogue gates, idempotently snapshots a pending
// purchase and creates (or retrieves) a test-mode one-time Checkout Session.
func (s *Service) Checkout(ctx context.Context, in CheckoutInput) (CheckoutResult, error) {
	if !s.checkoutEnabled() || !s.Mode.Stamped() {
		return CheckoutResult{}, ports.ErrPaymentsUnavailable
	}
	if s.Restrictions != nil {
		active, found, err := s.Restrictions.FindActiveAccountRestriction(ctx, in.UserID, "checkout", s.now())
		if err != nil {
			return CheckoutResult{}, err
		}
		if found && active.Active(s.now()) {
			return CheckoutResult{}, ports.ErrAccountRestricted
		}
	}
	if in.UserID == "" || strings.TrimSpace(in.OfferID) == "" || strings.TrimSpace(in.MarketID) == "" ||
		strings.TrimSpace(in.IdempotencyKey) == "" || len(in.IdempotencyKey) > 200 {
		return CheckoutResult{}, ports.ErrInvalidInput
	}
	snapshot, packs, err := s.cataloguePacks(ctx, in.MarketID)
	if err != nil {
		if errors.Is(err, catalogue.ErrMarketUnavailable) {
			return CheckoutResult{}, ports.ErrNotPurchasable
		}
		if errors.Is(err, catalogue.ErrUnavailable) {
			return CheckoutResult{}, ports.ErrPaymentsUnavailable
		}
		return CheckoutResult{}, err
	}
	market, ok := marketByID(snapshot, in.MarketID)
	if !ok || market.ID == domain.PromoGlobalMarketID {
		return CheckoutResult{}, ports.ErrNotPurchasable
	}
	var offer *domain.PackOffer
	for i := range packs {
		if packs[i].OfferID == in.OfferID {
			offer = &packs[i]
			break
		}
	}
	if offer == nil {
		return CheckoutResult{}, ports.ErrNotPurchasable
	}
	purchasable := catalogue.PackPurchasable(*offer, market)
	if s.TemporaryCheckout {
		purchasable = catalogue.TemporaryCheckoutPurchasable(*offer, market)
	}
	if !purchasable {
		return CheckoutResult{}, ports.ErrNotPurchasable
	}

	now := s.now()
	var purchase domain.Purchase
	err = s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		existing, ok, err := tx.FindPurchaseByIdempotencyKey(in.UserID, in.IdempotencyKey)
		if err != nil {
			return err
		}
		if ok {
			if existing.OfferID != offer.OfferID || existing.MarketID != market.ID {
				return ports.ErrConflict
			}
			purchase = existing
			return nil
		}
		purchase = domain.Purchase{
			ID: domain.NewPurchaseID(), UserID: in.UserID,
			OfferID: offer.OfferID, OfferVersion: offer.Version,
			MarketID: market.ID, MarketTimezone: market.Timezone,
			Mode:    s.Mode,
			Credits: offer.Credits, ValidityMonths: offer.ValidityMonths,
			PriceMinor: offer.PriceMinor, Currency: offer.Currency,
			TaxTreatment: offer.TaxTreatment, StripePriceID: *offer.StripePriceID,
			Status: domain.PurchaseCheckoutPending, IdempotencyKey: in.IdempotencyKey,
			CreatedAt: now, UpdatedAt: now,
		}
		return tx.InsertPurchase(purchase)
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	if purchase.StripeCheckoutSessionID != "" {
		session, err := s.Payments.RetrievePackCheckout(ctx, purchase)
		if err != nil {
			return CheckoutResult{}, err
		}
		return CheckoutResult{URL: session.URL, PurchaseID: purchase.ID}, nil
	}
	session, err := s.Payments.CreatePackCheckout(ctx, domain.PackCheckoutInput{
		Purchase: purchase, PriceID: purchase.StripePriceID,
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	if strings.TrimSpace(session.URL) == "" || strings.TrimSpace(session.SessionID) == "" {
		return CheckoutResult{}, fmt.Errorf("credits: checkout session is incomplete")
	}
	err = s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		current, err := tx.GetPurchase(purchase.ID)
		if err != nil {
			return err
		}
		if current.StripeCheckoutSessionID == "" {
			current.StripeCheckoutSessionID = session.SessionID
			current.UpdatedAt = s.now()
			return tx.UpdatePurchase(current)
		}
		return nil
	})
	if err != nil {
		return CheckoutResult{}, err
	}
	return CheckoutResult{URL: session.URL, PurchaseID: purchase.ID}, nil
}

// Purchase returns one owner purchase or ports.ErrNotFound for cross-user/unknown ids and
// for a purchase in another active payment mode.
func (s *Service) Purchase(ctx context.Context, userID domain.UserID, id domain.PurchaseID) (domain.Purchase, error) {
	p, err := s.Store.GetPurchase(ctx, userID, id)
	if err != nil {
		return domain.Purchase{}, err
	}
	if !s.modeVisible(p) {
		return domain.Purchase{}, ports.ErrNotFound
	}
	return p, nil
}

// Purchases returns the owner purchases newest first for the active payment mode.
func (s *Service) Purchases(ctx context.Context, userID domain.UserID) ([]domain.Purchase, error) {
	purchases, err := s.Store.ListPurchases(ctx, userID)
	if err != nil {
		return nil, err
	}
	return s.visiblePurchases(purchases), nil
}

func rawAvailable(entries []domain.CreditLedgerEntry) int {
	available := 0
	for _, e := range entries {
		switch e.Kind {
		case domain.CreditGrant, domain.CreditRelease:
			available += e.Credits
		case domain.CreditAdjustment:
			available += e.Credits
		case domain.CreditReserve, domain.CreditExpire, domain.CreditRefund:
			available -= e.Credits
		}
	}
	return available
}

func rawReserved(entries []domain.CreditLedgerEntry) int {
	reserved := 0
	for _, e := range entries {
		switch e.Kind {
		case domain.CreditReserve:
			reserved += e.Credits
		case domain.CreditConsume, domain.CreditRelease:
			reserved -= e.Credits
		}
	}
	return reserved
}

func entriesByLot(entries []domain.CreditLedgerEntry) map[domain.CreditLotID][]domain.CreditLedgerEntry {
	out := make(map[domain.CreditLotID][]domain.CreditLedgerEntry)
	for _, e := range entries {
		out[e.LotID] = append(out[e.LotID], e)
	}
	return out
}

// lotState derives active/expired/refunded and the usable available/reserved counts.
func lotState(lot domain.CreditLot, purchase *domain.Purchase, entries []domain.CreditLedgerEntry, now time.Time) (int, int, string) {
	available := rawAvailable(entries)
	reserved := rawReserved(entries)
	if available < 0 {
		available = 0
	}
	if reserved < 0 {
		reserved = 0
	}
	state := "active"
	if purchase != nil && (purchase.Status == domain.PurchaseRefunded || purchase.Status == domain.PurchaseChargebackLost) {
		state = "refunded"
	} else if !now.Before(lot.ExpiresAt) {
		state = "expired"
	}
	if state != "active" {
		available = 0
	}
	return available, reserved, state
}

func (s *Service) expireDueTx(ctx context.Context, tx ports.CreditTx, userID domain.UserID, now time.Time, actor, reason string) error {
	lots, err := tx.ListLots(userID)
	if err != nil {
		return err
	}
	purchases, err := tx.ListPurchases(userID)
	if err != nil {
		return err
	}
	byID := make(map[domain.PurchaseID]domain.Purchase, len(purchases))
	for _, p := range purchases {
		byID[p.ID] = p
	}
	entries, err := tx.ListLedger(userID)
	if err != nil {
		return err
	}
	byLot := entriesByLot(entries)
	for _, lot := range lots {
		if now.Before(lot.ExpiresAt) {
			continue
		}
		var purchase *domain.Purchase
		if lot.PurchaseID != nil {
			if p, ok := byID[*lot.PurchaseID]; ok {
				purchase = &p
			}
		}
		if purchase != nil && (purchase.Status == domain.PurchaseRefunded || purchase.Status == domain.PurchaseChargebackLost) {
			continue
		}
		available := rawAvailable(byLot[lot.ID])
		if available <= 0 {
			continue
		}
		key := fmt.Sprintf("expire_due:%s:%d", lot.ID, lot.ExpiresAt.Unix())
		if _, ok, err := tx.FindLedgerByIdempotencyKey(key); err != nil {
			return err
		} else if ok {
			continue
		}
		entry := domain.CreditLedgerEntry{
			ID: domain.NewCreditLedgerEntryID(), UserID: userID, LotID: lot.ID,
			PurchaseID: lot.PurchaseID, Kind: domain.CreditExpire, Credits: available,
			Actor: actor, Reason: reason, IdempotencyKey: key, CreatedAt: now,
		}
		if err := tx.InsertLedger(entry); err != nil {
			return err
		}
	}
	return nil
}

// ExpireDue materializes due expiry entries for one user with the system audit actor.
func (s *Service) ExpireDue(ctx context.Context, userID domain.UserID) error {
	return s.expireDueAs(ctx, userID, "system", "lot expired")
}

// ExpireDueAs materializes due expiry entries for one user with explicit operator audit.
func (s *Service) ExpireDueAs(ctx context.Context, userID domain.UserID, actor, reason string) error {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return ports.ErrInvalidInput
	}
	return s.expireDueAs(ctx, userID, actor, reason)
}

func (s *Service) expireDueAs(ctx context.Context, userID domain.UserID, actor, reason string) error {
	return s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		return s.expireDueTx(ctx, tx, userID, s.now(), actor, reason)
	})
}

// ExpireDueAll finds every user with due lots and materializes their expiry entries.
func (s *Service) ExpireDueAll(ctx context.Context) (int, error) {
	return s.expireDueAllAs(ctx, "system", "lot expired")
}

// ExpireDueAllAs is the operator form of ExpireDueAll with explicit audit actor/reason.
func (s *Service) ExpireDueAllAs(ctx context.Context, actor, reason string) (int, error) {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return 0, ports.ErrInvalidInput
	}
	return s.expireDueAllAs(ctx, actor, reason)
}

func (s *Service) expireDueAllAs(ctx context.Context, actor, reason string) (int, error) {
	users, err := s.Store.ListUserIDsWithDueLots(ctx, s.now())
	if err != nil {
		return 0, err
	}
	for _, userID := range users {
		if err := s.expireDueAs(ctx, userID, actor, reason); err != nil {
			return 0, err
		}
	}
	return len(users), nil
}

// Balance derives the owner balance and all owner lots after expiry enforcement.
func (s *Service) Balance(ctx context.Context, userID domain.UserID) (domain.CreditBalance, error) {
	var out domain.CreditBalance
	now := s.now()
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		if err := s.expireDueTx(ctx, tx, userID, now, "system", "lot expired"); err != nil {
			return err
		}
		lots, err := tx.ListLots(userID)
		if err != nil {
			return err
		}
		purchases, err := tx.ListPurchases(userID)
		if err != nil {
			return err
		}
		entries, err := tx.ListLedger(userID)
		if err != nil {
			return err
		}
		byPurchase := make(map[domain.PurchaseID]domain.Purchase, len(purchases))
		for _, p := range purchases {
			byPurchase[p.ID] = p
		}
		byLot := entriesByLot(entries)
		withdrawalRequests, err := tx.ListWithdrawalRequests(userID)
		if err != nil {
			return err
		}
		heldPurchases := activeWithdrawalPurchases(withdrawalRequests)
		sort.Slice(lots, func(i, j int) bool {
			if !lots[i].ExpiresAt.Equal(lots[j].ExpiresAt) {
				return lots[i].ExpiresAt.Before(lots[j].ExpiresAt)
			}
			return lots[i].ID < lots[j].ID
		})
		out.Lots = make([]domain.CreditLotBalance, 0, len(lots))
		for _, lot := range lots {
			var purchase *domain.Purchase
			if lot.PurchaseID != nil {
				if p, ok := byPurchase[*lot.PurchaseID]; ok {
					purchase = &p
				}
			}
			available, reserved, state := lotState(lot, purchase, byLot[lot.ID], now)
			held := 0
			if state == "active" {
				held = withdrawalHeld(lot, heldPurchases, available)
				available -= held
			}
			out.Available += available
			out.Reserved += reserved
			out.Held += held
			out.Lots = append(out.Lots, domain.CreditLotBalance{
				Lot: lot, CreditsGranted: lot.CreditsGranted,
				Available: available, Reserved: reserved, Held: held, State: state,
			})
		}
		return nil
	})
	return out, err
}

// Ledger returns the owner ledger newest first with cursor pagination. The cursor is
// the last returned entry id.
func (s *Service) Ledger(ctx context.Context, userID domain.UserID, limit int, cursor string) ([]domain.CreditLedgerEntry, string, error) {
	if limit <= 0 {
		limit = DefaultLedgerLimit
	}
	if limit > MaxLedgerLimit {
		limit = MaxLedgerLimit
	}
	var entries []domain.CreditLedgerEntry
	now := s.now()
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		if err := s.expireDueTx(ctx, tx, userID, now, "system", "lot expired"); err != nil {
			return err
		}
		all, err := tx.ListLedger(userID)
		if err != nil {
			return err
		}
		sort.SliceStable(all, func(i, j int) bool {
			if !all[i].CreatedAt.Equal(all[j].CreatedAt) {
				return all[i].CreatedAt.After(all[j].CreatedAt)
			}
			return all[i].ID > all[j].ID
		})
		start := 0
		if cursor != "" {
			found := false
			for i := range all {
				if string(all[i].ID) == cursor {
					start = i + 1
					found = true
					break
				}
			}
			if !found {
				return ports.ErrInvalidInput
			}
		}
		end := start + limit
		if end > len(all) {
			end = len(all)
		}
		entries = append(entries, all[start:end]...)
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(entries) == limit && len(entries) > 0 {
		next = string(entries[len(entries)-1].ID)
	}
	return entries, next, nil
}

func (s *Service) requestForReserve(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	if s.Requests == nil {
		return domain.CallRequest{}, ports.ErrNotFound
	}
	req, err := s.Requests.GetCallRequest(ctx, userID, id)
	if err != nil {
		return domain.CallRequest{}, err
	}
	if req.Status != domain.RequestConfirmed && req.Status != domain.RequestNeedsCredits {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	return req, nil
}

func requireAudit(actor, reason, key string) error {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" || strings.TrimSpace(key) == "" {
		return ports.ErrInvalidInput
	}
	return nil
}

// Reserve selects the earliest-expiring eligible lot in the request's market and
// creates one reservation + reserve entry. Expired/refunded lots are never eligible.
func (s *Service) Reserve(ctx context.Context, in ReserveInput) (domain.CreditReservation, error) {
	if in.UserID == "" || in.RequestID == "" {
		return domain.CreditReservation{}, ports.ErrInvalidInput
	}
	if err := requireAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.CreditReservation{}, err
	}
	var req domain.CallRequest
	var out domain.CreditReservation
	now := s.now()
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		var err error
		req, err = s.requestForReserve(ctx, in.UserID, in.RequestID)
		if err != nil {
			return err
		}
		if existing, ok, err := tx.FindReservationByIdempotencyKey(in.UserID, in.IdempotencyKey); err != nil {
			return err
		} else if ok {
			if existing.RequestID != in.RequestID {
				return ports.ErrConflict
			}
			if in.CallID != nil && existing.CallID != nil && *existing.CallID != *in.CallID {
				return ports.ErrConflict
			}
			out = existing
			return nil
		}
		reservations, err := tx.ListReservations(in.UserID)
		if err != nil {
			return err
		}
		consumed := 0
		for _, existing := range reservations {
			if existing.RequestID == in.RequestID && existing.State == domain.ReservationReserved {
				return ports.ErrConflict
			}
			if in.CallID != nil && existing.CallID != nil && *existing.CallID == *in.CallID {
				return ports.ErrConflict
			}
			if existing.RequestID == in.RequestID && existing.State == domain.ReservationConsumed {
				consumed += existing.Credits
			}
		}
		if req.Target.MaxCreditSpend > 0 && consumed >= req.Target.MaxCreditSpend {
			return ports.ErrInsufficientCredits
		}
		if err := s.expireDueTx(ctx, tx, in.UserID, now, "system", "lot expired"); err != nil {
			return err
		}
		lots, err := tx.ListLots(in.UserID)
		if err != nil {
			return err
		}
		purchases, err := tx.ListPurchases(in.UserID)
		if err != nil {
			return err
		}
		entries, err := tx.ListLedger(in.UserID)
		if err != nil {
			return err
		}
		byPurchase := make(map[domain.PurchaseID]domain.Purchase, len(purchases))
		for _, p := range purchases {
			byPurchase[p.ID] = p
		}
		byLot := entriesByLot(entries)
		withdrawalRequests, err := tx.ListWithdrawalRequests(in.UserID)
		if err != nil {
			return err
		}
		heldPurchases := activeWithdrawalPurchases(withdrawalRequests)
		sort.Slice(lots, func(i, j int) bool {
			if !lots[i].ExpiresAt.Equal(lots[j].ExpiresAt) {
				return lots[i].ExpiresAt.Before(lots[j].ExpiresAt)
			}
			if !lots[i].CreatedAt.Equal(lots[j].CreatedAt) {
				return lots[i].CreatedAt.Before(lots[j].CreatedAt)
			}
			return lots[i].ID < lots[j].ID
		})
		for _, lot := range lots {
			if !domain.CreditLotEligibleForMarket(lot, req.MarketID) {
				continue
			}
			if lot.PurchaseID != nil && heldPurchases[*lot.PurchaseID] {
				continue
			}
			var purchase *domain.Purchase
			if lot.PurchaseID != nil {
				if p, ok := byPurchase[*lot.PurchaseID]; ok {
					purchase = &p
				}
			}
			available, _, state := lotState(lot, purchase, byLot[lot.ID], now)
			if state != "active" || available < 1 {
				continue
			}
			reservation := domain.CreditReservation{
				ID: domain.NewCreditReservationID(), UserID: in.UserID, LotID: lot.ID,
				RequestID: in.RequestID, CallID: in.CallID, Credits: 1, State: domain.ReservationReserved,
				IdempotencyKey: in.IdempotencyKey, ReservedAt: now,
			}
			if err := tx.InsertReservation(reservation); err != nil {
				return err
			}
			entry := domain.CreditLedgerEntry{
				ID: domain.NewCreditLedgerEntryID(), UserID: in.UserID, LotID: lot.ID,
				PurchaseID: lot.PurchaseID, ReservationID: &reservation.ID,
				RequestID: &reservation.RequestID, CallID: in.CallID, Kind: domain.CreditReserve, Credits: 1,
				Actor: in.Actor, Reason: in.Reason,
				IdempotencyKey: "reserve:" + string(reservation.ID), CreatedAt: now,
			}
			if err := tx.InsertLedger(entry); err != nil {
				return err
			}
			out = reservation
			return nil
		}
		return ports.ErrInsufficientCredits
	})
	return out, err
}

// WithUserLock runs fn under the same per-user lock/transaction that serializes credit
// writes. Callers use it to make a product-state transition (for example owner cancel)
// atomic with respect to Reserve's eligibility recheck.
func (s *Service) WithUserLock(ctx context.Context, userID domain.UserID, fn func() error) error {
	if s == nil || s.Store == nil || fn == nil {
		return ports.ErrInvalidInput
	}
	return s.Store.WithUserLock(ctx, userID, func(ports.CreditTx) error { return fn() })
}

// WithCreditTx runs fn with the per-user lock/transaction and the live CreditTx. The
// calls finalization path uses it to make the cancel fence, credit decision and final
// request write one serialized operation against owner cancellation.
func (s *Service) WithCreditTx(ctx context.Context, userID domain.UserID, fn func(ports.CreditTx) error) error {
	if s == nil || s.Store == nil || fn == nil {
		return ports.ErrInvalidInput
	}
	return s.Store.WithUserLock(ctx, userID, fn)
}

// ReleaseOutstandingForRequest releases every still-reserved credit for one request. It
// is idempotent and exists for the pre-dial cancel/recovery fence; scheduling itself
// always releases the reservation it received from Reserve.
func (s *Service) ReleaseOutstandingForRequest(ctx context.Context, userID domain.UserID,
	requestID domain.CallRequestID, actor, reason string) error {
	if s == nil || s.Store == nil || userID == "" || requestID == "" ||
		strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return ports.ErrInvalidInput
	}
	var ids []domain.CreditReservationID
	err := s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		reservations, err := tx.ListReservations(userID)
		if err != nil {
			return err
		}
		for _, r := range reservations {
			if r.RequestID == requestID && r.State == domain.ReservationReserved {
				ids = append(ids, r.ID)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err := s.Release(ctx, ReleaseInput{
			UserID: userID, ReservationID: id, Actor: actor, Reason: reason,
			IdempotencyKey: "call-cancel-release:" + string(id),
		}); err != nil && !errors.Is(err, ports.ErrReservationState) {
			return err
		}
	}
	return nil
}

// RequestCreditUsage returns the number of reserved and consumed credits for one
// owner request, derived from existing reservations. It is additive read-only support
// for the calls scheduler's max-spend and candidate decisions.
func (s *Service) RequestCreditUsage(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) (reserved, consumed int, err error) {
	err = s.Store.WithUserLock(ctx, userID, func(tx ports.CreditTx) error {
		reserved, consumed, err = s.RequestCreditUsageTx(tx, userID, requestID)
		return err
	})
	return reserved, consumed, err
}

// RequestCreditUsageTx computes the same usage from an already-locked transaction.
func (s *Service) RequestCreditUsageTx(tx ports.CreditTx, userID domain.UserID, requestID domain.CallRequestID) (reserved, consumed int, err error) {
	reservations, err := tx.ListReservations(userID)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range reservations {
		if r.RequestID != requestID {
			continue
		}
		switch r.State {
		case domain.ReservationReserved:
			reserved += r.Credits
		case domain.ReservationConsumed:
			consumed += r.Credits
		}
	}
	return reserved, consumed, nil
}

// Consume marks an outstanding reservation consumed. Consuming an already consumed
// reservation is idempotent and never appends a second consume entry.
func (s *Service) Consume(ctx context.Context, in ConsumeInput) (domain.CreditReservation, error) {
	var out domain.CreditReservation
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		var err error
		out, err = s.ConsumeTx(ctx, tx, in)
		return err
	})
	return out, err
}

// ConsumeTx marks a reservation consumed inside an existing user-lock transaction.
func (s *Service) ConsumeTx(ctx context.Context, tx ports.CreditTx, in ConsumeInput) (domain.CreditReservation, error) {
	if in.UserID == "" || in.ReservationID == "" {
		return domain.CreditReservation{}, ports.ErrInvalidInput
	}
	if err := requireAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.CreditReservation{}, err
	}
	now := s.now()
	res, err := tx.GetReservation(in.ReservationID)
	if err != nil {
		return domain.CreditReservation{}, err
	}
	if res.State == domain.ReservationConsumed {
		return res, nil
	}
	if res.State != domain.ReservationReserved {
		return domain.CreditReservation{}, ports.ErrReservationState
	}
	res.State = domain.ReservationConsumed
	res.ConsumedAt = &now
	if in.CallID != nil {
		res.CallID = in.CallID
	}
	if err := tx.UpdateReservation(res); err != nil {
		return domain.CreditReservation{}, err
	}
	entry := domain.CreditLedgerEntry{
		ID: domain.NewCreditLedgerEntryID(), UserID: in.UserID, LotID: res.LotID,
		ReservationID: &res.ID, RequestID: &res.RequestID, CallID: res.CallID,
		Kind: domain.CreditConsume, Credits: res.Credits,
		Actor: in.Actor, Reason: in.Reason,
		IdempotencyKey: "consume:" + string(res.ID), CreatedAt: now,
	}
	if err := tx.InsertLedger(entry); err != nil {
		return domain.CreditReservation{}, err
	}
	return res, nil
}

// Release returns an outstanding reservation's credit. A release after lot expiry or a
// full refund/lost chargeback appends a paired expire entry so the credit never becomes
// available again.
func (s *Service) Release(ctx context.Context, in ReleaseInput) (domain.CreditReservation, error) {
	var out domain.CreditReservation
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		var err error
		out, err = s.ReleaseTx(ctx, tx, in)
		return err
	})
	return out, err
}

// ReleaseTx returns a reservation inside an existing user-lock transaction.
func (s *Service) ReleaseTx(ctx context.Context, tx ports.CreditTx, in ReleaseInput) (domain.CreditReservation, error) {
	if in.UserID == "" || in.ReservationID == "" {
		return domain.CreditReservation{}, ports.ErrInvalidInput
	}
	if err := requireAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.CreditReservation{}, err
	}
	now := s.now()
	res, err := tx.GetReservation(in.ReservationID)
	if err != nil {
		return domain.CreditReservation{}, err
	}
	if res.State == domain.ReservationReleased {
		return res, nil
	}
	if res.State != domain.ReservationReserved {
		return domain.CreditReservation{}, ports.ErrReservationState
	}
	lot, err := tx.GetLot(res.LotID)
	if err != nil {
		return domain.CreditReservation{}, err
	}
	active := now.Before(lot.ExpiresAt)
	if active && lot.PurchaseID != nil {
		if p, err := tx.GetPurchase(*lot.PurchaseID); err == nil {
			if p.Status == domain.PurchaseRefunded || p.Status == domain.PurchaseChargebackLost {
				active = false
			}
		} else if !errors.Is(err, ports.ErrNotFound) {
			return domain.CreditReservation{}, err
		}
	}
	res.State = domain.ReservationReleased
	res.ReleasedAt = &now
	res.ReleaseReason = in.Reason
	if err := tx.UpdateReservation(res); err != nil {
		return domain.CreditReservation{}, err
	}
	releaseEntry := domain.CreditLedgerEntry{
		ID: domain.NewCreditLedgerEntryID(), UserID: in.UserID, LotID: res.LotID,
		PurchaseID: lot.PurchaseID, ReservationID: &res.ID, RequestID: &res.RequestID,
		Kind: domain.CreditRelease, Credits: res.Credits,
		Actor: in.Actor, Reason: in.Reason,
		IdempotencyKey: "release:" + string(res.ID), CreatedAt: now,
	}
	if err := tx.InsertLedger(releaseEntry); err != nil {
		return domain.CreditReservation{}, err
	}
	if !active {
		expireEntry := domain.CreditLedgerEntry{
			ID: domain.NewCreditLedgerEntryID(), UserID: in.UserID, LotID: res.LotID,
			PurchaseID: lot.PurchaseID, ReservationID: &res.ID, RequestID: &res.RequestID,
			Kind: domain.CreditExpire, Credits: res.Credits,
			Actor: in.Actor, Reason: "released credit is not available: " + in.Reason,
			IdempotencyKey: "release_expire:" + string(res.ID), CreatedAt: now,
		}
		if err := tx.InsertLedger(expireEntry); err != nil {
			return domain.CreditReservation{}, err
		}
	}
	return res, nil
}

// GrantAdmin creates an admin/pilot lot with explicit expiry and audit fields.
func (s *Service) GrantAdmin(ctx context.Context, in AdminGrantInput) (domain.CreditLot, error) {
	if in.UserID == "" || in.Credits <= 0 || strings.TrimSpace(in.MarketID) == "" ||
		strings.TrimSpace(in.MarketTimezone) == "" || in.ExpiresAt.IsZero() ||
		in.MarketID == domain.PromoGlobalMarketID {
		return domain.CreditLot{}, ports.ErrInvalidInput
	}
	if err := requireAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.CreditLot{}, err
	}
	if _, err := time.LoadLocation(in.MarketTimezone); err != nil {
		return domain.CreditLot{}, ports.ErrInvalidInput
	}
	now := s.now()
	if !in.ExpiresAt.After(now) {
		return domain.CreditLot{}, ports.ErrInvalidInput
	}
	var out domain.CreditLot
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		key := "admin_grant:" + in.IdempotencyKey
		if entry, ok, err := tx.FindLedgerByIdempotencyKey(key); err != nil {
			return err
		} else if ok {
			lot, err := tx.GetLot(entry.LotID)
			if err != nil {
				return err
			}
			out = lot
			return nil
		}
		lot := domain.CreditLot{
			ID: domain.NewCreditLotID(), UserID: in.UserID, Source: domain.CreditLotAdminGrant,
			OfferID: in.OfferID, OfferVersion: in.OfferVersion,
			MarketID: in.MarketID, MarketTimezone: in.MarketTimezone,
			CreditsGranted: in.Credits, ExpiresAt: in.ExpiresAt.UTC(),
			GrantedBy: in.Actor, GrantReason: in.Reason, CreatedAt: now,
		}
		if err := tx.InsertLot(lot); err != nil {
			return err
		}
		entry := domain.CreditLedgerEntry{
			ID: domain.NewCreditLedgerEntryID(), UserID: in.UserID, LotID: lot.ID,
			Kind: domain.CreditGrant, Credits: in.Credits,
			Actor: in.Actor, Reason: in.Reason, IdempotencyKey: key, CreatedAt: now,
		}
		if err := tx.InsertLedger(entry); err != nil {
			return err
		}
		out = lot
		return nil
	})
	return out, err
}

// Adjust applies an operator signed correction to available credits on an active,
// non-refunded lot. It never makes available negative and never revives a dead lot.
func (s *Service) Adjust(ctx context.Context, in AdjustInput) (domain.CreditLedgerEntry, error) {
	if in.UserID == "" || in.LotID == "" || in.Credits == 0 {
		return domain.CreditLedgerEntry{}, ports.ErrInvalidInput
	}
	if err := requireAudit(in.Actor, in.Reason, in.IdempotencyKey); err != nil {
		return domain.CreditLedgerEntry{}, err
	}
	var out domain.CreditLedgerEntry
	now := s.now()
	err := s.Store.WithUserLock(ctx, in.UserID, func(tx ports.CreditTx) error {
		key := "adjust:" + in.IdempotencyKey
		if entry, ok, err := tx.FindLedgerByIdempotencyKey(key); err != nil {
			return err
		} else if ok {
			out = entry
			return nil
		}
		lot, err := tx.GetLot(in.LotID)
		if err != nil {
			return err
		}
		if !now.Before(lot.ExpiresAt) {
			return ports.ErrLotNotActive
		}
		if lot.PurchaseID != nil {
			p, err := tx.GetPurchase(*lot.PurchaseID)
			if err != nil {
				return err
			}
			if p.Status == domain.PurchaseRefunded || p.Status == domain.PurchaseChargebackLost {
				return ports.ErrLotNotActive
			}
		}
		entries, err := tx.ListLedger(in.UserID)
		if err != nil {
			return err
		}
		available := rawAvailable(entriesByLot(entries)[lot.ID])
		if available+in.Credits < 0 {
			return ports.ErrInsufficientCredits
		}
		entry := domain.CreditLedgerEntry{
			ID: domain.NewCreditLedgerEntryID(), UserID: in.UserID, LotID: lot.ID,
			PurchaseID: lot.PurchaseID, Kind: domain.CreditAdjustment, Credits: in.Credits,
			Actor: in.Actor, Reason: in.Reason, IdempotencyKey: key, CreatedAt: now,
		}
		if err := tx.InsertLedger(entry); err != nil {
			return err
		}
		out = entry
		return nil
	})
	return out, err
}

// expiringValidity is kept here so the lot creation path has one place to compute the
// Stage 1 exclusive UTC expiry from the provider paid-event instant.
func expiringValidity(paidAt time.Time, marketTimezone string, validityMonths int) (time.Time, error) {
	return validity.ExpiresAt(paidAt, marketTimezone, validityMonths)
}
