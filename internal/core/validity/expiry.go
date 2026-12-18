// Package validity implements the deterministic pack-expiry contract. Credit lots,
// purchases and reservations are later phases; this package only computes the exclusive
// UTC expiry instant from a purchase instant, market timezone and validity in calendar
// months.
package validity

import (
	"fmt"
	"strings"
	"time"

	// Embed the IANA database so expiry never depends on host zone files.
	_ "time/tzdata"
)

// ExpiresAt returns the exclusive UTC expiry instant for a pack purchased at
// purchasedAt in marketTimezone, valid for validityMonths calendar months.
//
// The pack is valid through the end of the clamped local calendar day. The expiry is the
// first instant in the market timezone whose local date is the following day, converted
// to UTC. A skipped local midnight is resolved by that definition, not by assuming 24h.
func ExpiresAt(purchasedAt time.Time, marketTimezone string, validityMonths int) (time.Time, error) {
	if validityMonths <= 0 {
		return time.Time{}, fmt.Errorf("validity: validity_months must be positive, got %d", validityMonths)
	}
	if strings.TrimSpace(marketTimezone) == "" {
		return time.Time{}, fmt.Errorf("validity: market timezone is required")
	}
	loc, err := time.LoadLocation(marketTimezone)
	if err != nil {
		return time.Time{}, fmt.Errorf("validity: load market timezone %q: %w", marketTimezone, err)
	}

	local := purchasedAt.In(loc)
	year, month, day := local.Date()

	// Add calendar months on the first of the month so no day-clamping occurs here, then
	// clamp the original day to the target month's last day.
	targetFirst := time.Date(year, month, 1, 12, 0, 0, 0, time.UTC).AddDate(0, validityMonths, 0)
	targetYear, targetMonth, _ := targetFirst.Date()
	lastDay := time.Date(targetYear, targetMonth+1, 0, 12, 0, 0, 0, time.UTC).Day()
	if day > lastDay {
		day = lastDay
	}
	targetDate := time.Date(targetYear, targetMonth, day, 12, 0, 0, 0, time.UTC)
	// The following local calendar date; UTC arithmetic avoids any zone/DST ambiguity.
	next := targetDate.AddDate(0, 0, 1)
	nextKey := dateKey(next.Date())

	// The first instant of the next local date lies within a day of that date at UTC
	// midnight (zone offsets are bounded well within ±24h). Binary-search whole seconds
	// for the earliest instant whose local calendar date is not before the target date.
	anchor := time.Date(next.Year(), next.Month(), next.Day(), 0, 0, 0, 0, time.UTC)
	lo := anchor.Add(-48 * time.Hour).Unix()
	hi := anchor.Add(48 * time.Hour).Unix()
	if localDateKey(time.Unix(lo, 0).In(loc)) >= nextKey || localDateKey(time.Unix(hi, 0).In(loc)) < nextKey {
		return time.Time{}, fmt.Errorf("validity: could not resolve start of local date %s in %s", next.Format("2006-01-02"), marketTimezone)
	}
	for lo < hi {
		mid := lo + (hi-lo)/2
		if localDateKey(time.Unix(mid, 0).In(loc)) >= nextKey {
			hi = mid
		} else {
			lo = mid + 1
		}
	}
	return time.Unix(lo, 0).UTC(), nil
}

func localDateKey(t time.Time) int {
	return dateKey(t.Date())
}

func dateKey(y int, m time.Month, d int) int {
	return y*10000 + int(m)*100 + d
}
