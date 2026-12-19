package catalogue

import (
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// PackPurchasable is the single purchasability rule shared by checkout and the public
// pricing renderer. A pack is purchasable only when it is enabled, its tax treatment is
// final, it has a Stripe Price ID and its market is enabled with every gate true.
func PackPurchasable(pack domain.PackOffer, market domain.Market) bool {
	return pack.Enabled &&
		pack.TaxTreatment != domain.TaxTreatmentPending &&
		pack.StripePriceID != nil && strings.TrimSpace(*pack.StripePriceID) != "" &&
		market.Enabled && market.Gates.All()
}
