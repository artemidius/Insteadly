package calls

import (
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// AllowedNow reports whether both the practice's stated weekly opening hours (practice
// timezone) and the confirmed card's preferred days/time windows (market timezone)
// contain now. Quiet hours are the complement; empty preferences are unrestricted.
func AllowedNow(now time.Time, practice domain.Practice, brief *domain.CallBrief) bool {
	if !practiceOpen(now, practice) {
		return false
	}
	return preferencesOpen(now, brief)
}

// NextAllowed finds the earliest instant at or after from inside the intersection of
// the practice hours and the card preferences, bounded by horizonDays. The search is
// minute-granular and constructs local times with time.Date each day, so DST changes
// are handled by the IANA location.
func NextAllowed(from time.Time, practice domain.Practice, brief *domain.CallBrief, horizonDays int) (time.Time, bool) {
	if horizonDays <= 0 {
		horizonDays = 28
	}
	if AllowedNow(from, practice, brief) {
		return from, true
	}
	start := from.UTC().Truncate(time.Minute).Add(time.Minute)
	limit := from.UTC().AddDate(0, 0, horizonDays)
	for t := start; !t.After(limit); t = t.Add(time.Minute) {
		if AllowedNow(t, practice, brief) {
			return t, true
		}
	}
	return time.Time{}, false
}

func practiceOpen(at time.Time, practice domain.Practice) bool {
	h := practice.OpeningHours
	if strings.TrimSpace(h.Timezone) == "" {
		return false
	}
	loc, err := time.LoadLocation(h.Timezone)
	if err != nil {
		return false
	}
	local := at.In(loc)
	day := int(local.Weekday())
	if day == 0 {
		day = 7
	}
	minute := local.Hour()*60 + local.Minute()
	for _, d := range h.Days {
		if d.Day != day {
			continue
		}
		for _, r := range d.Ranges {
			start, ok1 := clockMinutes(r.Open)
			end, ok2 := clockMinutes(r.Close)
			if ok1 && ok2 && start < end && minute >= start && minute < end {
				return true
			}
		}
	}
	return false
}

func preferencesOpen(at time.Time, brief *domain.CallBrief) bool {
	if brief == nil {
		return true
	}
	if len(brief.PreferredDays) == 0 && len(brief.PreferredTimeWindows) == 0 {
		return true
	}
	loc := time.UTC
	if strings.TrimSpace(brief.MarketTimezone) != "" {
		if loaded, err := time.LoadLocation(brief.MarketTimezone); err == nil {
			loc = loaded
		}
	}
	local := at.In(loc)
	if len(brief.PreferredDays) > 0 && !dayAllowed(brief.PreferredDays, local.Weekday()) {
		return false
	}
	if len(brief.PreferredTimeWindows) == 0 {
		return true
	}
	minute := local.Hour()*60 + local.Minute()
	for _, w := range brief.PreferredTimeWindows {
		start, ok1 := clockMinutes(w.Start)
		end, ok2 := clockMinutes(w.End)
		if ok1 && ok2 && start < end && minute >= start && minute < end {
			return true
		}
	}
	return false
}

func dayAllowed(days []string, weekday time.Weekday) bool {
	name := [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}[int(weekday)]
	for _, d := range days {
		if strings.EqualFold(strings.TrimSpace(d), name) {
			return true
		}
	}
	return false
}

func clockMinutes(raw string) (int, bool) {
	if len(raw) != 5 || raw[2] != ':' {
		return 0, false
	}
	h := int(raw[0]-'0')*10 + int(raw[1]-'0')
	m := int(raw[3]-'0')*10 + int(raw[4]-'0')
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, false
	}
	return h*60 + m, true
}
