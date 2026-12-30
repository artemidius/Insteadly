// Command insteadly-directory-build reads the standalone doctors_data landing
// schema and promotes one source into a strict domain.DirectoryBatch JSON file
// that already passes directory.ValidateImportBatch. It never writes directory
// tables and never calls the directory import command; that remains the operator's
// reviewed next step.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/doctors"
	doctorspostgres "github.com/artemidius/insteadly/internal/doctors/postgres"
	"github.com/artemidius/insteadly/internal/doctors/promote"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-directory-build:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("insteadly-directory-build", flag.ContinueOnError)
	fs.SetOutput(stderr)
	output := fs.String("output", "", "JSON path for the promoted DirectoryBatch (required unless -dry-run)")
	source := fs.String("source", "vienna", "source to promote: vienna / vienna_arzttogd")
	market := fs.String("market", "at-vienna", "market_id applied to every promoted record")
	languages := fs.String("languages", "de", "comma-separated BCP-47-ish language tags applied to every record")
	hoursJSON := fs.String("hours-json", "", "optional path to a domain.OpeningHours JSON file; when empty, an explicit weekday default is used (not inferred from source)")
	dryRun := fs.Bool("dry-run", false, "build and validate only; print stats; do not write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if !*dryRun && strings.TrimSpace(*output) == "" {
		return errors.New("-output is required unless -dry-run is set")
	}

	sourceKey, err := resolveSourceKey(*source)
	if err != nil {
		return err
	}
	langs, err := parseLanguages(*languages)
	if err != nil {
		return err
	}

	opt := promote.Options{
		MarketID:        strings.TrimSpace(*market),
		SourceKey:       sourceKey,
		Languages:       langs,
		DefaultAreaCode: "1", // Vienna local area code for at-vienna only
		Now:             time.Now().UTC(),
	}
	if strings.TrimSpace(*hoursJSON) != "" {
		hours, err := readOpeningHours(*hoursJSON)
		if err != nil {
			return err
		}
		opt.OpeningHours = hours
	}

	dsn := databaseDSN()
	if dsn == "" {
		return errors.New("set DOCTORS_POSTGRES_DSN or INSTEADLY_POSTGRES_DSN")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := doctorspostgres.New(ctx, dsn)
	if err != nil {
		return err
	}
	defer store.Close()
	if err := store.Migrate(ctx); err != nil {
		return err
	}
	runRecord, err := store.LatestImportRun(ctx, sourceKey)
	if err != nil {
		return err
	}
	facilities, err := store.ListFacilities(ctx, sourceKey)
	if err != nil {
		return err
	}
	doctorRows, err := store.ListDoctors(ctx, sourceKey)
	if err != nil {
		return err
	}

	batch, stats, err := promote.BuildBatch(runRecord, facilities, doctorRows, opt)
	if err != nil {
		return err
	}
	if err := directory.ValidateImportBatch(batch); err != nil {
		return fmt.Errorf("promoted batch rejected: %w", err)
	}

	fmt.Fprintf(stdout, "promoted practices=%d doctors=%d specialties=%d skipped_phone=%d skipped_address=%d skipped_specialty=%d\n",
		stats.PracticesEmitted, stats.DoctorsEmitted, len(batch.Specialties),
		stats.SkippedNoPhone, stats.SkippedBadAddress, stats.SkippedNoSpecialty)

	if *dryRun {
		return nil
	}
	if err := writeBatch(*output, batch); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "wrote %s\n", *output)
	return nil
}

func resolveSourceKey(selection string) (string, error) {
	switch strings.TrimSpace(selection) {
	case "vienna", doctors.SourceKeyVienna:
		return doctors.SourceKeyVienna, nil
	default:
		return "", fmt.Errorf("unsupported source %q (want vienna or vienna_arzttogd)", selection)
	}
}

func parseLanguages(raw string) ([]string, error) {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("-languages must be a non-empty comma-separated list")
	}
	return out, nil
}

func readOpeningHours(path string) (domain.OpeningHours, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return domain.OpeningHours{}, fmt.Errorf("read hours file: %w", err)
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var hours domain.OpeningHours
	if err := dec.Decode(&hours); err != nil {
		return domain.OpeningHours{}, errors.New("hours file is not a valid opening hours JSON")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return domain.OpeningHours{}, errors.New("hours file has trailing content")
	}
	if err := domain.ValidateOpeningHours(hours); err != nil {
		return domain.OpeningHours{}, fmt.Errorf("hours file invalid: %w", err)
	}
	return hours, nil
}

func writeBatch(path string, batch domain.DirectoryBatch) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create output: %w", err)
	}
	defer func() { _ = f.Close() }()
	enc := json.NewEncoder(f)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(batch); err != nil {
		return fmt.Errorf("encode output: %w", err)
	}
	return f.Close()
}

func databaseDSN() string {
	if dsn := strings.TrimSpace(os.Getenv("DOCTORS_POSTGRES_DSN")); dsn != "" {
		return dsn
	}
	return strings.TrimSpace(os.Getenv("INSTEADLY_POSTGRES_DSN"))
}
