package doctors

import (
	"errors"
	"fmt"
	"strings"
)

// ValidateBatch checks structural integrity without contacting Postgres. It does
// not promote downloaded rows to verified or callable status.
func ValidateBatch(run ImportRun, facilities []Facility, doctors []Doctor) error {
	if strings.TrimSpace(run.ID) == "" {
		return errors.New("import run id is required")
	}
	if strings.TrimSpace(run.SourceKey) == "" || strings.TrimSpace(run.SourceName) == "" ||
		strings.TrimSpace(run.SourceURL) == "" || strings.TrimSpace(run.SourceLicense) == "" {
		return errors.New("import run source metadata is required")
	}
	if strings.TrimSpace(run.FileSHA256) == "" {
		return errors.New("import run file sha256 is required")
	}
	if run.StartedAt.IsZero() || run.CompletedAt.IsZero() {
		return errors.New("import run timestamps are required")
	}
	if run.CompletedAt.Before(run.StartedAt) {
		return errors.New("import run completed_at precedes started_at")
	}
	if len(facilities) == 0 {
		return errors.New("import batch contains no facility rows")
	}
	if run.SourceRowCount != len(facilities) || run.FacilityCount != len(facilities) ||
		run.DoctorCount != len(doctors) {
		return fmt.Errorf("import run counts do not match batch: source_rows=%d facilities=%d doctors=%d, got source_rows=%d facilities=%d doctors=%d",
			run.SourceRowCount, run.FacilityCount, run.DoctorCount, len(facilities), len(facilities), len(doctors))
	}

	facilityIDs := make(map[string]bool, len(facilities))
	sourceRecordIDs := make(map[string]bool, len(facilities))
	allowedRecordTypes := map[string]bool{
		RecordTypeHospital:         true,
		RecordTypeOutpatientClinic: true,
		RecordTypeDoctorPractice:   true,
	}
	for i, facility := range facilities {
		where := fmt.Sprintf("facilities[%d]", i)
		if facility.SourceKey != run.SourceKey || facility.SourceRecordID == "" {
			return fmt.Errorf("%s: source key and source record id are required and must match the run", where)
		}
		if !allowedRecordTypes[facility.RecordType] || facility.Name == "" {
			return fmt.Errorf("%s: valid record type and name are required", where)
		}
		if !allowedVerificationStatus(facility.VerificationStatus) || facility.IsSynthetic {
			return fmt.Errorf("%s: imported rows must be non-synthetic with a known verification status", where)
		}
		key := facility.SourceKey + "\x00" + facility.SourceRecordID
		if sourceRecordIDs[key] {
			return fmt.Errorf("%s: duplicate source record id", where)
		}
		sourceRecordIDs[key] = true
		facilityIDs[FacilityID(facility.SourceKey, facility.SourceRecordID)] = true
	}

	doctorRecordIDs := make(map[string]bool, len(doctors))
	for i, doctor := range doctors {
		where := fmt.Sprintf("doctors[%d]", i)
		if doctor.SourceKey != run.SourceKey || doctor.SourceRecordID == "" || doctor.DisplayName == "" {
			return fmt.Errorf("%s: source key, source record id and display name are required", where)
		}
		if !allowedVerificationStatus(doctor.VerificationStatus) || doctor.IsSynthetic {
			return fmt.Errorf("%s: imported doctors must be non-synthetic with a known verification status", where)
		}
		if doctor.FacilityID != "" && !facilityIDs[doctor.FacilityID] {
			return fmt.Errorf("%s: facility_id is not present in the batch", where)
		}
		key := doctor.SourceKey + "\x00" + doctor.SourceRecordID
		if doctorRecordIDs[key] {
			return fmt.Errorf("%s: duplicate doctor source record id", where)
		}
		doctorRecordIDs[key] = true
	}
	return nil
}

func allowedVerificationStatus(status string) bool {
	switch status {
	case VerificationUnverified, VerificationVerified, VerificationStale, VerificationRejected:
		return true
	default:
		return false
	}
}
