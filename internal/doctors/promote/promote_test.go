package promote

import (
	"reflect"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/doctors"
)

var fixedNow = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func testRun() doctors.ImportRun {
	return doctors.ImportRun{
		ID:            "run-1",
		SourceKey:     doctors.SourceKeyVienna,
		SourceName:    "City of Vienna - doctor practices (ARZTOGD)",
		SourceURL:     "https://data.wien.gv.at/arzttogd",
		SourceLicense: doctors.LicenseUnspecified,
	}
}

func testOptions() Options {
	return Options{
		MarketID:        "at-vienna",
		SourceKey:       doctors.SourceKeyVienna,
		Languages:       []string{"de"},
		DefaultAreaCode: "1",
		Now:             fixedNow,
	}
}

func viennaFacility(recordID, name, phone, addressLine, specialty string) doctors.Facility {
	return doctors.Facility{
		SourceKey:      doctors.SourceKeyVienna,
		SourceRecordID: recordID,
		RecordType:     doctors.RecordTypeDoctorPractice,
		Name:           name,
		Phone:          phone,
		Address: doctors.Address{
			Line1:       addressLine,
			Region:      "Wien",
			CountryCode: "AT",
		},
		Specialties:        []string{specialty},
		VerificationStatus: doctors.VerificationUnverified,
		IsSynthetic:        false,
	}
}

func viennaDoctor(recordID, displayName, specialty string) doctors.Doctor {
	return doctors.Doctor{
		FacilityID:     doctors.FacilityID(doctors.SourceKeyVienna, recordID),
		SourceKey:      doctors.SourceKeyVienna,
		SourceRecordID: recordID,
		DisplayName:    displayName,
		Specialty:      specialty,
	}
}

func TestBuildBatchValidates(t *testing.T) {
	facilities := []doctors.Facility{
		viennaFacility("ARZTOGD.1", "Dr. Muster", "01 934 62 38", "19., Heiligenstädter Str. 46-48/5.Stock", "Allgemeinmedizin"),
	}
	doctorRows := []doctors.Doctor{
		viennaDoctor("ARZTOGD.1", "Dr. Muster", "Allgemeinmedizin"),
	}
	batch, stats, err := BuildBatch(testRun(), facilities, doctorRows, testOptions())
	if err != nil {
		t.Fatalf("BuildBatch error: %v", err)
	}
	if stats.FacilitiesSeen != 1 || stats.PracticesEmitted != 1 || stats.DoctorsEmitted != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	if len(batch.Specialties) == 0 {
		t.Fatalf("expected non-empty specialties")
	}
	if err := directory.ValidateImportBatch(batch); err != nil {
		t.Fatalf("ValidateImportBatch rejected promoted batch: %v", err)
	}
	p := batch.Practices[0]
	if p.VerificationStatus != domain.VerificationVerified || p.IsSynthetic {
		t.Fatalf("practice must be verified and non-synthetic: %+v", p)
	}
	if p.ID != domain.PracticeID(doctors.FacilityID(doctors.SourceKeyVienna, "ARZTOGD.1")) {
		t.Fatalf("unexpected practice id %q", p.ID)
	}
	if len(batch.Doctors) != 1 {
		t.Fatalf("expected 1 doctor, got %d", len(batch.Doctors))
	}
	if batch.Doctors[0].ID != domain.DoctorID(doctors.DoctorID(doctors.SourceKeyVienna, "ARZTOGD.1")) {
		t.Fatalf("unexpected doctor id %q", batch.Doctors[0].ID)
	}
	if batch.Doctors[0].PracticeID != p.ID {
		t.Fatalf("doctor practice_id %q must equal practice id %q", batch.Doctors[0].PracticeID, p.ID)
	}
}

