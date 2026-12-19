package local

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// creditState is the local development/e2e equivalent of migration 0006. The local
// store is not a production system of record; it keeps the same uniqueness/idempotency
// and owner rules for tests and single-process development.
type creditState struct {
	Purchases    map[domain.PurchaseID]domain.Purchase                   `json:"purchases"`
	Lots         map[domain.CreditLotID]domain.CreditLot                 `json:"lots"`
	Ledger       map[domain.CreditLedgerEntryID]domain.CreditLedgerEntry `json:"ledger"`
	Reservations map[domain.CreditReservationID]domain.CreditReservation `json:"reservations"`
	Events       map[string]domain.ProcessedStripeEvent                  `json:"events"`
}

func emptyCreditState() *creditState {
	return &creditState{
		Purchases:    map[domain.PurchaseID]domain.Purchase{},
		Lots:         map[domain.CreditLotID]domain.CreditLot{},
		Ledger:       map[domain.CreditLedgerEntryID]domain.CreditLedgerEntry{},
		Reservations: map[domain.CreditReservationID]domain.CreditReservation{},
		Events:       map[string]domain.ProcessedStripeEvent{},
	}
}

func (s *Store) creditPath() string { return filepath.Join(s.dir, "credits", "state.json") }

func (s *Store) loadCreditState() (*creditState, error) {
	data, err := os.ReadFile(s.creditPath())
	if err != nil {
		if os.IsNotExist(err) {
			return emptyCreditState(), nil
		}
		return nil, fmt.Errorf("local credits: read state: %w", err)
	}
	state := emptyCreditState()
	if len(data) > 0 {
		if err := json.Unmarshal(data, state); err != nil {
			return nil, fmt.Errorf("local credits: decode state: %w", err)
		}
	}
	if state.Purchases == nil {
		state.Purchases = map[domain.PurchaseID]domain.Purchase{}
	}
	if state.Lots == nil {
		state.Lots = map[domain.CreditLotID]domain.CreditLot{}
	}
	if state.Ledger == nil {
		state.Ledger = map[domain.CreditLedgerEntryID]domain.CreditLedgerEntry{}
	}
	if state.Reservations == nil {
		state.Reservations = map[domain.CreditReservationID]domain.CreditReservation{}
	}
	if state.Events == nil {
		state.Events = map[string]domain.ProcessedStripeEvent{}
	}
	for id, purchase := range state.Purchases {
		if purchase.Mode == "" {
			// Local records written before live mode existed are test records.
			purchase.Mode = domain.PaymentModeTest
			state.Purchases[id] = purchase
		} else if !purchase.Mode.Stamped() {
			return nil, fmt.Errorf("local credits: purchase %s has invalid mode %q", id, purchase.Mode)
		}
	}
	return state, nil
}

