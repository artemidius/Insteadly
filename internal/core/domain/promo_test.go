package domain

import (
	"strings"
	"testing"
	"time"
)

func TestPromoActivateBeforeIsStrictUTCDateOnly(t *testing.T) {
	original := time.Local
	time.Local = time.FixedZone("synthetic-local", 9*60*60)
	t.Cleanup(func() { time.Local = original })

	got, err := ParsePromoActivateBefore("2027-01-02")
	if err != nil {
		t.Fatalf("ParsePromoActivateBefore: %v", err)
	}
	want := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	if !got.Equal(want) || got.Location() != time.UTC {
		t.Fatalf("parsed = %v (%v), want %v UTC", got, got.Location(), want)
	}
	if formatted := FormatPromoActivateBefore(got); formatted != "2027-01-02" {
		t.Fatalf("formatted = %q, want 2027-01-02", formatted)
	}
	for _, value := range []string{
		"", "2027-1-2", "2027-01-2", "2027-01-02 ", " 2027-01-02",
		"2027-01-02T00:00:00Z", "2027-01-02T00:00:00+00:00", "2027-01-02 00:00",
		"2027-02-30", "2027-13-01", "1767225600", "01/02/2027", "2027-01-02Z",
	} {
		if _, err := ParsePromoActivateBefore(value); err == nil {
			t.Errorf("ParsePromoActivateBefore(%q) succeeded, want invalid", value)
		}
	}
}

func TestPromoActivationBoundaryIsStrictlyBeforeDeadline(t *testing.T) {
	deadline := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	if !PromoActivationOpen(deadline, deadline.Add(-time.Nanosecond)) {
		t.Fatal("one nanosecond before the deadline is closed")
	}
	if PromoActivationOpen(deadline, deadline) {
		t.Fatal("the deadline instant is open, want closed")
	}
	if PromoActivationOpen(deadline, deadline.Add(time.Nanosecond)) {
		t.Fatal("after the deadline is open")
	}
}

func TestNewPromoCodeUsesCrockfordBase32LengthAndAlphabet(t *testing.T) {
	const allowed = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		code, err := NewPromoCode()
		if err != nil {
			t.Fatalf("NewPromoCode: %v", err)
		}
		if len(code) != PromoCodeLength {
			t.Fatalf("code length = %d, want %d", len(code), PromoCodeLength)
		}
		for _, char := range code {
			if !strings.ContainsRune(allowed, char) {
				t.Fatalf("code %q contains character %q outside the alphabet", code, char)
			}
		}
		seen[code] = true
	}
	if len(seen) < 2 {
		t.Fatal("generator produced no variation")
	}
}

func TestNormalizePromoCodeAcceptsSeparatorsAndRejectsAmbiguity(t *testing.T) {
	for _, input := range []string{
		"0123456789AB", "  0123-4567-89ab  ", "0123 4567\n89\tAB",
		"0123\r\n4567-89ab",
	} {
		got, ok := NormalizePromoCode(input)
		if !ok || got != "0123456789AB" {
			t.Errorf("NormalizePromoCode(%q) = %q, %v; want 0123456789AB, true", input, got, ok)
		}
	}
	for _, input := range []string{
		"", "   ", "0123456789A", "0123456789ABC", "0123456789A!",
		"0123456789IL", "0123456789OU", "0123456789aI", strings.Repeat("A", 65),
	} {
		if got, ok := NormalizePromoCode(input); ok || got != "" {
			t.Errorf("NormalizePromoCode(%q) = %q, %v; want invalid", input, got, ok)
		}
	}
}

func TestPromoCreditLotUsesGlobalSentinelAndFixedGrantFields(t *testing.T) {
	now := time.Date(2028, 2, 29, 10, 0, 0, 0, time.UTC)
	promo := PromoCode{ID: "promo-1", Points: 25}
	expires := time.Date(2029, 3, 1, 0, 0, 0, 0, time.UTC)
	lot, err := NewPromoCreditLot(domainUserForTest("user-1"), promo, now, expires)
	if err != nil {
		t.Fatalf("NewPromoCreditLot: %v", err)
	}
	if lot.Source != CreditLotPromo || lot.PurchaseID != nil || lot.OfferID != "" || lot.OfferVersion != "" ||
		lot.MarketID != PromoGlobalMarketID || lot.MarketTimezone != PromoGlobalMarketTimezone ||
		lot.CreditsGranted != 25 || !lot.ExpiresAt.Equal(expires) ||
		lot.GrantedBy != PromoGrantActor || lot.GrantReason != PromoGrantReason {
		t.Fatalf("promo lot = %+v", lot)
	}
	if err := ValidatePromoCreditLot(lot, now); err != nil {
		t.Fatalf("ValidatePromoCreditLot: %v", err)
	}
	bad := lot
	bad.MarketID = "at-vienna"
	if err := ValidatePromoCreditLot(bad, now); err == nil {
		t.Fatal("market-scoped promo lot was accepted")
	}
	bad = lot
	bad.PurchaseID = new(PurchaseID)
	*bad.PurchaseID = "purchase-1"
	if err := ValidatePromoCreditLot(bad, now); err == nil {
		t.Fatal("promo lot with a purchase was accepted")
	}
	bad = lot
	if err := ValidatePromoCreditLot(bad, expires); err == nil {
		t.Fatal("promo lot with an equal expiry was accepted")
	}
}

func TestCreditLotEligibilityIsTheSingleGlobalMarketRule(t *testing.T) {
	global := CreditLot{MarketID: PromoGlobalMarketID, MarketTimezone: PromoGlobalMarketTimezone}
	if !CreditLotEligibleForMarket(global, "at-vienna") || !CreditLotEligibleForMarket(global, "de-berlin") {
		t.Fatal("global promo lot was not eligible from another market")
	}
	if CreditLotEligibleForMarket(global, "") {
		t.Fatal("global promo lot was eligible for an empty request market")
	}
	scoped := CreditLot{MarketID: "at-vienna", MarketTimezone: "Europe/Vienna"}
	if !CreditLotEligibleForMarket(scoped, "at-vienna") {
		t.Fatal("market-scoped lot was not eligible for its own market")
	}
	if CreditLotEligibleForMarket(scoped, "de-berlin") {
		t.Fatal("market-scoped lot crossed markets")
	}
	fakeGlobal := CreditLot{MarketID: PromoGlobalMarketID, MarketTimezone: "Europe/Vienna"}
	if CreditLotEligibleForMarket(fakeGlobal, "de-berlin") {
		t.Fatal("lot with only the global market id was treated as global")
	}
}

func domainUserForTest(id string) UserID { return UserID(id) }
