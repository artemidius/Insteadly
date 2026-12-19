package domain

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"
)

// VerificationStatus describes how a directory record was obtained. Only reviewed,
// verified records are visible to production search; the synthetic fixture status is
// visible only to the demo/test composition (AllowSynthetic), never in the shipping product.
type VerificationStatus string

const (
	VerificationSyntheticFixture VerificationStatus = "synthetic_fixture"
	VerificationUnverified       VerificationStatus = "unverified"
	VerificationVerified         VerificationStatus = "verified"
	VerificationStale            VerificationStatus = "stale"
	VerificationRejected         VerificationStatus = "rejected"
)

// Address is a postal address. Line2, District and CountryCode may be empty in a
// partial record but import validation requires the essential parts.
type Address struct {
	Line1       string `json:"line1"`
	Line2       string `json:"line2,omitempty"`
	PostalCode  string `json:"postal_code"`
	City        string `json:"city"`
	District    string `json:"district,omitempty"`
	CountryCode string `json:"country_code"`
}

// OpeningRange is a same-day market-local opening range in "HH:MM" form.
type OpeningRange struct {
	Open  string `json:"open"`
	Close string `json:"close"`
}

// OpeningDay is one weekday's stated hours. Day is 1=Monday … 7=Sunday.
type OpeningDay struct {
	Day    int            `json:"day"`
	Ranges []OpeningRange `json:"ranges"`
}

// OpeningHours are the practice's stated weekly hours in a market timezone. They are
// not a real-time availability claim and never produce an "open now" answer.
type OpeningHours struct {
	Timezone string       `json:"timezone"`
	Days     []OpeningDay `json:"days"`
}

// Provenance records where a directory record came from and when it was reviewed.
type Provenance struct {
	SourceName     string    `json:"source_name"`
	SourceURL      string    `json:"source_url"`
	SourceLicense  string    `json:"source_license"`
	SourceRecordID string    `json:"source_record_id,omitempty"`
	LastVerifiedAt time.Time `json:"last_verified_at"`
}

// Practice is one directory practice. Doctors, SpecialtyLabels and
// SupportedCallLanguages are read projections populated by the directory service.
type Practice struct {
	ID                     PracticeID         `json:"id"`
	MarketID               string             `json:"market_id"`
	Name                   string             `json:"name"`
	PhoneE164              string             `json:"phone_e164"`
	Address                Address            `json:"address"`
	Languages              []string           `json:"languages"`
	SpecialtyCodes         []string           `json:"specialty_codes"`
	OpeningHours           OpeningHours       `json:"opening_hours"`
	Provenance             Provenance         `json:"provenance"`
	VerificationStatus     VerificationStatus `json:"verification_status"`
	IsSynthetic            bool               `json:"synthetic"`
	Version                int                `json:"version"`
	CreatedAt              time.Time          `json:"created_at"`
	UpdatedAt              time.Time          `json:"updated_at"`
	Doctors                []Doctor           `json:"doctors,omitempty"`
	SpecialtyLabels        []string           `json:"specialty_labels,omitempty"`
	SupportedCallLanguages []string           `json:"supported_call_languages,omitempty"`
}

// Doctor is one directory doctor. Credentials are deliberately not modelled in 3A.
type Doctor struct {
	ID                 DoctorID           `json:"id"`
	PracticeID         PracticeID         `json:"practice_id"`
	DisplayName        string             `json:"display_name"`
	SpecialtyCodes     []string           `json:"specialty_codes"`
	Languages          []string           `json:"languages"`
	Provenance         Provenance         `json:"provenance"`
	VerificationStatus VerificationStatus `json:"verification_status"`
	IsSynthetic        bool               `json:"synthetic"`
}

// Specialty is one reviewed market taxonomy entry.
type Specialty struct {
	MarketID string `json:"market_id"`
	Code     string `json:"code"`
	Label    string `json:"label"`
	Version  string `json:"version"`
	Active   bool   `json:"active"`
}

