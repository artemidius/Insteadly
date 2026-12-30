// Package catalogue resolves the versioned, read-only pack and market snapshot into the
// public projections used by the API and the SSR pricing/markets pages.
package catalogue

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// ErrMarketUnavailable means a requested market is unknown or not enabled. The public
// catalogue endpoint maps it to 404; the UI shows markets as unavailable.
var ErrMarketUnavailable = errors.New("catalogue: market is unavailable")

// ErrUnavailable means no catalogue source is configured. The public handler maps it to
// the normal error envelope; the SSR page falls back to a neutral empty state.
var ErrUnavailable = errors.New("catalogue: source is unavailable")

// Service is a pure resolver over a CatalogueSource.
type Service struct {
	Source ports.CatalogueSource
}

// ActivePacks returns the snapshot and the active public pack projection at at. An empty
// marketID selects the market-agnostic default set. A supplied market must exist and be
// enabled. A market-specific active offer overrides the market-agnostic offer with the
// same offer_id; an active but disabled winner suppresses that offer.
func (s *Service) ActivePacks(ctx context.Context, marketID string, at time.Time) (domain.CatalogueSnapshot, []domain.PackOffer, error) {
	return s.activePacks(ctx, marketID, at, false)
}

// ActiveTemporaryCheckoutPacks is the dedicated Stage 7F temporary checkout resolver. It
// returns only the three pinned offers for the exact at-vienna market while the market's
// call gates stay false. Every other market or offer is refused. It is deliberately a
// separate method so the public/call/directory resolvers keep ActivePacks unchanged.
func (s *Service) ActiveTemporaryCheckoutPacks(ctx context.Context, marketID string, at time.Time) (domain.CatalogueSnapshot, []domain.PackOffer, error) {
	if marketID != TemporaryCheckoutMarketID {
		return domain.CatalogueSnapshot{}, nil, ErrMarketUnavailable
	}
	return s.activePacks(ctx, marketID, at, true)
}

func (s *Service) activePacks(ctx context.Context, marketID string, at time.Time, temporary bool) (domain.CatalogueSnapshot, []domain.PackOffer, error) {
	snapshot, err := s.snapshot(ctx)
	if err != nil {
		return domain.CatalogueSnapshot{}, nil, err
	}
	at = at.UTC()

	var market *domain.Market
	if marketID != "" {
		for i := range snapshot.Markets {
			if snapshot.Markets[i].ID == marketID {
				market = &snapshot.Markets[i]
				break
			}
		}
		if market == nil || (!market.Enabled && (!temporary || market.ID != TemporaryCheckoutMarketID)) {
			return snapshot, nil, ErrMarketUnavailable
		}
	}

	// Winning offer per offer family for the requested scope. A market-specific active
	// offer (even disabled) wins over the market-agnostic one.
	winners := make(map[string]domain.PackOffer)
	for _, offer := range snapshot.Packs {
		if !offer.EffectiveAt(at) {
			continue
		}
		if marketID == "" {
			if offer.MarketID != nil {
				continue
			}
		} else if offer.MarketID != nil && *offer.MarketID != marketID {
			continue
		}
		existing, ok := winners[offer.OfferID]
		if !ok {
			winners[offer.OfferID] = offer
			continue
		}
		// Prefer the market-specific scope; within the same scope, prefer the newer
		// effective window (validated non-overlapping, so at most one is active).
		existingSpecific := existing.MarketID != nil
		offerSpecific := offer.MarketID != nil
		if offerSpecific && !existingSpecific {
			winners[offer.OfferID] = offer
			continue
		}
		if offerSpecific == existingSpecific && offer.EffectiveFrom.After(existing.EffectiveFrom) {
			winners[offer.OfferID] = offer
		}
	}

	packs := make([]domain.PackOffer, 0, len(winners))
	for _, p := range winners {
		if temporary {
			if market != nil && TemporaryCheckoutPurchasable(p, *market) {
				packs = append(packs, p)
			}
			continue
		}
		if p.Enabled {
			packs = append(packs, p)
		}
	}
	sort.Slice(packs, func(i, j int) bool {
		if packs[i].Credits != packs[j].Credits {
			return packs[i].Credits < packs[j].Credits
		}
		return packs[i].OfferID < packs[j].OfferID
	})
	return snapshot, packs, nil
}

// PublicMarkets returns the snapshot and every market projection. Internal gates and
// configuration are stripped by the caller; availability is reported separately.
func (s *Service) PublicMarkets(ctx context.Context, at time.Time) (domain.CatalogueSnapshot, []domain.Market, error) {
	snapshot, err := s.snapshot(ctx)
	if err != nil {
		return domain.CatalogueSnapshot{}, nil, err
	}
	markets := append([]domain.Market(nil), snapshot.Markets...)
	sort.Slice(markets, func(i, j int) bool { return markets[i].ID < markets[j].ID })
	return snapshot, markets, nil
}

func (s *Service) snapshot(ctx context.Context) (domain.CatalogueSnapshot, error) {
	if s == nil || s.Source == nil {
		return domain.CatalogueSnapshot{}, ErrUnavailable
	}
	snapshot, err := s.Source.Snapshot(ctx)
	if err != nil {
		return domain.CatalogueSnapshot{}, err
	}
	if _, overlaid := s.Source.(interface{ arrangeOverlay() }); !overlaid {
		if err := snapshot.Validate(); err != nil {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue: invalid snapshot: %w", err)
		}
	}
	return snapshot, nil
}
