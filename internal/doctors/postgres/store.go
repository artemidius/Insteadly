// Package postgres implements the standalone doctors/facilities Postgres store.
// It owns a separate schema and migration sequence, leaving the server store and
// its controlled production migration path untouched.
package postgres

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/artemidius/insteadly/internal/doctors"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

const doctorsMigrationLockID int64 = 0x1dc7_0001

// Store owns one Postgres connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// New opens a store using a libpq DSN. The DSN is never logged by this package.
func New(ctx context.Context, dsn string) (*Store, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, errors.New("doctors postgres: DSN is required")
	}
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("doctors postgres: open pool: %w", err)
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, errors.New("doctors postgres: connection failed")
	}
	return &Store{pool: pool}, nil
}

// Close releases the connection pool.
func (s *Store) Close() {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
}

// Migrate applies only the standalone doctors_data migration. It does not touch
// the main schema_migrations table used by the server.
func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("doctors postgres: begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, doctorsMigrationLockID); err != nil {
		return fmt.Errorf("doctors postgres: migration lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS doctors_data`); err != nil {
		return fmt.Errorf("doctors postgres: create schema: %w", err)
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS doctors_data.schema_migrations (
		version integer PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("doctors postgres: create migration table: %w", err)
	}
	var applied bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM doctors_data.schema_migrations WHERE version = 1
	)`).Scan(&applied); err != nil {
		return fmt.Errorf("doctors postgres: check migration: %w", err)
	}
	if !applied {
		body, err := migrationFS.ReadFile("migrations/0001_initial.sql")
		if err != nil {
			return fmt.Errorf("doctors postgres: read migration: %w", err)
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			return fmt.Errorf("doctors postgres: apply migration: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO doctors_data.schema_migrations (version) VALUES (1)`); err != nil {
			return fmt.Errorf("doctors postgres: record migration: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("doctors postgres: commit migration: %w", err)
	}
	return nil
}

