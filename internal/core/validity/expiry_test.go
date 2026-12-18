package validity

import (
	"testing"
	"time"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}
	return loc
}

func TestExpiresAtFixedFixtures(t *testing.T) {
	vienna := mustLoc(t, "Europe/Vienna")
	newYork := mustLoc(t, "America/New_York")
	cases := []struct {
		name       string
		purchased  time.Time
		zone       string
		months     int
		wantExpiry time.Time
	}{
		{
			name: "month end clamp", purchased: time.Date(2026, 1, 31, 12, 0, 0, 0, vienna),
			zone: "Europe/Vienna", months: 1, wantExpiry: time.Date(2026, 2, 28, 23, 0, 0, 0, time.UTC),
		},
		{
			name: "leap year", purchased: time.Date(2024, 1, 31, 12, 0, 0, 0, vienna),
			zone: "Europe/Vienna", months: 1, wantExpiry: time.Date(2024, 2, 29, 23, 0, 0, 0, time.UTC),
		},
		{
			name: "short month clamp", purchased: time.Date(2026, 8, 31, 12, 0, 0, 0, vienna),
			zone: "Europe/Vienna", months: 6, wantExpiry: time.Date(2027, 2, 28, 23, 0, 0, 0, time.UTC),
		},
		{
			name: "DST spring offset", purchased: time.Date(2026, 3, 15, 12, 0, 0, 0, vienna),
			zone: "Europe/Vienna", months: 1, wantExpiry: time.Date(2026, 4, 15, 22, 0, 0, 0, time.UTC),
		},
		{
			name: "DST fall offset", purchased: time.Date(2026, 10, 15, 12, 0, 0, 0, vienna),
			zone: "Europe/Vienna", months: 1, wantExpiry: time.Date(2026, 11, 15, 23, 0, 0, 0, time.UTC),
		},
		{
			name: "non-UTC zone", purchased: time.Date(2026, 1, 31, 12, 0, 0, 0, newYork),
			zone: "America/New_York", months: 1, wantExpiry: time.Date(2026, 3, 1, 5, 0, 0, 0, time.UTC),
		},
		{
			name: "local date not UTC date", purchased: time.Date(2026, 1, 31, 23, 30, 0, 0, time.UTC),
			zone: "Australia/Sydney", months: 1, wantExpiry: time.Date(2026, 3, 1, 13, 0, 0, 0, time.UTC),
		},
		{
			name: "time of day independence early", purchased: time.Date(2026, 1, 31, 0, 1, 0, 0, vienna),
			zone: "Europe/Vienna", months: 1, wantExpiry: time.Date(2026, 2, 28, 23, 0, 0, 0, time.UTC),
		},
		{
			name: "time of day independence late", purchased: time.Date(2026, 1, 31, 23, 59, 0, 0, vienna),
			zone: "Europe/Vienna", months: 1, wantExpiry: time.Date(2026, 2, 28, 23, 0, 0, 0, time.UTC),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExpiresAt(tc.purchased, tc.zone, tc.months)
			if err != nil {
				t.Fatalf("ExpiresAt: %v", err)
			}
			if !got.Equal(tc.wantExpiry) {
				t.Fatalf("expiry = %s, want %s", got.Format(time.RFC3339), tc.wantExpiry.Format(time.RFC3339))
			}
			if got.Location() != time.UTC {
				t.Errorf("location = %s, want UTC", got.Location())
			}
		})
	}
}

func TestExpiresAtErrors(t *testing.T) {
	now := time.Date(2026, 1, 31, 12, 0, 0, 0, time.UTC)
	if _, err := ExpiresAt(now, "Europe/Vienna", 0); err == nil {
		t.Error("zero months: want error")
	}
	if _, err := ExpiresAt(now, "Europe/Vienna", -1); err == nil {
		t.Error("negative months: want error")
	}
	if _, err := ExpiresAt(now, "Not/AZone", 1); err == nil {
		t.Error("unknown timezone: want error")
	}
	if _, err := ExpiresAt(now, "", 1); err == nil {
		t.Error("empty timezone: want error")
	}
}

func TestExpiresAtIndependentOfCallerLocation(t *testing.T) {
	instant := time.Date(2026, 1, 31, 11, 0, 0, 0, time.UTC)
	inVienna := instant.In(mustLoc(t, "Europe/Vienna"))
	inNewYork := instant.In(mustLoc(t, "America/New_York"))
	a, err := ExpiresAt(instant, "Europe/Vienna", 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ExpiresAt(inVienna, "Europe/Vienna", 1)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ExpiresAt(inNewYork, "Europe/Vienna", 1)
	if err != nil {
		t.Fatal(err)
	}
	if !a.Equal(b) || !a.Equal(c) {
		t.Fatalf("same instant produced different expiry: %s %s %s", a, b, c)
	}
}
