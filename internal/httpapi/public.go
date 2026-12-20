package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/artemidius/insteadly/internal/core/catalogue"
)

type publicPackPrice struct {
	AmountMinor int64  `json:"amount_minor"`
	Currency    string `json:"currency"`
}

type publicPack struct {
	OfferID        string          `json:"offer_id"`
	Credits        int             `json:"credits"`
	Price          publicPackPrice `json:"price"`
	ValidityMonths int             `json:"validity_months"`
	TaxTreatment   string          `json:"tax_treatment"`
	Version        string          `json:"version"`
	EffectiveFrom  time.Time       `json:"effective_from"`
	EffectiveUntil *time.Time      `json:"effective_until"`
}

type publicCatalogueResponse struct {
	CatalogueVersion string       `json:"catalogue_version"`
	Market           *string      `json:"market"`
	Packs            []publicPack `json:"packs"`
}

type publicMarket struct {
	ID               string   `json:"id"`
	CountryCode      string   `json:"country_code"`
	City             string   `json:"city"`
	CitySlug         string   `json:"city_slug"`
	Timezone         string   `json:"timezone"`
	PhoneCountryCode string   `json:"phone_country_code"`
	Currency         string   `json:"currency"`
	CallLanguages    []string `json:"call_languages"`
	Available        bool     `json:"available"`
	// CheckoutAvailable is true only for the exact temporary at-vienna credit
	// checkout scope. It never makes the market call-available.
	CheckoutAvailable bool `json:"checkout_available,omitempty"`
}

type publicMarketsResponse struct {
	Markets []publicMarket `json:"markets"`
}

// publicCatalogue serves the read-only pack projection. It never exposes Stripe Price
// IDs, market gates, legal versions, directory sources or data regions.
func (a *API) publicCatalogue(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	marketID := r.URL.Query().Get("market")
	snapshot, packs, err := a.catalogue.ActivePacks(r.Context(), marketID, a.now())
	if err != nil {
		switch {
		case errors.Is(err, catalogue.ErrMarketUnavailable):
			writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		default:
			a.log.Error("public catalogue unavailable", "error", err, "request_id", requestIDFrom(r.Context()))
			writeError(w, http.StatusServiceUnavailable, "catalogue_unavailable", "catalogue is temporarily unavailable")
		}
		return
	}
	resp := publicCatalogueResponse{
		CatalogueVersion: snapshot.Version,
		Packs:            make([]publicPack, 0, len(packs)),
	}
	if marketID != "" {
		id := marketID
		resp.Market = &id
	}
	for _, pack := range packs {
		resp.Packs = append(resp.Packs, publicPack{
			OfferID:        pack.OfferID,
			Credits:        pack.Credits,
			Price:          publicPackPrice{AmountMinor: pack.PriceMinor, Currency: pack.Currency},
			ValidityMonths: pack.ValidityMonths,
			TaxTreatment:   string(pack.TaxTreatment),
			Version:        pack.Version,
			EffectiveFrom:  pack.EffectiveFrom.UTC(),
			EffectiveUntil: utcPtr(pack.EffectiveUntil),
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

// publicMarkets serves the public market projection. Disabled candidate markets are
// listed with available:false; internal gates and configuration are never exposed.
func (a *API) publicMarkets(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	_, markets, err := a.catalogue.PublicMarkets(r.Context(), a.now())
	if err != nil {
		a.log.Error("public markets unavailable", "error", err, "request_id", requestIDFrom(r.Context()))
		writeError(w, http.StatusServiceUnavailable, "catalogue_unavailable", "catalogue is temporarily unavailable")
		return
	}
	resp := publicMarketsResponse{Markets: make([]publicMarket, 0, len(markets))}
	for _, market := range markets {
		languages := append([]string{}, market.CallLanguages...)
		if languages == nil {
			languages = []string{}
		}
		checkoutAvailable := false
		if a.app != nil && a.app.TemporaryCheckoutOnly && market.ID == catalogue.TemporaryCheckoutMarketID {
			if _, packs, err := a.catalogue.ActiveTemporaryCheckoutPacks(r.Context(), market.ID, a.now()); err == nil && len(packs) == 3 {
				checkoutAvailable = true
			}
		}
		resp.Markets = append(resp.Markets, publicMarket{
			ID:                market.ID,
			CountryCode:       market.CountryCode,
			City:              market.City,
			CitySlug:          market.CitySlug,
			Timezone:          market.Timezone,
			PhoneCountryCode:  market.PhoneCountryCode,
			Currency:          market.Currency,
			CallLanguages:     languages,
			Available:         market.Enabled && market.Gates.All(),
			CheckoutAvailable: checkoutAvailable,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	utc := t.UTC()
	return &utc
}
