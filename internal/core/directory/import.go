package directory

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// ValidateImportBatch is the operator import validator. It rejects anything that is not
// a complete, reviewed, non-synthetic, provenance-tracked record. It never enables a
// market gate; enabling a market remains a reviewed catalogue change.
func ValidateImportBatch(batch domain.DirectoryBatch) error {
	practiceIDs := make(map[domain.PracticeID]bool, len(batch.Practices))
	for i, p := range batch.Practices {
		where := fmt.Sprintf("practices[%d]", i)
		if strings.TrimSpace(string(p.ID)) == "" {
			return fmt.Errorf("%s.id is required", where)
		}
		if practiceIDs[p.ID] {
			return fmt.Errorf("%s.id is duplicated", where)
		}
		practiceIDs[p.ID] = true
		if err := validatePractice(p); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
	}
	doctorIDs := make(map[domain.DoctorID]bool, len(batch.Doctors))
	for i, d := range batch.Doctors {
		where := fmt.Sprintf("doctors[%d]", i)
		if strings.TrimSpace(string(d.ID)) == "" {
			return fmt.Errorf("%s.id is required", where)
		}
		if doctorIDs[d.ID] {
			return fmt.Errorf("%s.id is duplicated", where)
		}
		doctorIDs[d.ID] = true
		if err := validateDoctor(d); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
	}
	type specialtyKey struct{ market, code string }
	seenSpecialty := make(map[specialtyKey]bool, len(batch.Specialties))
	for i, sp := range batch.Specialties {
		where := fmt.Sprintf("specialties[%d]", i)
		key := specialtyKey{sp.MarketID, sp.Code}
		if seenSpecialty[key] {
			return fmt.Errorf("%s: duplicate market specialty", where)
		}
		seenSpecialty[key] = true
		if strings.TrimSpace(sp.MarketID) == "" || strings.TrimSpace(sp.Code) == "" ||
			strings.TrimSpace(sp.Label) == "" || strings.TrimSpace(sp.Version) == "" {
			return fmt.Errorf("%s: market_id, code, label and version are required", where)
		}
	}
	return nil
}

// ValidateImportRun audits the operator metadata of an import. The source license and
// file hash are mandatory; RecordCount may not be negative.
func ValidateImportRun(run domain.DirectoryImportRun) error {
	if strings.TrimSpace(run.ID) == "" {
		return errors.New("import run id is required")
	}
	if strings.TrimSpace(run.Operator) == "" {
		return errors.New("operator is required")
	}
	if strings.TrimSpace(run.SourceName) == "" || strings.TrimSpace(run.SourceURL) == "" ||
		strings.TrimSpace(run.SourceLicense) == "" {
		return errors.New("source name, url and license are required")
	}
	if strings.TrimSpace(run.FileSHA256) == "" {
		return errors.New("file sha256 is required")
	}
	if run.RecordCount < 0 {
		return errors.New("record count may not be negative")
	}
	if run.StartedAt.IsZero() {
		return errors.New("started_at is required")
	}
	if !run.CompletedAt.IsZero() && run.CompletedAt.Before(run.StartedAt) {
		return errors.New("completed_at may not precede started_at")
	}
	return nil
}

func validatePractice(p domain.Practice) error {
	if strings.TrimSpace(p.MarketID) == "" {
		return errors.New("market_id is required")
	}
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("name is required")
	}
	if !e164Pattern.MatchString(p.PhoneE164) {
		return errors.New("phone_e164 must be E.164")
	}
	if strings.TrimSpace(p.Address.Line1) == "" || strings.TrimSpace(p.Address.PostalCode) == "" ||
		strings.TrimSpace(p.Address.City) == "" || strings.TrimSpace(p.Address.CountryCode) == "" {
		return errors.New("address line1, postal_code, city and country_code are required")
	}
	if len(nonEmpty(p.Languages)) == 0 {
		return errors.New("at least one language is required")
	}
	if len(nonEmpty(p.SpecialtyCodes)) == 0 {
		return errors.New("at least one specialty code is required")
	}
	if err := domain.ValidateOpeningHours(p.OpeningHours); err != nil {
		return err
	}
	if err := validateProvenance(p.Provenance); err != nil {
		return err
	}
	if p.VerificationStatus != domain.VerificationVerified {
		return errors.New("imported records must be verified")
	}
	if p.IsSynthetic {
		return errors.New("synthetic records are rejected by the reviewed import path")
	}
	return nil
}

func validateDoctor(d domain.Doctor) error {
	if strings.TrimSpace(string(d.PracticeID)) == "" {
		return errors.New("practice_id is required")
	}
	if strings.TrimSpace(d.DisplayName) == "" {
		return errors.New("display_name is required")
	}
	if len(nonEmpty(d.SpecialtyCodes)) == 0 {
		return errors.New("at least one specialty code is required")
	}
	if len(nonEmpty(d.Languages)) == 0 {
		return errors.New("at least one language is required")
	}
	if err := validateProvenance(d.Provenance); err != nil {
		return err
	}
	if d.VerificationStatus != domain.VerificationVerified {
		return errors.New("imported doctors must be verified")
	}
	if d.IsSynthetic {
		return errors.New("synthetic doctors are rejected by the reviewed import path")
	}
	return nil
}

func validateProvenance(p domain.Provenance) error {
	if strings.TrimSpace(p.SourceName) == "" || strings.TrimSpace(p.SourceURL) == "" ||
		strings.TrimSpace(p.SourceLicense) == "" {
		return errors.New("source name, url and license are required")
	}
	if strings.TrimSpace(p.SourceRecordID) == "" {
		return errors.New("source_record_id is required")
	}
	if p.LastVerifiedAt.IsZero() || p.LastVerifiedAt.After(time.Now().AddDate(0, 0, 1)) {
		return errors.New("last_verified_at must be a real past/current instant")
	}
	return nil
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}
