// Package doctors contains the standalone doctors and facilities data pipeline.
// It is deliberately independent of the HTTP server and the reviewed directory
// import path: downloaded source rows are landed as unverified data first.
package doctors

import "time"

const (
	RecordTypeHospital         = "hospital"
	RecordTypeOutpatientClinic = "outpatient_clinic"
	RecordTypeDoctorPractice   = "doctor_practice"

	VerificationUnverified = "unverified"
	VerificationVerified   = "verified"
	VerificationStale      = "stale"
	VerificationRejected   = "rejected"

	// LicenseUnspecified means that no explicit reuse licence was verified while
	// building this importer. It is not a statement that reuse is permitted.
	LicenseUnspecified = "unspecified"
)

// Address preserves the source address without requiring a geocoding or
// normalization step. Empty fields are intentional when the source does not
// provide them separately.
type Address struct {
	Line1       string `json:"line1,omitempty"`
	PostalCode  string `json:"postal_code,omitempty"`
	City        string `json:"city,omitempty"`
	Region      string `json:"region,omitempty"`
	CountryCode string `json:"country_code,omitempty"`
}

// Facility is one source row representing a hospital, outpatient clinic, or
// doctor-practice location. Payload contains the complete source row with
// normalized header keys and unchanged string values.
type Facility struct {
	SourceKey          string
	SourceRecordID     string
	RecordType         string
	CountryCode        string
	Region             string
	Name               string
	Phone              string
	Website            string
	Address            Address
	Specialties        []string
	Payload            map[string]string
	SourceGeometry     string
	VerificationStatus string
	IsSynthetic        bool
}

// Doctor is an individual doctor row. Vienna's ARZTOGD source supplies these
// rows; the other initial sources are facility-level lists.
type Doctor struct {
	FacilityID         string
	SourceKey          string
	SourceRecordID     string
	DisplayName        string
	Specialty          string
	Phone              string
	Website            string
	Address            Address
	Payload            map[string]string
	SourceGeometry     string
	VerificationStatus string
	IsSynthetic        bool
}

// ImportRun records source and file provenance for one atomic import batch.
type ImportRun struct {
	ID             string
	SourceKey      string
	SourceName     string
	SourceURL      string
	SourceLicense  string
	FileSHA256     string
	SourceRowCount int
	FacilityCount  int
	DoctorCount    int
	StartedAt      time.Time
	CompletedAt    time.Time
}

// Counts is a safe aggregate result for operator output and verification.
type Counts struct {
	Facilities           int
	Doctors              int
	ImportRuns           int
	UnverifiedFacilities int
	UnverifiedDoctors    int
}

// FacilityID returns the stable ID used by the standalone Postgres store.
func FacilityID(sourceKey, sourceRecordID string) string {
	return sourceKey + ":" + sourceRecordID
}

// DoctorID returns the stable ID used for an individual doctor source row.
func DoctorID(sourceKey, sourceRecordID string) string {
	return sourceKey + ":doctor:" + sourceRecordID
}
