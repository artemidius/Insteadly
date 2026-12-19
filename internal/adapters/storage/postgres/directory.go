package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Store implements ports.DirectoryStore on Postgres, the production system of record.
var _ ports.DirectoryStore = (*Store)(nil)

const practiceColumns = `id, market_id, name, phone_e164, address_line1, address_line2,
	postal_code, city, district, country_code, languages, specialty_codes, opening_hours,
	source_name, source_url, source_license, source_record_id, last_verified_at,
	verification_status, is_synthetic, version, created_at, updated_at`

const doctorColumns = `id, practice_id, display_name, specialty_codes, languages,
	source_name, source_url, source_license, source_record_id, last_verified_at,
	verification_status, is_synthetic`

// ImportDirectory validates and upserts one reviewed batch in a transaction. The
// validator rejects unverified/synthetic records; no market gate is changed.
func (s *Store) ImportDirectory(ctx context.Context, run domain.DirectoryImportRun, batch domain.DirectoryBatch) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := directory.ValidateImportRun(run); err != nil {
		return err
	}
	if err := directory.ValidateImportBatch(batch); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: directory import begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	now := time.Now().UTC()
	if run.CompletedAt.IsZero() {
		run.CompletedAt = now
	}
	tag, err := tx.Exec(ctx, `INSERT INTO directory_import_runs
		(id, operator, source_name, source_url, source_license, file_sha256, record_count, started_at, completed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (id) DO NOTHING`,
		run.ID, run.Operator, run.SourceName, run.SourceURL, run.SourceLicense, run.FileSHA256,
		run.RecordCount, run.StartedAt.UTC(), run.CompletedAt.UTC())
	if err != nil {
		return fmt.Errorf("postgres: directory import run: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: directory import run %s: %w", run.ID, ports.ErrConflict)
	}
	for _, sp := range batch.Specialties {
		if _, err := tx.Exec(ctx, `INSERT INTO directory_specialties
			(market_id, code, label, version, active, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6)
			ON CONFLICT (market_id, code) DO UPDATE SET
				label = EXCLUDED.label, version = EXCLUDED.version, active = EXCLUDED.active, updated_at = EXCLUDED.updated_at`,
			sp.MarketID, sp.Code, sp.Label, sp.Version, sp.Active, now); err != nil {
			return fmt.Errorf("postgres: directory specialty: %w", err)
		}
	}
	for _, p := range batch.Practices {
		hours, err := json.Marshal(p.OpeningHours)
		if err != nil {
			return fmt.Errorf("postgres: directory practice hours: %w", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO directory_practices
			(id, market_id, name, phone_e164, address_line1, address_line2, postal_code, city, district,
			 country_code, languages, specialty_codes, opening_hours, source_name, source_url, source_license,
			 source_record_id, last_verified_at, verification_status, is_synthetic, version, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,1,$21,$21)
			ON CONFLICT (id) DO UPDATE SET
				market_id = EXCLUDED.market_id, name = EXCLUDED.name, phone_e164 = EXCLUDED.phone_e164,
				address_line1 = EXCLUDED.address_line1, address_line2 = EXCLUDED.address_line2,
				postal_code = EXCLUDED.postal_code, city = EXCLUDED.city, district = EXCLUDED.district,
				country_code = EXCLUDED.country_code, languages = EXCLUDED.languages,
				specialty_codes = EXCLUDED.specialty_codes, opening_hours = EXCLUDED.opening_hours,
				source_name = EXCLUDED.source_name, source_url = EXCLUDED.source_url,
				source_license = EXCLUDED.source_license, source_record_id = EXCLUDED.source_record_id,
				last_verified_at = EXCLUDED.last_verified_at, verification_status = EXCLUDED.verification_status,
				is_synthetic = EXCLUDED.is_synthetic, version = directory_practices.version + 1,
				updated_at = EXCLUDED.updated_at`,
			string(p.ID), p.MarketID, p.Name, p.PhoneE164, p.Address.Line1, p.Address.Line2,
			p.Address.PostalCode, p.Address.City, p.Address.District, p.Address.CountryCode,
			p.Languages, p.SpecialtyCodes, hours, p.Provenance.SourceName, p.Provenance.SourceURL,
			p.Provenance.SourceLicense, p.Provenance.SourceRecordID, p.Provenance.LastVerifiedAt.UTC(),
			string(p.VerificationStatus), p.IsSynthetic, now); err != nil {
			return fmt.Errorf("postgres: directory practice: %w", err)
		}
	}
	for _, d := range batch.Doctors {
		if _, err := tx.Exec(ctx, `INSERT INTO directory_doctors
			(id, practice_id, display_name, specialty_codes, languages, source_name, source_url,
			 source_license, source_record_id, last_verified_at, verification_status, is_synthetic, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			ON CONFLICT (id) DO UPDATE SET
				practice_id = EXCLUDED.practice_id, display_name = EXCLUDED.display_name,
				specialty_codes = EXCLUDED.specialty_codes, languages = EXCLUDED.languages,
				source_name = EXCLUDED.source_name, source_url = EXCLUDED.source_url,
				source_license = EXCLUDED.source_license, source_record_id = EXCLUDED.source_record_id,
				last_verified_at = EXCLUDED.last_verified_at, verification_status = EXCLUDED.verification_status,
				is_synthetic = EXCLUDED.is_synthetic, updated_at = EXCLUDED.updated_at`,
			string(d.ID), string(d.PracticeID), d.DisplayName, d.SpecialtyCodes, d.Languages,
			d.Provenance.SourceName, d.Provenance.SourceURL, d.Provenance.SourceLicense,
			d.Provenance.SourceRecordID, d.Provenance.LastVerifiedAt.UTC(),
			string(d.VerificationStatus), d.IsSynthetic, now); err != nil {
			return fmt.Errorf("postgres: directory doctor: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: directory import commit: %w", err)
	}
	return nil
}

// Search returns raw matching records for a market. Visibility remains the core service's
// rule; this query only applies the requested filters, lexical order and keyset page.
func (s *Store) Search(ctx context.Context, q domain.DirectoryQuery) (domain.DirectoryPage, error) {
	if err := ctx.Err(); err != nil {
		return domain.DirectoryPage{}, err
	}
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50
	}
	cursorName, cursorID := "", ""
	if q.Cursor != "" {
		name, id, ok := domain.DecodeDirectoryCursor(q.Cursor)
		if ok {
			cursorName, cursorID = name, string(id)
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT `+prefixed("p", practiceColumns)+`
		FROM directory_practices p
		WHERE p.market_id = $1
		  AND ($2 = '' OR position(lower($2) in lower(p.name)) > 0
		       OR position(lower($2) in lower(p.city)) > 0
		       OR position(lower($2) in lower(p.district)) > 0
		       OR EXISTS (SELECT 1 FROM directory_doctors d WHERE d.practice_id = p.id
		                  AND position(lower($2) in lower(d.display_name)) > 0)
		       OR EXISTS (SELECT 1 FROM directory_specialties sp WHERE sp.market_id = p.market_id
		                  AND sp.code = ANY(p.specialty_codes)
		                  AND position(lower($2) in lower(sp.label)) > 0))
		  AND ($3 = '' OR $3 = ANY(p.specialty_codes))
		  AND ($4 = '' OR lower(p.city) = lower($4))
		  AND ($5 = '' OR lower(p.district) = lower($5))
		  AND ($7 = '' OR (lower(p.name), p.id) > ($7, $8))
		ORDER BY lower(p.name), p.id
		LIMIT $6`,
		q.MarketID, q.Query, q.SpecialtyCode, q.City, q.District, limit, cursorName, cursorID)
	if err != nil {
		return domain.DirectoryPage{}, fmt.Errorf("postgres: directory search: %w", err)
	}
	practices := make([]domain.Practice, 0, limit)
	for rows.Next() {
		p, err := scanPractice(rows)
		if err != nil {
			rows.Close()
			return domain.DirectoryPage{}, fmt.Errorf("postgres: directory scan: %w", err)
		}
		practices = append(practices, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.DirectoryPage{}, fmt.Errorf("postgres: directory rows: %w", err)
	}
	if err := s.attachDoctors(ctx, practices); err != nil {
		return domain.DirectoryPage{}, err
	}
	if err := s.attachStoreLabels(ctx, q.MarketID, practices); err != nil {
		return domain.DirectoryPage{}, err
	}
	page := domain.DirectoryPage{Practices: practices}
	specialties, err := s.Specialties(ctx, q.MarketID)
	if err != nil {
		return domain.DirectoryPage{}, err
	}
	page.Specialties = specialties
	if len(practices) == limit {
		last := practices[len(practices)-1]
		page.NextCursor = domain.EncodeDirectoryCursor(last.Name, last.ID)
	}
	return page, nil
}

// GetPractice returns one practice with its doctors.
func (s *Store) GetPractice(ctx context.Context, id domain.PracticeID) (domain.Practice, error) {
	if err := ctx.Err(); err != nil {
		return domain.Practice{}, err
	}
	p, err := scanPractice(s.pool.QueryRow(ctx,
		`SELECT `+prefixed("p", practiceColumns)+` FROM directory_practices p WHERE p.id = $1`, string(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Practice{}, fmt.Errorf("postgres: practice %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.Practice{}, fmt.Errorf("postgres: get practice: %w", err)
	}
	practices := []domain.Practice{p}
	if err := s.attachDoctors(ctx, practices); err != nil {
		return domain.Practice{}, err
	}
	return practices[0], nil
}

// Specialties returns the raw taxonomy for a market.
func (s *Store) Specialties(ctx context.Context, marketID string) ([]domain.Specialty, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT market_id, code, label, version, active
		FROM directory_specialties WHERE market_id = $1 ORDER BY code`, marketID)
	if err != nil {
		return nil, fmt.Errorf("postgres: directory specialties: %w", err)
	}
	defer rows.Close()
	out := make([]domain.Specialty, 0)
	for rows.Next() {
		var sp domain.Specialty
		if err := rows.Scan(&sp.MarketID, &sp.Code, &sp.Label, &sp.Version, &sp.Active); err != nil {
			return nil, fmt.Errorf("postgres: scan specialty: %w", err)
		}
		out = append(out, sp)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: specialty rows: %w", err)
	}
	return out, nil
}

func (s *Store) attachDoctors(ctx context.Context, practices []domain.Practice) error {
	if len(practices) == 0 {
		return nil
	}
	ids := make([]string, 0, len(practices))
	for _, p := range practices {
		ids = append(ids, string(p.ID))
	}
	rows, err := s.pool.Query(ctx, `SELECT `+doctorColumns+`
		FROM directory_doctors WHERE practice_id = ANY($1) ORDER BY display_name, id`, ids)
	if err != nil {
		return fmt.Errorf("postgres: directory doctors: %w", err)
	}
	defer rows.Close()
	byPractice := make(map[domain.PracticeID][]domain.Doctor)
	for rows.Next() {
		var d domain.Doctor
		var id, practiceID, status string
		var lastVerified time.Time
		var isSynthetic bool
		if err := rows.Scan(&id, &practiceID, &d.DisplayName, &d.SpecialtyCodes, &d.Languages,
			&d.Provenance.SourceName, &d.Provenance.SourceURL, &d.Provenance.SourceLicense,
			&d.Provenance.SourceRecordID, &lastVerified, &status, &isSynthetic); err != nil {
			return fmt.Errorf("postgres: scan doctor: %w", err)
		}
		d.ID = domain.DoctorID(id)
		d.PracticeID = domain.PracticeID(practiceID)
		d.Provenance.LastVerifiedAt = lastVerified
		d.VerificationStatus = domain.VerificationStatus(status)
		d.IsSynthetic = isSynthetic
		byPractice[d.PracticeID] = append(byPractice[d.PracticeID], d)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("postgres: doctor rows: %w", err)
	}
	for i := range practices {
		practices[i].Doctors = byPractice[practices[i].ID]
	}
	return nil
}

func (s *Store) attachStoreLabels(ctx context.Context, marketID string, practices []domain.Practice) error {
	specialties, err := s.Specialties(ctx, marketID)
	if err != nil {
		return err
	}
	labels := make(map[string]string, len(specialties))
	for _, sp := range specialties {
		if sp.Active {
			labels[sp.Code] = sp.Label
		}
	}
	for i := range practices {
		labelsFor := make([]string, 0, len(practices[i].SpecialtyCodes))
		for _, code := range practices[i].SpecialtyCodes {
			if label, ok := labels[code]; ok {
				labelsFor = append(labelsFor, label)
			}
		}
		practices[i].SpecialtyLabels = labelsFor
	}
	return nil
}

func scanPractice(row rowScanner) (domain.Practice, error) {
	var p domain.Practice
	var id, status string
	var phone, a1, a2, postal, city, district, country, sn, su, sl, srid string
	var hours []byte
	var lastVerified time.Time
	var isSynthetic bool
	var version int32
	if err := row.Scan(&id, &p.MarketID, &p.Name, &phone, &a1, &a2, &postal, &city, &district,
		&country, &p.Languages, &p.SpecialtyCodes, &hours, &sn, &su, &sl, &srid,
		&lastVerified, &status, &isSynthetic, &version, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return domain.Practice{}, err
	}
	if err := json.Unmarshal(hours, &p.OpeningHours); err != nil {
		return domain.Practice{}, fmt.Errorf("decode opening hours: %w", err)
	}
	p.ID = domain.PracticeID(id)
	p.PhoneE164 = phone
	p.Address = domain.Address{Line1: a1, Line2: a2, PostalCode: postal, City: city, District: district, CountryCode: country}
	p.Provenance = domain.Provenance{
		SourceName: sn, SourceURL: su, SourceLicense: sl, SourceRecordID: srid, LastVerifiedAt: lastVerified,
	}
	p.VerificationStatus = domain.VerificationStatus(status)
	p.IsSynthetic = isSynthetic
	p.Version = int(version)
	return p, nil
}

// prefixed qualifies a comma-separated column list with a table alias.
func prefixed(alias, columns string) string {
	out := ""
	start := 0
	for i := 0; i <= len(columns); i++ {
		if i == len(columns) || columns[i] == ',' {
			part := columns[start:i]
			trimmed := ""
			for _, r := range part {
				if r == '\n' || r == '\t' || r == ' ' {
					continue
				}
				trimmed += string(r)
			}
			if trimmed != "" {
				if out != "" {
					out += ", "
				}
				out += alias + "." + trimmed
			}
			start = i + 1
		}
	}
	return out
}