func TestBuildBatchDeterministic(t *testing.T) {
	facilities := []doctors.Facility{
		viennaFacility("ARZTOGD.2", "Dr. B", "01 934 62 38", "19., B-Straße 1", "Chirurgie"),
		viennaFacility("ARZTOGD.1", "Dr. A", "01 934 62 38", "19., A-Straße 1", "Allgemeinmedizin"),
	}
	doctorRows := []doctors.Doctor{
		viennaDoctor("ARZTOGD.1", "Dr. A", "Allgemeinmedizin"),
		viennaDoctor("ARZTOGD.2", "Dr. B", "Chirurgie"),
	}
	first, _, err := BuildBatch(testRun(), facilities, doctorRows, testOptions())
	if err != nil {
		t.Fatalf("BuildBatch error: %v", err)
	}
	second, _, err := BuildBatch(testRun(), facilities, doctorRows, testOptions())
	if err != nil {
		t.Fatalf("BuildBatch error: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("rebuild produced a different batch")
	}
	// Deterministic order: practices sorted by id.
	if len(first.Practices) != 2 || first.Practices[0].ID >= first.Practices[1].ID {
		t.Fatalf("practices not sorted by id: %+v", first.Practices)
	}
}

func TestBuildBatchStableIDsAcrossRuns(t *testing.T) {
	facilities := []doctors.Facility{
		viennaFacility("ARZTOGD.9", "Dr. Stable", "01 934 62 38", "19., Stable Str 1", "Urologie"),
	}
	doctorRows := []doctors.Doctor{
		viennaDoctor("ARZTOGD.9", "Dr. Stable", "Urologie"),
	}
	opt := testOptions()
	first, _, err := BuildBatch(testRun(), facilities, doctorRows, opt)
	if err != nil {
		t.Fatalf("BuildBatch error: %v", err)
	}
	otherRun := testRun()
	otherRun.ID = "run-2"
	otherRun.SourceName = "different name"
	opt.Now = fixedNow.Add(24 * time.Hour)
	second, _, err := BuildBatch(otherRun, facilities, doctorRows, opt)
	if err != nil {
		t.Fatalf("BuildBatch error: %v", err)
	}
	if first.Practices[0].ID != second.Practices[0].ID {
		t.Fatalf("practice id changed across runs")
	}
	if first.Doctors[0].ID != second.Doctors[0].ID {
		t.Fatalf("doctor id changed across runs")
	}
}

func TestBuildBatchSkips(t *testing.T) {
	facilities := []doctors.Facility{
		viennaFacility("A.no-phone", "No Phone", "", "19., No Phone Str 1", "Urologie"),
		viennaFacility("A.bad-addr", "Bad Addr", "01 934 62 38", "99., Bad Str 1", "Urologie"),
		viennaFacility("A.bad-spec", "Bad Spec", "01 934 62 38", "19., Bad Spec Str 1", "unbekannt"),
		viennaFacility("A.no-name", "", "01 934 62 38", "19., No Name Str 1", "Urologie"),
		viennaFacility("A.good", "Good", "01 934 62 38", "19., Good Str 1", "Urologie"),
	}
	batch, stats, err := BuildBatch(testRun(), facilities, nil, testOptions())
	if err != nil {
		t.Fatalf("BuildBatch error: %v", err)
	}
	if stats.FacilitiesSeen != 5 {
		t.Fatalf("FacilitiesSeen = %d, want 5", stats.FacilitiesSeen)
	}
	if stats.SkippedNoPhone != 1 || stats.SkippedBadAddress != 1 || stats.SkippedNoSpecialty != 1 || stats.SkippedNoName != 1 {
		t.Fatalf("unexpected skip stats: %+v", stats)
	}
	if stats.PracticesEmitted != 1 || len(batch.Practices) != 1 {
		t.Fatalf("expected 1 emitted practice, got %d", len(batch.Practices))
	}
	if batch.Practices[0].Name != "Good" {
		t.Fatalf("unexpected practice: %+v", batch.Practices[0])
	}
	if err := directory.ValidateImportBatch(batch); err != nil {
		t.Fatalf("ValidateImportBatch rejected: %v", err)
	}
}
