package doctors

import (
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestParseViennaCSV(t *testing.T) {
	source := Source{Key: SourceKeyVienna, Format: FormatCSV, HeaderRow: 1, Kind: KindVienna}
	data := []byte("FID,OBJECTID,SHAPE,NAME,ADRESSE,FACH,TELEFON,INTERNET,SE_ANNO_CAD_DATA\n" +
		"ARZTOGD.1,1,\"POINT (1 2)\",\"Dr. Example\",\"01., Teststraße 1\",Cardiology,12345,https://example.test,\n")
	facilities, doctorRows, err := Parse(source, data)
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(facilities) != 1 || len(doctorRows) != 1 {
		t.Fatalf("got %d facilities and %d doctors, want 1 and 1", len(facilities), len(doctorRows))
	}
	facility := facilities[0]
	if facility.SourceRecordID != "ARZTOGD.1" || facility.RecordType != RecordTypeDoctorPractice {
		t.Fatalf("unexpected facility identity: %+v", facility)
	}
	if facility.Phone != "12345" || facility.SourceGeometry != "POINT (1 2)" {
		t.Fatalf("source fields were not preserved: %+v", facility)
	}
	if facility.VerificationStatus != VerificationUnverified || facility.IsSynthetic {
		t.Fatalf("unexpected verification defaults: %+v", facility)
	}
	doctor := doctorRows[0]
	if doctor.FacilityID != FacilityID(SourceKeyVienna, "ARZTOGD.1") || doctor.DisplayName != "Dr. Example" {
		t.Fatalf("unexpected doctor row: %+v", doctor)
	}
	if doctor.Payload["adresse"] != "01., Teststraße 1" {
		t.Fatalf("payload did not preserve source address: %+v", doctor.Payload)
	}
}

func TestParseOutpatientXLSX(t *testing.T) {
	file := excelize.NewFile()
	defer func() { _ = file.Close() }()
	if err := file.SetSheetName("Sheet1", "Selbstst.Amb"); err != nil {
		t.Fatalf("SetSheetName() error = %v", err)
	}
	setTestRow(t, file, 1, []any{"title"})
	setTestRow(t, file, 4, []any{
		"Bundesland", "A-Nr.", "Bezeichnung", "Post-\nleitzahl", "Ortsbe-\nzeichnung",
		"Strasse", "Website", "Telefon-Nr.", "Chirurgie", "Urologie",
	})
	setTestRow(t, file, 5, []any{
		"Wien", "A1", "Example Clinic", "1010", "Wien", "Teststraße 1",
		"https://example.test", "12345", "ü", "",
	})
	buffer, err := file.WriteToBuffer()
	if err != nil {
		t.Fatalf("WriteToBuffer() error = %v", err)
	}
	source := Source{
		Key: SourceKeyOutpatient, Format: FormatXLSX, Sheet: "Selbstst.Amb", HeaderRow: 4,
		Kind: KindOutpatient, SpecialtyStart: 8,
	}
	facilities, doctorRows, err := Parse(source, buffer.Bytes())
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	if len(facilities) != 1 || len(doctorRows) != 0 {
		t.Fatalf("got %d facilities and %d doctors, want 1 and 0", len(facilities), len(doctorRows))
	}
	facility := facilities[0]
	if facility.Address.PostalCode != "1010" || facility.Address.City != "Wien" {
		t.Fatalf("multiline headers were not mapped: %+v", facility.Address)
	}
	if len(facility.Specialties) != 1 || facility.Specialties[0] != "Chirurgie" {
		t.Fatalf("specialties = %v, want [Chirurgie]", facility.Specialties)
	}
}

func TestParseRejectsMissingSourceID(t *testing.T) {
	source := Source{Key: SourceKeyVienna, Format: FormatCSV, HeaderRow: 1, Kind: KindVienna}
	_, _, err := Parse(source, []byte("FID,NAME\n,Dr. Example\n"))
	if err == nil || !strings.Contains(err.Error(), "field fid is required") {
		t.Fatalf("Parse() error = %v, want missing fid error", err)
	}
}

func TestValidateBatchRejectsDuplicateFacility(t *testing.T) {
	now := time.Now().UTC()
	facility := Facility{
		SourceKey: SourceKeyHospitals, SourceRecordID: "K1", RecordType: RecordTypeHospital,
		Name: "Example", VerificationStatus: VerificationUnverified,
	}
	run := ImportRun{
		ID: "run-1", SourceKey: SourceKeyHospitals, SourceName: "test", SourceURL: "https://example.test",
		SourceLicense: LicenseUnspecified, FileSHA256: "hash", SourceRowCount: 2, FacilityCount: 2,
		StartedAt: now, CompletedAt: now,
	}
	if err := ValidateBatch(run, []Facility{facility, facility}, nil); err == nil || !strings.Contains(err.Error(), "duplicate source record id") {
		t.Fatalf("ValidateBatch() error = %v, want duplicate error", err)
	}
}

func setTestRow(t *testing.T, file *excelize.File, row int, values []any) {
	t.Helper()
	cell, err := excelize.CoordinatesToCellName(1, row)
	if err != nil {
		t.Fatalf("CoordinatesToCellName() error = %v", err)
	}
	if err := file.SetSheetRow("Selbstst.Amb", cell, &values); err != nil {
		t.Fatalf("SetSheetRow() error = %v", err)
	}
}