func (s *Store) saveCreditState(state *creditState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local credits: encode state: %w", err)
	}
	return writeAtomic(s.creditPath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func sortPurchasesNewest(purchases []domain.Purchase) {
	sort.SliceStable(purchases, func(i, j int) bool {
		if !purchases[i].CreatedAt.Equal(purchases[j].CreatedAt) {
			return purchases[i].CreatedAt.After(purchases[j].CreatedAt)
		}
		return purchases[i].ID > purchases[j].ID
	})
}

func sortLedgerNewest(entries []domain.CreditLedgerEntry) {
	sort.SliceStable(entries, func(i, j int) bool {
		if !entries[i].CreatedAt.Equal(entries[j].CreatedAt) {
			return entries[i].CreatedAt.After(entries[j].CreatedAt)
		}
		return entries[i].ID > entries[j].ID
	})
}

// WithUserLock serializes all credit writes for this local store. The locked state is
// persisted only when fn succeeds.
func (s *Store) WithUserLock(ctx context.Context, userID domain.UserID, fn func(ports.CreditTx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return err
	}
	tx := &localCreditTx{state: state, userID: userID, ctx: ctx}
	if err := fn(tx); err != nil {
		return err
	}
	return s.saveCreditState(state)
}

func (s *Store) GetPurchase(ctx context.Context, userID domain.UserID, id domain.PurchaseID) (domain.Purchase, error) {
	if err := ctx.Err(); err != nil {
		return domain.Purchase{}, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return domain.Purchase{}, err
	}
	p, ok := state.Purchases[id]
	if !ok || p.UserID != userID {
		return domain.Purchase{}, fmt.Errorf("local credits: purchase %s: %w", id, ports.ErrNotFound)
	}
	return p, nil
}

func (s *Store) GetPurchaseByID(ctx context.Context, id domain.PurchaseID) (domain.Purchase, error) {
	if err := ctx.Err(); err != nil {
		return domain.Purchase{}, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return domain.Purchase{}, err
	}
	p, ok := state.Purchases[id]
	if !ok {
		return domain.Purchase{}, fmt.Errorf("local credits: purchase %s: %w", id, ports.ErrNotFound)
	}
	return p, nil
}

func (s *Store) GetPurchaseByIdempotencyKey(ctx context.Context, userID domain.UserID, key string) (domain.Purchase, error) {
	if err := ctx.Err(); err != nil {
		return domain.Purchase{}, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return domain.Purchase{}, err
	}
	for _, p := range state.Purchases {
		if p.UserID == userID && p.IdempotencyKey == key {
			return p, nil
		}
	}
	return domain.Purchase{}, fmt.Errorf("local credits: purchase idempotency key: %w", ports.ErrNotFound)
}

func (s *Store) GetPurchaseBySessionID(ctx context.Context, sessionID string) (domain.Purchase, error) {
	if err := ctx.Err(); err != nil {
		return domain.Purchase{}, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return domain.Purchase{}, err
	}
	for _, p := range state.Purchases {
		if sessionID != "" && p.StripeCheckoutSessionID == sessionID {
			return p, nil
		}
	}
	return domain.Purchase{}, fmt.Errorf("local credits: purchase session: %w", ports.ErrNotFound)
}

func (s *Store) GetPurchaseByPaymentIntentID(ctx context.Context, paymentIntentID string) (domain.Purchase, error) {
	if err := ctx.Err(); err != nil {
		return domain.Purchase{}, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return domain.Purchase{}, err
	}
	for _, p := range state.Purchases {
		if paymentIntentID != "" && p.StripePaymentIntentID == paymentIntentID {
			return p, nil
		}
	}
	return domain.Purchase{}, fmt.Errorf("local credits: purchase payment intent: %w", ports.ErrNotFound)
}

func (s *Store) ListPurchases(ctx context.Context, userID domain.UserID) ([]domain.Purchase, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Purchase, 0)
	for _, p := range state.Purchases {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	sortPurchasesNewest(out)
	return out, nil
}

func (s *Store) ListAllPurchases(ctx context.Context) ([]domain.Purchase, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.Purchase, 0, len(state.Purchases))
	for _, p := range state.Purchases {
		out = append(out, p)
	}
	sortPurchasesNewest(out)
	return out, nil
}

// ListAllLots returns every credit lot for the read-only operator report. It is not
// an owner projection and is never exposed over HTTP.
func (s *Store) ListAllLots(ctx context.Context) ([]domain.CreditLot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.CreditLot, 0, len(state.Lots))
	for _, lot := range state.Lots {
		out = append(out, lot)
	}
	return out, nil
}

// ListAllLedger returns every ledger entry for the read-only operator report.
func (s *Store) ListAllLedger(ctx context.Context) ([]domain.CreditLedgerEntry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.CreditLedgerEntry, 0, len(state.Ledger))
	for _, entry := range state.Ledger {
		out = append(out, entry)
	}
	return out, nil
}

func (s *Store) GetReservation(ctx context.Context, userID domain.UserID, id domain.CreditReservationID) (domain.CreditReservation, error) {
	if err := ctx.Err(); err != nil {
		return domain.CreditReservation{}, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return domain.CreditReservation{}, err
	}
	r, ok := state.Reservations[id]
	if !ok || r.UserID != userID {
		return domain.CreditReservation{}, fmt.Errorf("local credits: reservation %s: %w", id, ports.ErrNotFound)
	}
	return r, nil
}

func (s *Store) GetStripeEvent(ctx context.Context, eventID string) (domain.ProcessedStripeEvent, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.ProcessedStripeEvent{}, false, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return domain.ProcessedStripeEvent{}, false, err
	}
	ev, ok := state.Events[eventID]
	return ev, ok, nil
}

