package local

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type promoState struct {
	PromoCodes  map[string]domain.PromoCode           `json:"promo_codes"`
	Activations map[string]domain.PromoCodeActivation `json:"activations,omitempty"`
}

func emptyPromoState() *promoState {
	return &promoState{
		PromoCodes:  map[string]domain.PromoCode{},
		Activations: map[string]domain.PromoCodeActivation{},
	}
}

func promoActivationKey(promoID string, userID domain.UserID) string {
	return promoID + "\x00" + string(userID)
}

func (s *Store) promoStatePath() string { return filepath.Join(s.dir, "promo", "state.json") }

func (s *Store) loadPromoState() (*promoState, error) {
	data, err := os.ReadFile(s.promoStatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return emptyPromoState(), nil
		}
		return nil, fmt.Errorf("local promo: read state: %w", err)
	}
	state := emptyPromoState()
	if len(data) > 0 {
		if err := json.Unmarshal(data, state); err != nil {
			return nil, fmt.Errorf("local promo: decode state: %w", err)
		}
	}
	if state.PromoCodes == nil {
		state.PromoCodes = map[string]domain.PromoCode{}
	}
	if state.Activations == nil {
		state.Activations = map[string]domain.PromoCodeActivation{}
	}
	return state, nil
}

func (s *Store) savePromoState(state *promoState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local promo: encode state: %w", err)
	}
	return writeAtomic(s.promoStatePath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// CreatePromoCode inserts the promo and appends its audit row under the existing support
// lock, the single-process approximation of the Postgres transaction. A duplicate code
// writes neither row; an audit failure removes the just-written promo.
func (s *Store) CreatePromoCode(ctx context.Context, promo domain.PromoCode, audit domain.OperatorAuditEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if promo.ID == "" || promo.Code == "" || promo.Points <= 0 || promo.ActivationLimit <= 0 ||
		promo.ActivationsUsed < 0 || promo.ActivationsUsed > promo.ActivationLimit ||
		promo.CreatedBy == "" || promo.ActivateBefore.IsZero() || promo.CreatedAt.IsZero() {
		return ports.ErrInvalidInput
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadPromoState()
	if err != nil {
		return err
	}
	for _, existing := range state.PromoCodes {
		if existing.Code == promo.Code {
			return ports.ErrConflict
		}
	}
	if _, exists := state.PromoCodes[promo.ID]; exists {
		return ports.ErrConflict
	}
	state.PromoCodes[promo.ID] = promo
	if err := s.savePromoState(state); err != nil {
		return err
	}
	if err := s.appendOperatorAuditLocked(audit); err != nil {
		delete(state.PromoCodes, promo.ID)
		if rollbackErr := s.savePromoState(state); rollbackErr != nil {
			return fmt.Errorf("local promo: append audit: %v; rollback promo: %w", err, rollbackErr)
		}
		return err
	}
	return nil
}

// ListPromoCodes returns newest-first promo codes with a stable cursor. It mirrors the
// Postgres ordering and never exposes activation rows.
func (s *Store) ListPromoCodes(ctx context.Context, limit int, cursor string) ([]domain.PromoCode, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 25
	}
	var cursorAt time.Time
	var cursorID string
	if cursor != "" {
		i := strings.Index(cursor, ":")
		if i <= 0 {
			return nil, "", ports.ErrInvalidInput
		}
		nanos, err := strconv.ParseInt(cursor[:i], 10, 64)
		if err != nil {
			return nil, "", ports.ErrInvalidInput
		}
		cursorAt, cursorID = time.Unix(0, nanos).UTC(), cursor[i+1:]
	}
	s.supportMu.RLock()
	state, err := s.loadPromoState()
	s.supportMu.RUnlock()
	if err != nil {
		return nil, "", err
	}
	out := make([]domain.PromoCode, 0, len(state.PromoCodes))
	for _, promo := range state.PromoCodes {
		if cursor != "" {
			if promo.CreatedAt.After(cursorAt) ||
				(promo.CreatedAt.Equal(cursorAt) && promo.ID >= cursorID) {
				continue
			}
		}
		out = append(out, promo)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = strconv.FormatInt(last.CreatedAt.UnixNano(), 10) + ":" + last.ID
	}
	return out, next, nil
}

// RedeemPromo is the local single-process approximation of the Postgres redemption
// transaction. It holds the existing support and credit locks and persists only when the
// whole grant succeeds; a failed later write restores the prior state files.
func (s *Store) RedeemPromo(ctx context.Context, in ports.PromoRedemptionRequest) (ports.PromoRedemptionResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	if in.UserID == "" || in.Code == "" || in.Now == nil || in.Build == nil {
		return ports.PromoRedemptionResult{}, ports.ErrInvalidInput
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	promoState, err := s.loadPromoState()
	if err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	creditState, err := s.loadCreditState()
	if err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	oldPromo, err := json.Marshal(promoState)
	if err != nil {
		return ports.PromoRedemptionResult{}, fmt.Errorf("local promo: snapshot state: %w", err)
	}
	oldCredit, err := json.Marshal(creditState)
	if err != nil {
		return ports.PromoRedemptionResult{}, fmt.Errorf("local credits: snapshot state: %w", err)
	}

	var promo domain.PromoCode
	found := false
	for _, candidate := range promoState.PromoCodes {
		if candidate.Code == in.Code {
			promo, found = candidate, true
			break
		}
	}
	if !found {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeInvalid
	}
	if _, ok := promoState.Activations[promoActivationKey(promo.ID, in.UserID)]; ok {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
	}
	key := domain.PromoActivationLedgerKey(promo.ID, in.UserID)
	for _, entry := range creditState.Ledger {
		if entry.IdempotencyKey == key {
			return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
		}
	}
	now := in.Now().UTC()
	if !domain.PromoActivationOpen(promo.ActivateBefore, now) {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeExpired
	}
	if promo.ActivationsUsed >= promo.ActivationLimit {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeExhausted
	}
	promo.ActivationsUsed++
	promoState.PromoCodes[promo.ID] = promo
	plan, err := in.Build(now, promo)
	if err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	if !promoRedemptionPlanMatches(in.UserID, promo.ID, key, plan) {
		return ports.PromoRedemptionResult{}, ports.ErrInvalidInput
	}
	if _, ok := creditState.Lots[plan.Lot.ID]; ok {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
	}
	if _, ok := creditState.Ledger[plan.Ledger.ID]; ok {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
	}
	for _, entry := range creditState.Ledger {
		if entry.IdempotencyKey == plan.Ledger.IdempotencyKey {
			return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
		}
	}
	if _, ok := promoState.Activations[promoActivationKey(plan.Activation.PromoCodeID, plan.Activation.UserID)]; ok {
		return ports.PromoRedemptionResult{}, ports.ErrPromoCodeAlreadyActivated
	}
	creditState.Lots[plan.Lot.ID] = plan.Lot
	creditState.Ledger[plan.Ledger.ID] = plan.Ledger
	promoState.Activations[promoActivationKey(promo.ID, in.UserID)] = plan.Activation

	if err := s.saveCreditState(creditState); err != nil {
		return ports.PromoRedemptionResult{}, err
	}
	if err := s.savePromoState(promoState); err != nil {
		if restoreErr := s.restoreCreditStateBytes(oldCredit); restoreErr != nil {
			return ports.PromoRedemptionResult{}, fmt.Errorf("local promo: save promo: %v; restore credit: %w", err, restoreErr)
		}
		return ports.PromoRedemptionResult{}, err
	}
	if err := s.appendOperatorAuditLocked(plan.Audit); err != nil {
		restorePromoErr := s.restorePromoStateBytes(oldPromo)
		restoreCreditErr := s.restoreCreditStateBytes(oldCredit)
		if restorePromoErr != nil || restoreCreditErr != nil {
			return ports.PromoRedemptionResult{}, fmt.Errorf("local promo: append audit: %v; restore promo: %v; restore credit: %v",
				err, restorePromoErr, restoreCreditErr)
		}
		return ports.PromoRedemptionResult{}, err
	}
	return ports.PromoRedemptionResult{Promo: promo, Plan: plan}, nil
}

func (s *Store) restoreCreditStateBytes(data []byte) error {
	return writeAtomic(s.creditPath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func (s *Store) restorePromoStateBytes(data []byte) error {
	return writeAtomic(s.promoStatePath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

func promoRedemptionPlanMatches(userID domain.UserID, promoID, key string, plan ports.PromoRedemptionPlan) bool {
	return plan.Lot.UserID == userID &&
		plan.Activation.PromoCodeID == promoID &&
		plan.Activation.UserID == userID &&
		plan.Activation.CreditLotID == plan.Lot.ID &&
		plan.Ledger.UserID == userID &&
		plan.Ledger.LotID == plan.Lot.ID &&
		plan.Ledger.IdempotencyKey == key &&
		plan.Audit.SubjectID == promoID
}
