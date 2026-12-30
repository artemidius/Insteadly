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
	PromoCodes map[string]domain.PromoCode `json:"promo_codes"`
}

func emptyPromoState() *promoState {
	return &promoState{PromoCodes: map[string]domain.PromoCode{}}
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
