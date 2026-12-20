package catalogue

import (
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// TemporaryCheckoutMarketID is the one market the Stage 7F temporary checkout scope
// may resolve while the market itself stays call-unavailable.
const TemporaryCheckoutMarketID = "at-vienna"

// TemporaryOfferSpec is the exact shipping offer content the temporary checkout
// resolver accepts. It is never derived from a request, config flag or env value.
type TemporaryOfferSpec struct {
	Credits        int
	PriceMinor     int64
	Currency       string
	ValidityMonths int
}

// temporaryCheckoutOffers pins the three temporary offers to the shipping catalogue
// content. A catalogue change to credits, price, currency or validity must be an
// explicit owner/legal decision, not an accidental expansion of this exception.
var temporaryCheckoutOffers = map[string]TemporaryOfferSpec{
	"calls-5":  {Credits: 5, PriceMinor: 399, Currency: "EUR", ValidityMonths: 1},
	"calls-10": {Credits: 10, PriceMinor: 699, Currency: "EUR", ValidityMonths: 3},
	"calls-20": {Credits: 20, PriceMinor: 1299, Currency: "EUR", ValidityMonths: 6},
}

// TemporaryCheckoutOfferIDs returns a copy of the exact pinned temporary offer set.
func TemporaryCheckoutOfferIDs() []string {
	return []string{"calls-5", "calls-10", "calls-20"}
}

// PackPurchasable is the single purchasability rule shared by checkout and the public
// pricing renderer. A pack is purchasable only when it is enabled, its tax treatment is
// final, it has a Stripe Price ID and its market is enabled with every gate true.
func PackPurchasable(pack domain.PackOffer, market domain.Market) bool {
	return pack.Enabled &&
		pack.TaxTreatment != domain.TaxTreatmentPending &&
		pack.StripePriceID != nil && strings.TrimSpace(*pack.StripePriceID) != "" &&
		market.Enabled && market.Gates.All()
}

// TemporaryCheckoutPurchasable is the dedicated, narrowly scoped Stage 7F exception to
// the 7C market-gate rule: it resolves only the exact at-vienna market and the three
// pinned offers while market.Enabled and every Market.Gates value stay false. It must
// never be used by the call, directory, scheduler or transcript paths, and it does not
// change PackPurchasable.
func TemporaryCheckoutPurchasable(pack domain.PackOffer, market domain.Market) bool {
	if market.ID != TemporaryCheckoutMarketID || market.Currency != "EUR" {
		return false
	}
	spec, ok := temporaryCheckoutOffers[pack.OfferID]
	if !ok {
		return false
	}
	if !pack.Enabled || pack.TaxTreatment != domain.TaxTreatmentExclusive {
		return false
	}
	if pack.Credits != spec.Credits || pack.PriceMinor != spec.PriceMinor ||
		pack.Currency != spec.Currency || pack.ValidityMonths != spec.ValidityMonths {
		return false
	}
	if strings.TrimSpace(pack.Version) == "" {
		return false
	}
	if pack.StripePriceID == nil {
		return false
	}
	priceID := strings.TrimSpace(*pack.StripePriceID)
	return strings.HasPrefix(priceID, "price_") && priceID == *pack.StripePriceID &&
		!strings.ContainsAny(priceID, " \t\r\n")
}