func (s *Store) ListUserIDsWithDueLots(ctx context.Context, now time.Time) ([]domain.UserID, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return nil, err
	}
	seen := map[domain.UserID]struct{}{}
	for _, lot := range state.Lots {
		if !now.Before(lot.ExpiresAt) {
			seen[lot.UserID] = struct{}{}
		}
	}
	out := make([]domain.UserID, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

type localCreditTx struct {
	state  *creditState
	userID domain.UserID
	ctx    context.Context
}

func (t *localCreditTx) GetPurchase(id domain.PurchaseID) (domain.Purchase, error) {
	p, ok := t.state.Purchases[id]
	if !ok || p.UserID != t.userID {
		return domain.Purchase{}, fmt.Errorf("local credits: purchase %s: %w", id, ports.ErrNotFound)
	}
	return p, nil
}

func (t *localCreditTx) FindPurchaseByIdempotencyKey(userID domain.UserID, key string) (domain.Purchase, bool, error) {
	for _, p := range t.state.Purchases {
		if p.UserID == userID && p.IdempotencyKey == key {
			return p, true, nil
		}
	}
	return domain.Purchase{}, false, nil
}

func (t *localCreditTx) ListPurchases(userID domain.UserID) ([]domain.Purchase, error) {
	out := make([]domain.Purchase, 0)
	for _, p := range t.state.Purchases {
		if p.UserID == userID {
			out = append(out, p)
		}
	}
	sortPurchasesNewest(out)
	return out, nil
}

func (t *localCreditTx) InsertPurchase(p domain.Purchase) error {
	if !p.Mode.Stamped() {
		return fmt.Errorf("local credits: purchase %s: %w", p.ID, ports.ErrInvalidInput)
	}
	if _, ok := t.state.Purchases[p.ID]; ok {
		return fmt.Errorf("local credits: purchase %s: %w", p.ID, ports.ErrConflict)
	}
	for _, existing := range t.state.Purchases {
		if existing.UserID == p.UserID && existing.IdempotencyKey == p.IdempotencyKey {
			return fmt.Errorf("local credits: purchase idempotency: %w", ports.ErrConflict)
		}
	}
	t.state.Purchases[p.ID] = p
	return nil
}

func (t *localCreditTx) UpdatePurchase(p domain.Purchase) error {
	existing, ok := t.state.Purchases[p.ID]
	if !ok || existing.UserID != t.userID {
		return fmt.Errorf("local credits: purchase %s: %w", p.ID, ports.ErrNotFound)
	}
	if !p.Mode.Stamped() {
		return fmt.Errorf("local credits: purchase %s: %w", p.ID, ports.ErrInvalidInput)
	}
	t.state.Purchases[p.ID] = p
	return nil
}

func (t *localCreditTx) FindPurchaseBySessionID(sessionID string) (domain.Purchase, bool, error) {
	for _, p := range t.state.Purchases {
		if p.UserID == t.userID && sessionID != "" && p.StripeCheckoutSessionID == sessionID {
			return p, true, nil
		}
	}
	return domain.Purchase{}, false, nil
}

func (t *localCreditTx) FindPurchaseByPaymentIntentID(paymentIntentID string) (domain.Purchase, bool, error) {
	for _, p := range t.state.Purchases {
		if p.UserID == t.userID && paymentIntentID != "" && p.StripePaymentIntentID == paymentIntentID {
			return p, true, nil
		}
	}
	return domain.Purchase{}, false, nil
}

func (t *localCreditTx) GetLot(id domain.CreditLotID) (domain.CreditLot, error) {
	lot, ok := t.state.Lots[id]
	if !ok || lot.UserID != t.userID {
		return domain.CreditLot{}, fmt.Errorf("local credits: lot %s: %w", id, ports.ErrNotFound)
	}
	return lot, nil
}

func (t *localCreditTx) FindLotByPurchaseID(purchaseID domain.PurchaseID) (domain.CreditLot, bool, error) {
	for _, lot := range t.state.Lots {
		if lot.PurchaseID != nil && *lot.PurchaseID == purchaseID {
			return lot, true, nil
		}
	}
	return domain.CreditLot{}, false, nil
}

func (t *localCreditTx) ListLots(userID domain.UserID) ([]domain.CreditLot, error) {
	out := make([]domain.CreditLot, 0)
	for _, lot := range t.state.Lots {
		if lot.UserID == userID {
			out = append(out, lot)
		}
	}
	return out, nil
}

func (t *localCreditTx) InsertLot(lot domain.CreditLot) error {
	if _, ok := t.state.Lots[lot.ID]; ok {
		return fmt.Errorf("local credits: lot %s: %w", lot.ID, ports.ErrConflict)
	}
	if lot.PurchaseID != nil {
		for _, existing := range t.state.Lots {
			if existing.PurchaseID != nil && *existing.PurchaseID == *lot.PurchaseID {
				return fmt.Errorf("local credits: lot purchase %s: %w", *lot.PurchaseID, ports.ErrConflict)
			}
		}
	}
	t.state.Lots[lot.ID] = lot
	return nil
}

func (t *localCreditTx) ListLedger(userID domain.UserID) ([]domain.CreditLedgerEntry, error) {
	out := make([]domain.CreditLedgerEntry, 0)
	for _, e := range t.state.Ledger {
		if e.UserID == userID {
			out = append(out, e)
		}
	}
	sortLedgerNewest(out)
	return out, nil
}

func (t *localCreditTx) FindLedgerByIdempotencyKey(key string) (domain.CreditLedgerEntry, bool, error) {
	for _, e := range t.state.Ledger {
		if e.IdempotencyKey == key {
			return e, true, nil
		}
	}
	return domain.CreditLedgerEntry{}, false, nil
}

func (t *localCreditTx) InsertLedger(entry domain.CreditLedgerEntry) error {
	if _, ok := t.state.Ledger[entry.ID]; ok {
		return fmt.Errorf("local credits: ledger %s: %w", entry.ID, ports.ErrConflict)
	}
	for _, existing := range t.state.Ledger {
		if existing.IdempotencyKey == entry.IdempotencyKey {
			return fmt.Errorf("local credits: ledger idempotency: %w", ports.ErrConflict)
		}
	}
	t.state.Ledger[entry.ID] = entry
	return nil
}

func (t *localCreditTx) GetReservation(id domain.CreditReservationID) (domain.CreditReservation, error) {
	r, ok := t.state.Reservations[id]
	if !ok || r.UserID != t.userID {
		return domain.CreditReservation{}, fmt.Errorf("local credits: reservation %s: %w", id, ports.ErrNotFound)
	}
	return r, nil
}

func (t *localCreditTx) FindReservationByIdempotencyKey(userID domain.UserID, key string) (domain.CreditReservation, bool, error) {
	for _, r := range t.state.Reservations {
		if r.UserID == userID && r.IdempotencyKey == key {
			return r, true, nil
		}
	}
	return domain.CreditReservation{}, false, nil
}

func (t *localCreditTx) ListReservations(userID domain.UserID) ([]domain.CreditReservation, error) {
	out := make([]domain.CreditReservation, 0)
	for _, r := range t.state.Reservations {
		if r.UserID == userID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (t *localCreditTx) InsertReservation(r domain.CreditReservation) error {
	if _, ok := t.state.Reservations[r.ID]; ok {
		return fmt.Errorf("local credits: reservation %s: %w", r.ID, ports.ErrConflict)
	}
	for _, existing := range t.state.Reservations {
		if existing.IdempotencyKey == r.IdempotencyKey {
			return fmt.Errorf("local credits: reservation idempotency: %w", ports.ErrConflict)
		}
	}
	t.state.Reservations[r.ID] = r
	return nil
}

func (t *localCreditTx) UpdateReservation(r domain.CreditReservation) error {
	existing, ok := t.state.Reservations[r.ID]
	if !ok || existing.UserID != t.userID {
		return fmt.Errorf("local credits: reservation %s: %w", r.ID, ports.ErrNotFound)
	}
	t.state.Reservations[r.ID] = r
	return nil
}

func (t *localCreditTx) FindStripeEvent(eventID string) (domain.ProcessedStripeEvent, bool, error) {
	ev, ok := t.state.Events[eventID]
	return ev, ok, nil
}

func (t *localCreditTx) InsertStripeEvent(event domain.ProcessedStripeEvent) error {
	if _, ok := t.state.Events[event.EventID]; ok {
		return fmt.Errorf("local credits: stripe event %s: %w", event.EventID, ports.ErrConflict)
	}
	t.state.Events[event.EventID] = event
	return nil
}

var _ ports.CreditStore = (*Store)(nil)