// ImportBatch validates and atomically upserts one source batch. Re-importing a
// source row resets its verification fields to the supplied (normally unverified)
// values, preventing a refresh from inheriting an old review decision.
func (s *Store) ImportBatch(ctx context.Context, run doctors.ImportRun, facilities []doctors.Facility, doctorRows []doctors.Doctor) error {
	if err := doctors.ValidateBatch(run, facilities, doctorRows); err != nil {
		return fmt.Errorf("doctors postgres: invalid batch: %w", err)
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("doctors postgres: begin import: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `INSERT INTO doctors_data.import_runs (
		id, source_key, source_name, source_url, source_license, file_sha256,
		source_row_count, facility_count, doctor_count, started_at, completed_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		run.ID, run.SourceKey, run.SourceName, run.SourceURL, run.SourceLicense, run.FileSHA256,
		run.SourceRowCount, run.FacilityCount, run.DoctorCount, run.StartedAt.UTC(), run.CompletedAt.UTC(),
	); err != nil {
		return fmt.Errorf("doctors postgres: insert import run: %w", err)
	}

	for _, facility := range facilities {
		address, err := json.Marshal(facility.Address)
		if err != nil {
			return fmt.Errorf("doctors postgres: marshal facility address %s: %w", facility.SourceRecordID, err)
		}
		specialties := facility.Specialties
		if specialties == nil {
			specialties = []string{}
		}
		specialtyJSON, err := json.Marshal(specialties)
		if err != nil {
			return fmt.Errorf("doctors postgres: marshal facility specialties %s: %w", facility.SourceRecordID, err)
		}
		payload := facility.Payload
		if payload == nil {
			payload = map[string]string{}
		}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("doctors postgres: marshal facility payload %s: %w", facility.SourceRecordID, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO doctors_data.facilities (
			id, import_run_id, source_key, source_record_id, record_type, country_code,
			region, name, phone, website, address, specialties, payload, source_geometry,
			verification_status, is_synthetic
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		ON CONFLICT (source_key, source_record_id) DO UPDATE SET
			import_run_id = EXCLUDED.import_run_id,
			record_type = EXCLUDED.record_type,
			country_code = EXCLUDED.country_code,
			region = EXCLUDED.region,
			name = EXCLUDED.name,
			phone = EXCLUDED.phone,
			website = EXCLUDED.website,
			address = EXCLUDED.address,
			specialties = EXCLUDED.specialties,
			payload = EXCLUDED.payload,
			source_geometry = EXCLUDED.source_geometry,
			verification_status = EXCLUDED.verification_status,
			is_synthetic = EXCLUDED.is_synthetic,
			updated_at = now()`,
			doctors.FacilityID(facility.SourceKey, facility.SourceRecordID), run.ID,
			facility.SourceKey, facility.SourceRecordID, facility.RecordType, facility.CountryCode,
			facility.Region, facility.Name, facility.Phone, facility.Website, address, specialtyJSON,
			payloadJSON, nullableString(facility.SourceGeometry), facility.VerificationStatus, facility.IsSynthetic,
		); err != nil {
			return fmt.Errorf("doctors postgres: upsert facility %s: %w", facility.SourceRecordID, err)
		}
	}

	for _, doctor := range doctorRows {
		address, err := json.Marshal(doctor.Address)
		if err != nil {
			return fmt.Errorf("doctors postgres: marshal doctor address %s: %w", doctor.SourceRecordID, err)
		}
		payload := doctor.Payload
		if payload == nil {
			payload = map[string]string{}
		}
		payloadJSON, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("doctors postgres: marshal doctor payload %s: %w", doctor.SourceRecordID, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO doctors_data.doctor_profiles (
			id, import_run_id, facility_id, source_key, source_record_id, display_name,
			specialty, phone, website, address, payload, source_geometry,
			verification_status, is_synthetic
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		ON CONFLICT (source_key, source_record_id) DO UPDATE SET
			import_run_id = EXCLUDED.import_run_id,
			facility_id = EXCLUDED.facility_id,
			display_name = EXCLUDED.display_name,
			specialty = EXCLUDED.specialty,
			phone = EXCLUDED.phone,
			website = EXCLUDED.website,
			address = EXCLUDED.address,
			payload = EXCLUDED.payload,
			source_geometry = EXCLUDED.source_geometry,
			verification_status = EXCLUDED.verification_status,
			is_synthetic = EXCLUDED.is_synthetic,
			updated_at = now()`,
			doctors.DoctorID(doctor.SourceKey, doctor.SourceRecordID), run.ID, nullableString(doctor.FacilityID),
			doctor.SourceKey, doctor.SourceRecordID, doctor.DisplayName, doctor.Specialty,
			doctor.Phone, doctor.Website, address, payloadJSON, nullableString(doctor.SourceGeometry),
			doctor.VerificationStatus, doctor.IsSynthetic,
		); err != nil {
			return fmt.Errorf("doctors postgres: upsert doctor %s: %w", doctor.SourceRecordID, err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("doctors postgres: commit import: %w", err)
	}
	return nil
}

// Counts returns aggregate counts without selecting source row contents.
func (s *Store) Counts(ctx context.Context) (doctors.Counts, error) {
	var result doctors.Counts
	var facilities, doctorRows, runs, unverifiedFacilities, unverifiedDoctors int64
	err := s.pool.QueryRow(ctx, `SELECT
		(SELECT count(*) FROM doctors_data.facilities),
		(SELECT count(*) FROM doctors_data.doctor_profiles),
		(SELECT count(*) FROM doctors_data.import_runs),
		(SELECT count(*) FROM doctors_data.facilities WHERE verification_status = 'unverified'),
		(SELECT count(*) FROM doctors_data.doctor_profiles WHERE verification_status = 'unverified')`).
		Scan(&facilities, &doctorRows, &runs, &unverifiedFacilities, &unverifiedDoctors)
	if err != nil {
		return doctors.Counts{}, fmt.Errorf("doctors postgres: counts: %w", err)
	}
	result.Facilities = int(facilities)
	result.Doctors = int(doctorRows)
	result.ImportRuns = int(runs)
	result.UnverifiedFacilities = int(unverifiedFacilities)
	result.UnverifiedDoctors = int(unverifiedDoctors)
	return result, nil
}

// LatestImportRun returns the most recent import run for a source, or a clear
// error when none exists.
func (s *Store) LatestImportRun(ctx context.Context, sourceKey string) (doctors.ImportRun, error) {
	var run doctors.ImportRun
	err := s.pool.QueryRow(ctx, `SELECT
		id, source_key, source_name, source_url, source_license, file_sha256,
		source_row_count, facility_count, doctor_count, started_at, completed_at
		FROM doctors_data.import_runs
		WHERE source_key = $1
		ORDER BY completed_at DESC, id DESC
		LIMIT 1`, sourceKey).
		Scan(&run.ID, &run.SourceKey, &run.SourceName, &run.SourceURL, &run.SourceLicense,
			&run.FileSHA256, &run.SourceRowCount, &run.FacilityCount, &run.DoctorCount,
			&run.StartedAt, &run.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return doctors.ImportRun{}, fmt.Errorf("doctors postgres: no import run for source %q", sourceKey)
	}
	if err != nil {
		return doctors.ImportRun{}, fmt.Errorf("doctors postgres: latest import run: %w", err)
	}
	return run, nil
}

// ListFacilities returns all facility rows for a source, unmarshalling the
// JSONB columns the same way ImportBatch stored them.
func (s *Store) ListFacilities(ctx context.Context, sourceKey string) ([]doctors.Facility, error) {
	rows, err := s.pool.Query(ctx, `SELECT
		source_key, source_record_id, record_type, country_code, region, name,
		phone, website, address, specialties, payload, source_geometry,
		verification_status, is_synthetic
		FROM doctors_data.facilities
		WHERE source_key = $1
		ORDER BY source_record_id`, sourceKey)
	if err != nil {
		return nil, fmt.Errorf("doctors postgres: list facilities: %w", err)
	}
	defer rows.Close()
	var facilities []doctors.Facility
	for rows.Next() {
		var f doctors.Facility
		var addressJSON, specialtiesJSON, payloadJSON []byte
		var sourceGeometry *string
		if err := rows.Scan(&f.SourceKey, &f.SourceRecordID, &f.RecordType, &f.CountryCode,
			&f.Region, &f.Name, &f.Phone, &f.Website, &addressJSON, &specialtiesJSON,
			&payloadJSON, &sourceGeometry, &f.VerificationStatus, &f.IsSynthetic); err != nil {
			return nil, fmt.Errorf("doctors postgres: scan facility: %w", err)
		}
		if err := json.Unmarshal(addressJSON, &f.Address); err != nil {
			return nil, fmt.Errorf("doctors postgres: unmarshal facility address: %w", err)
		}
		if err := json.Unmarshal(specialtiesJSON, &f.Specialties); err != nil {
			return nil, fmt.Errorf("doctors postgres: unmarshal facility specialties: %w", err)
		}
		if err := json.Unmarshal(payloadJSON, &f.Payload); err != nil {
			return nil, fmt.Errorf("doctors postgres: unmarshal facility payload: %w", err)
		}
		if sourceGeometry != nil {
			f.SourceGeometry = *sourceGeometry
		}
		facilities = append(facilities, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("doctors postgres: list facilities: %w", err)
	}
	return facilities, nil
}

// ListDoctors returns all doctor rows for a source, unmarshalling the JSONB
// columns the same way ImportBatch stored them.
func (s *Store) ListDoctors(ctx context.Context, sourceKey string) ([]doctors.Doctor, error) {
	rows, err := s.pool.Query(ctx, `SELECT
		source_key, source_record_id, facility_id, display_name, specialty, phone,
		website, address, payload, source_geometry, verification_status, is_synthetic
		FROM doctors_data.doctor_profiles
		WHERE source_key = $1
		ORDER BY source_record_id`, sourceKey)
	if err != nil {
		return nil, fmt.Errorf("doctors postgres: list doctors: %w", err)
	}
	defer rows.Close()
	var doctorRows []doctors.Doctor
	for rows.Next() {
		var d doctors.Doctor
		var addressJSON, payloadJSON []byte
		var facilityID, sourceGeometry *string
		if err := rows.Scan(&d.SourceKey, &d.SourceRecordID, &facilityID, &d.DisplayName,
			&d.Specialty, &d.Phone, &d.Website, &addressJSON, &payloadJSON, &sourceGeometry,
			&d.VerificationStatus, &d.IsSynthetic); err != nil {
			return nil, fmt.Errorf("doctors postgres: scan doctor: %w", err)
		}
		if err := json.Unmarshal(addressJSON, &d.Address); err != nil {
			return nil, fmt.Errorf("doctors postgres: unmarshal doctor address: %w", err)
		}
		if err := json.Unmarshal(payloadJSON, &d.Payload); err != nil {
			return nil, fmt.Errorf("doctors postgres: unmarshal doctor payload: %w", err)
		}
		if facilityID != nil {
			d.FacilityID = *facilityID
		}
		if sourceGeometry != nil {
			d.SourceGeometry = *sourceGeometry
		}
		doctorRows = append(doctorRows, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("doctors postgres: list doctors: %w", err)
	}
	return doctorRows, nil
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
