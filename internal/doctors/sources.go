package doctors

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	SourceKeyHospitals  = "at_hospitals"
	SourceKeyOutpatient = "at_outpatient"
	SourceKeyVienna     = "vienna_arzttogd"

	FormatXLSX = "xlsx"
	FormatCSV  = "csv"

	KindHospital   = "hospital"
	KindOutpatient = "outpatient"
	KindVienna     = "vienna"

	maxSourceBytes = 64 << 20 // 64 MiB per source file
)

// Source describes one immutable input manifest entry. Update the URL and file
// name together when a publisher rotates a dated file.
type Source struct {
	Key            string
	Name           string
	PageURL        string
	URL            string
	FileName       string
	Format         string
	Sheet          string
	HeaderRow      int
	Kind           string
	SpecialtyStart int
}

var sourceDefinitions = []Source{
	{
		Key:       SourceKeyHospitals,
		Name:      "Austrian Health Ministry - hospitals",
		PageURL:   "https://www.sozialministerium.gv.at/Themen/Gesundheit/Gesundheitssystem/Krankenanstalten/Krankenanstalten-und-selbststaendige-Ambulatorien-in-Oesterreich/Krankenanstalten-in-Oesterreich.html",
		URL:       "https://www.sozialministerium.gv.at/dam/jcr:0a2c1fb9-68c3-4355-bf22-ff0d11c0186e/KA-Verzeichnis%202026-09-18.xlsx",
		FileName:  "austrian_hospitals_2026-09-18.xlsx",
		Format:    FormatXLSX,
		Sheet:     "KA gesamt",
		HeaderRow: 1,
		Kind:      KindHospital,
	},
	{
		Key:            SourceKeyOutpatient,
		Name:           "Austrian Health Ministry - independent outpatient clinics",
		PageURL:        "https://www.sozialministerium.gv.at/Themen/Gesundheit/Gesundheitssystem/Krankenanstalten/Krankenanstalten-und-selbststaendige-Ambulatorien-in-Oesterreich/Selbststaendige-Ambulatorien-in-Oesterreich.html",
		URL:            "https://www.sozialministerium.gv.at/dam/jcr:bd60d23e-fe7a-46a2-9b1f-bd8890a6d0ef/liste_der_selbststaendigen_ambulatorien_in_oesterreich_(datenbankabruf_11.12.2026).xlsx",
		FileName:       "austrian_outpatient_clinics_2026-12-11.xlsx",
		Format:         FormatXLSX,
		Sheet:          "Selbstst.Amb",
		HeaderRow:      4,
		Kind:           KindOutpatient,
		SpecialtyStart: 8,
	},
	{
		Key:       SourceKeyVienna,
		Name:      "City of Vienna - doctor practices (ARZTOGD)",
		PageURL:   "https://www.data.gv.at/katalog/dataset/fdcaabe5-0efd-4701-8fd9-49935c0d9cff",
		URL:       "https://data.wien.gv.at/daten/geo?outputFormat=csv&request=GetFeature&service=WFS&typename=ogdwien:ARZTOGD&version=1.1.0",
		FileName:  "vienna_doctor_practices.csv",
		Format:    FormatCSV,
		HeaderRow: 1,
		Kind:      KindVienna,
	},
}

// Sources returns the source manifest in deterministic import order.
func Sources() []Source {
	return append([]Source(nil), sourceDefinitions...)
}

// Path returns the local cache path for a source.
func (s Source) Path(inputDir string) string {
	return filepath.Join(inputDir, s.FileName)
}

// Download fetches the source into the local cache. The caller explicitly opts
// into downloading; parsing and database writes are separate operations.
func (s Source) Download(ctx context.Context, inputDir string) error {
	if err := os.MkdirAll(inputDir, 0o755); err != nil {
		return fmt.Errorf("create source cache: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return fmt.Errorf("create download request: %w", err)
	}
	client := &http.Client{Timeout: 90 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download %s: %w", s.Key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %s", s.Key, resp.Status)
	}
	tmp, err := os.CreateTemp(inputDir, ".doctors-download-*")
	if err != nil {
		return fmt.Errorf("create temporary download: %w", err)
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	written, copyErr := io.Copy(tmp, io.LimitReader(resp.Body, maxSourceBytes+1))
	if copyErr != nil {
		_ = tmp.Close()
		return fmt.Errorf("write download %s: %w", s.Key, copyErr)
	}
	if written > maxSourceBytes {
		_ = tmp.Close()
		return fmt.Errorf("download %s exceeds %d bytes", s.Key, maxSourceBytes)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close download %s: %w", s.Key, err)
	}
	if err := os.Rename(tmpName, s.Path(inputDir)); err != nil {
		return fmt.Errorf("store download %s: %w", s.Key, err)
	}
	return nil
}
