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
