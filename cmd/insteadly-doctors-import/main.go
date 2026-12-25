// Command insteadly-doctors-import downloads, validates, and loads the standalone
// doctors/facilities source cache. It is an operator CLI only: it does not wire any
// directory, HTTP, website, or server component into the application.
package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/doctors"
	doctorspostgres "github.com/artemidius/insteadly/internal/doctors/postgres"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-doctors-import:", err)
		os.Exit(1)
	}
}

type preparedSource struct {
	source     doctors.Source
	run        doctors.ImportRun
	facilities []doctors.Facility
	doctors    []doctors.Doctor
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("insteadly-doctors-import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	inputDir := fs.String("input-dir", "data/doctors/raw", "directory containing downloaded source files")
	download := fs.Bool("download", false, "download each selected source before parsing")
	dryRun := fs.Bool("dry-run", false, "parse and validate without connecting to Postgres")
	selection := fs.String("source", "all", "all, hospitals, outpatient, vienna, or comma-separated source keys")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	selected, err := selectSources(*selection)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	prepared := make([]preparedSource, 0, len(selected))
	for _, source := range selected {
		startedAt := time.Now().UTC()
		if *download {
			if err := source.Download(ctx, *inputDir); err != nil {
				return err
			}
		}
		data, err := os.ReadFile(source.Path(*inputDir))
		if err != nil {
			return fmt.Errorf("read %s: %w", source.Key, err)
		}
		facilities, doctorRows, err := doctors.Parse(source, data)
		if err != nil {
			return fmt.Errorf("parse %s: %w", source.Key, err)
		}
		runID, err := newRunID()
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		runRecord := doctors.ImportRun{
			ID:             runID,
			SourceKey:      source.Key,
			SourceName:     source.Name,
			SourceURL:      source.URL,
			SourceLicense:  doctors.LicenseUnspecified,
			FileSHA256:     hex.EncodeToString(sum[:]),
			SourceRowCount: len(facilities),
			FacilityCount:  len(facilities),
			DoctorCount:    len(doctorRows),
			StartedAt:      startedAt,
			CompletedAt:    time.Now().UTC(),
		}
		if err := doctors.ValidateBatch(runRecord, facilities, doctorRows); err != nil {
			return fmt.Errorf("validate %s: %w", source.Key, err)
		}
		prepared = append(prepared, preparedSource{source: source, run: runRecord, facilities: facilities, doctors: doctorRows})
		if *dryRun {
			fmt.Fprintf(stdout, "source=%s rows=%d facilities=%d doctors=%d sha256=%s dry_run=true\n",
				source.Key, len(facilities), len(facilities), len(doctorRows), runRecord.FileSHA256)
		}
	}
	if *dryRun {
		return nil
	}

	dsn := databaseDSN()
	if dsn == "" {
		return errors.New("set DOCTORS_POSTGRES_DSN or INSTEADLY_POSTGRES_DSN; dry-run mode does not need a DSN")
	}
	store, err := doctorspostgres.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}
	for _, item := range prepared {
		if err := store.ImportBatch(ctx, item.run, item.facilities, item.doctors); err != nil {
			return fmt.Errorf("import %s: %w", item.source.Key, err)
		}
		fmt.Fprintf(stdout, "imported source=%s run=%s facilities=%d doctors=%d\n",
			item.source.Key, item.run.ID, len(item.facilities), len(item.doctors))
	}
	counts, err := store.Counts(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "counts facilities=%d doctors=%d import_runs=%d unverified_facilities=%d unverified_doctors=%d\n",
		counts.Facilities, counts.Doctors, counts.ImportRuns, counts.UnverifiedFacilities, counts.UnverifiedDoctors)
	return nil
}

func selectSources(selection string) ([]doctors.Source, error) {
	all := doctors.Sources()
	selection = strings.TrimSpace(selection)
	if selection == "" || selection == "all" {
		return all, nil
	}
	wanted := make(map[string]bool)
	for _, part := range strings.Split(selection, ",") {
		part = strings.TrimSpace(part)
		switch part {
		case "hospitals":
			part = doctors.SourceKeyHospitals
		case "outpatient":
			part = doctors.SourceKeyOutpatient
		case "vienna":
			part = doctors.SourceKeyVienna
		}
		found := false
		for _, source := range all {
			if source.Key == part {
				wanted[source.Key] = true
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("unknown source %q", part)
		}
	}
	selected := make([]doctors.Source, 0, len(wanted))
	for _, source := range all {
		if wanted[source.Key] {
			selected = append(selected, source)
		}
	}
	if len(selected) == 0 {
		return nil, errors.New("no sources selected")
	}
	return selected, nil
}

func databaseDSN() string {
	if dsn := strings.TrimSpace(os.Getenv("DOCTORS_POSTGRES_DSN")); dsn != "" {
		return dsn
	}
	return strings.TrimSpace(os.Getenv("INSTEADLY_POSTGRES_DSN"))
}

func newRunID() (string, error) {
	var value [8]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", fmt.Errorf("create import run id: %w", err)
	}
	return "doctors-" + hex.EncodeToString(value[:]), nil
}
