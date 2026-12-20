// Command insteadly-directory-import is the operator-only reviewed directory import.
// It reads reviewed JSON, validates every record through the core validator and upserts
// the batch in one transaction. It rejects missing provenance, unverified/synthetic
// records, invalid opening hours and duplicate run IDs. It never flips a market gate:
// enabling a market remains a reviewed catalogue change. No real directory data is
// bundled; an operator supplies the reviewed file.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-directory-import:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("insteadly-directory-import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("file", "", "reviewed directory JSON file (required)")
	operator := fs.String("operator", "", "operator/actor recorded in the import run (required)")
	sourceName := fs.String("source-name", "", "reviewed directory source name (required)")
	sourceURL := fs.String("source-url", "", "reviewed directory source URL (required)")
	sourceLicense := fs.String("source-license", "", "reviewed directory licence (required)")
	dryRun := fs.Bool("dry-run", false, "validate only; do not write")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *file == "" || *operator == "" || *sourceName == "" || *sourceURL == "" || *sourceLicense == "" {
		return errors.New("-file, -operator, -source-name, -source-url and -source-license are required")
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		return fmt.Errorf("read reviewed file: %w", err)
	}
	dec := json.NewDecoder(ioReader(data))
	dec.DisallowUnknownFields()
	var batch domain.DirectoryBatch
	if err := dec.Decode(&batch); err != nil {
		return errors.New("reviewed directory file is not a valid strict directory batch")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("reviewed directory file has trailing content")
	}
	if err := directory.ValidateImportBatch(batch); err != nil {
		return fmt.Errorf("reviewed directory batch rejected: %w", err)
	}
	sum := sha256.Sum256(data)
	now := time.Now().UTC()
	runRecord := domain.DirectoryImportRun{
		ID:            domain.NewDirectoryImportRunID(),
		Operator:      *operator,
		SourceName:    *sourceName,
		SourceURL:     *sourceURL,
		SourceLicense: *sourceLicense,
		FileSHA256:    hex.EncodeToString(sum[:]),
		RecordCount:   len(batch.Practices) + len(batch.Doctors) + len(batch.Specialties),
		StartedAt:     now,
		CompletedAt:   now,
	}
	if err := directory.ValidateImportRun(runRecord); err != nil {
		return fmt.Errorf("import run rejected: %w", err)
	}
	if *dryRun {
		fmt.Fprintf(stdout, "validated %d practices, %d doctors, %d specialties (dry run)\n",
			len(batch.Practices), len(batch.Doctors), len(batch.Specialties))
		return nil
	}

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, closer, err := openDirectoryStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	if err := store.ImportDirectory(ctx, runRecord, batch); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "imported run %s: %d practices, %d doctors, %d specialties\n",
		runRecord.ID, len(batch.Practices), len(batch.Doctors), len(batch.Specialties))
	return nil
}

// openDirectoryStore opens the configured directory store. Production verifies the
// controlled compiled migration state and never auto-migrates; development/test keeps
// the startup migration behavior.
func openDirectoryStore(ctx context.Context, cfg config.Config) (ports.DirectoryStore, io.Closer, error) {
	switch cfg.Storage.Provider {
	case "local":
		store, err := local.New(cfg.Storage.Local.Dir)
		if err != nil {
			return nil, nil, err
		}
		return store, nopCloser{}, nil
	case "postgres":
		pg, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return nil, nil, err
		}
		if cfg.Environment == "production" {
			if err := pg.VerifyProductionReady(ctx); err != nil {
				_ = pg.Close()
				return nil, nil, err
			}
		} else if err := pg.Migrate(ctx); err != nil {
			_ = pg.Close()
			return nil, nil, err
		}
		return pg, pg, nil
	default:
		return nil, nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

// ioReader wraps a byte slice without importing bytes just for the reader.
type byteReader struct {
	data []byte
	pos  int
}

func ioReader(data []byte) *byteReader { return &byteReader{data: data} }

func (r *byteReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}
