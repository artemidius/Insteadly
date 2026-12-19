package agent

import (
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// briefSlotAllowed applies the confirmed card's weekly day/time preferences to an
// appointment proposal when the call-request brief is present. Empty days/windows mean
// no restriction. The comparison uses the market timezone and same-day windows; end is
// exclusive, matching the directory opening-hours contract.
func briefSlotAllowed(brief *domain.CallBrief, start, end time.Time) bool {
	if brief == nil {
		return true
	}
	loc := time.UTC
	if strings.TrimSpace(brief.MarketTimezone) != "" {
		if loaded, err := time.LoadLocation(brief.MarketTimezone); err == nil {
			loc = loaded
		}
	}
	s, e := start.In(loc), end.In(loc)
	if len(brief.PreferredDays) > 0 && !briefDayAllowed(brief.PreferredDays, s.Weekday()) {
		return false
	}
	if len(brief.PreferredTimeWindows) == 0 {
		return true
	}
	if s.Year() != e.Year() || s.YearDay() != e.YearDay() {
		// A same-day preference cannot contain a cross-midnight proposal.
		return false
	}
	for _, w := range brief.PreferredTimeWindows {
		ws, wok := parseAgentClock(w.Start)
		we, weok := parseAgentClock(w.End)
		if !wok || !weok || ws >= we {
			continue
		}
		sMin := s.Hour()*60 + s.Minute()
		eMin := e.Hour()*60 + e.Minute()
		if sMin >= ws && eMin <= we {
			return true
		}
	}
	return false
}

func briefDayAllowed(days []string, weekday time.Weekday) bool {
	name := [...]string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}[int(weekday)]
	for _, d := range days {
		if strings.EqualFold(strings.TrimSpace(d), name) {
			return true
		}
	}
	return false
}

func parseAgentClock(raw string) (int, bool) {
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
