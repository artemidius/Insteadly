// Package promote contains the pure, one-way transform from the standalone
// doctors_data landing schema into a strict domain.DirectoryBatch that already
// passes directory.ValidateImportBatch. It never calls the HTTP app, the
// directory import path, or Postgres.
package promote

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/doctors"
)

// Options configures one promotion run. Zero values are replaced by defaults
// except MarketID, SourceKey and Languages, which must be set explicitly by the
// caller (the operator CLI sets them).
type Options struct {
	MarketID        string
	SourceKey       string
	Languages       []string
	OpeningHours    domain.OpeningHours
	DefaultAreaCode string
	Now             time.Time
}

// Stats reports promotion outcomes. Skip reasons are counts, not errors.
type Stats struct {
	FacilitiesSeen      int
	PracticesEmitted    int
	DoctorsEmitted      int
	SkippedNoName       int
	SkippedNoPhone      int
	SkippedBadAddress   int
	SkippedNoSpecialty  int
	DoctorsSeen         int
	SkippedDoctorNoName int
}

// DefaultOpeningHours is the explicit operator default used when the CLI does
// not pass -hours-json. It is not inferred from source data.
func DefaultOpeningHours() domain.OpeningHours {
	days := make([]domain.OpeningDay, 0, 5)
	for day := 1; day <= 5; day++ {
		days = append(days, domain.OpeningDay{
			Day: day,
			Ranges: []domain.OpeningRange{
				{Open: "09:00", Close: "12:00"},
				{Open: "13:00", Close: "17:00"},
			},
		})
	}
	return domain.OpeningHours{Timezone: "Europe/Vienna", Days: days}
}

// BuildBatch promotes the supplied landing rows into a validated-shaped batch.
// run supplies provenance (source name, URL, license); the promotion clock is
// opt.Now (defaults to time.Now().UTC()). Incomplete rows are skipped and
// counted, never guessed. The only errors are programmer/config problems.
func BuildBatch(
	run doctors.ImportRun,
	facilities []doctors.Facility,
	doctorRows []doctors.Doctor,
	opt Options,
) (domain.DirectoryBatch, Stats, error) {
	var stats Stats
	if strings.TrimSpace(opt.MarketID) == "" {
		return domain.DirectoryBatch{}, stats, errors.New("promote: market_id is required")
	}
	if strings.TrimSpace(opt.SourceKey) == "" {
		return domain.DirectoryBatch{}, stats, errors.New("promote: source_key is required")
	}
	languages := trimNonEmpty(opt.Languages)
	if len(languages) == 0 {
		return domain.DirectoryBatch{}, stats, errors.New("promote: at least one language is required")
	}
	hours := opt.OpeningHours
	if len(hours.Days) == 0 {
		hours = DefaultOpeningHours()
	}
	if err := domain.ValidateOpeningHours(hours); err != nil {
		return domain.DirectoryBatch{}, stats, fmt.Errorf("promote: invalid opening hours: %w", err)
	}
	now := opt.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	areaCode := strings.TrimSpace(opt.DefaultAreaCode)

	doctorsByFacility := make(map[string][]doctors.Doctor)
	for _, d := range doctorRows {
		if d.SourceKey != opt.SourceKey || d.IsSynthetic {
			continue
		}
		doctorsByFacility[d.FacilityID] = append(doctorsByFacility[d.FacilityID], d)
	}

	var practices []domain.Practice
	var doctorsOut []domain.Doctor
	var specialtyCodes []string
	seenSpecialty := make(map[string]bool)

	for _, f := range facilities {
		if f.SourceKey != opt.SourceKey || f.IsSynthetic {
			continue
		}
		stats.FacilitiesSeen++

		name := strings.TrimSpace(f.Name)
		if name == "" {
			stats.SkippedNoName++
			continue
		}
		phone, ok := NormalizePhoneE164(f.Phone, areaCode)
		if !ok {
			stats.SkippedNoPhone++
			continue
		}
		addr, ok := SplitViennaAddress(f.Address.Line1, f.Address.PostalCode, f.Address.City, f.Address.Region, f.Address.CountryCode)
		if !ok {
			stats.SkippedBadAddress++
			continue
		}
		codes := MapSpecialtyCodes(f.Specialties)
		if len(codes) == 0 {
			stats.SkippedNoSpecialty++
			continue
		}

		practiceID := doctors.FacilityID(f.SourceKey, f.SourceRecordID)
		practices = append(practices, domain.Practice{
			ID:                 domain.PracticeID(practiceID),
			MarketID:           opt.MarketID,
			Name:               name,
			PhoneE164:          phone,
			Address:            addr,
			Languages:          languages,
			SpecialtyCodes:     codes,
			OpeningHours:       hours,
			Provenance:         provenance(run, f.SourceRecordID, now),
			VerificationStatus: domain.VerificationVerified,
			IsSynthetic:        false,
		})
		stats.PracticesEmitted++
		addSpecialties(codes, &specialtyCodes, seenSpecialty)

		for _, d := range doctorsByFacility[practiceID] {
			stats.DoctorsSeen++
			displayName := strings.TrimSpace(d.DisplayName)
			if displayName == "" {
				stats.SkippedDoctorNoName++
				continue
			}
			docCodes := MapSpecialtyCodes([]string{d.Specialty})
			if len(docCodes) == 0 {
				docCodes = codes
			}
			doctorsOut = append(doctorsOut, domain.Doctor{
				ID:                 domain.DoctorID(doctors.DoctorID(d.SourceKey, d.SourceRecordID)),
				PracticeID:         domain.PracticeID(practiceID),
				DisplayName:        displayName,
				SpecialtyCodes:     docCodes,
				Languages:          languages,
				Provenance:         provenance(run, d.SourceRecordID, now),
				VerificationStatus: domain.VerificationVerified,
				IsSynthetic:        false,
			})
			stats.DoctorsEmitted++
			addSpecialties(docCodes, &specialtyCodes, seenSpecialty)
		}
	}

	sort.Slice(practices, func(i, j int) bool { return practices[i].ID < practices[j].ID })
	sort.Slice(doctorsOut, func(i, j int) bool { return doctorsOut[i].ID < doctorsOut[j].ID })
	sort.Strings(specialtyCodes)

	batch := domain.DirectoryBatch{
		Practices:   practices,
		Doctors:     doctorsOut,
		Specialties: TaxonomyEntries(opt.MarketID, specialtyCodes),
	}
	return batch, stats, nil
}

func provenance(run doctors.ImportRun, sourceRecordID string, now time.Time) domain.Provenance {
	return domain.Provenance{
		SourceName:     run.SourceName,
		SourceURL:      run.SourceURL,
		SourceLicense:  run.SourceLicense,
		SourceRecordID: sourceRecordID,
		LastVerifiedAt: now,
	}
}

func addSpecialties(codes []string, union *[]string, seen map[string]bool) {
	for _, code := range codes {
		if !seen[code] {
			seen[code] = true
			*union = append(*union, code)
		}
	}
}

func trimNonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