// DirectoryQuery is a directory search request. Query text never appears in a URL.
type DirectoryQuery struct {
	MarketID      string
	Query         string
	SpecialtyCode string
	City          string
	District      string
	Limit         int
	Cursor        string
}

// DirectoryPage is one deterministic page of visible practices plus the market
// specialties used to label them.
type DirectoryPage struct {
	Practices   []Practice  `json:"practices"`
	Specialties []Specialty `json:"specialties"`
	NextCursor  string      `json:"next_cursor,omitempty"`
}

// DirectoryImportRun audits one operator import. No record content is stored here.
type DirectoryImportRun struct {
	ID            string    `json:"id"`
	Operator      string    `json:"operator"`
	SourceName    string    `json:"source_name"`
	SourceURL     string    `json:"source_url"`
	SourceLicense string    `json:"source_license"`
	FileSHA256    string    `json:"file_sha256"`
	RecordCount   int       `json:"record_count"`
	StartedAt     time.Time `json:"started_at"`
	CompletedAt   time.Time `json:"completed_at"`
}

// DirectoryBatch is one reviewed import payload.
type DirectoryBatch struct {
	Practices   []Practice  `json:"practices"`
	Doctors     []Doctor    `json:"doctors"`
	Specialties []Specialty `json:"specialties"`
}

var validWeekdays = map[string]int{
	"mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6, "sun": 7,
}

// ValidWeekday maps the lowercase three-letter day name to the 1..7 wire value.
func ValidWeekday(name string) (int, bool) {
	day, ok := validWeekdays[strings.ToLower(strings.TrimSpace(name))]
	return day, ok
}

// ValidClock reports whether raw is a same-day "HH:MM" 24-hour clock value.
func ValidClock(raw string) bool {
	if len(raw) != 5 || raw[2] != ':' {
		return false
	}
	for i, ch := range raw {
		if i == 2 {
			continue
		}
		if ch < '0' || ch > '9' {
			return false
		}
	}
	hour := int(raw[0]-'0')*10 + int(raw[1]-'0')
	minute := int(raw[3]-'0')*10 + int(raw[4]-'0')
	return hour <= 23 && minute <= 59
}

// ValidateOpeningHours enforces the stated-hours contract: a timezone, at least one
// weekday, unique days 1..7, and ordered same-day HH:MM ranges. It never checks against
// a clock, so it cannot claim real-time availability.
func ValidateOpeningHours(h OpeningHours) error {
	if strings.TrimSpace(h.Timezone) == "" {
		return errors.New("opening_hours.timezone is required")
	}
	if len(h.Days) == 0 {
		return errors.New("opening_hours.days is required")
	}
	seen := make(map[int]bool, len(h.Days))
	for _, day := range h.Days {
		if day.Day < 1 || day.Day > 7 {
			return errors.New("opening_hours day must be 1..7")
		}
		if seen[day.Day] {
			return fmt.Errorf("opening_hours day %d is duplicated", day.Day)
		}
		seen[day.Day] = true
		for _, r := range day.Ranges {
			if !ValidClock(r.Open) || !ValidClock(r.Close) {
				return errors.New("opening_hours ranges must be HH:MM")
			}
			if r.Open >= r.Close {
				return errors.New("opening_hours range must end after it starts on the same day")
			}
		}
	}
	return nil
}

// EncodeDirectoryCursor opaque-encodes the deterministic sort key
// (lower(name), id) of the last returned practice.
func EncodeDirectoryCursor(name string, id PracticeID) string {
	raw := strings.ToLower(name) + "\x00" + string(id)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// DecodeDirectoryCursor reverses EncodeDirectoryCursor.
func DecodeDirectoryCursor(cursor string) (name string, id PracticeID, ok bool) {
	data, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", false
	}
	parts := strings.SplitN(string(data), "\x00", 2)
	if len(parts) != 2 || parts[1] == "" {
		return "", "", false
	}
	return parts[0], PracticeID(parts[1]), true
}
