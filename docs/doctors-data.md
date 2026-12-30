# Doctors and facilities data import

**Status:** standalone first increment implemented and loaded into the local
`insteadly_dev` database on 2026-12-25. No website, HTTP API, application composition
root, or server migration path was changed. No production database was written and no
market or calling gate was enabled.

## Purpose and scope

This increment creates a separate landing area for Austrian doctor/facility source data.
It is intentionally an **unverified raw-data import**, not a production-ready calling
directory. The downloaded rows are not promoted to `verified`, and they are not callable
merely because they came from an official-looking source.

Included sources:

| Key | Source and sheet | Initial rows | What is stored |
|---|---|---:|---|
| `at_hospitals` | Austrian Health Ministry, hospitals, sheet `KA gesamt` | 254 | Hospital facility rows |
| `at_outpatient` | Austrian Health Ministry, independent outpatient clinics, sheet `Selbstst.Amb` | 945 | Outpatient facility rows and source specialty flags |
| `vienna_arzttogd` | City of Vienna open data, `ARZTOGD` CSV | 7,662 | One practice/location facility row and one individual doctor profile per source row |

The initial load therefore contains **8,861 facilities** and **7,662 doctor profiles**.
The Vienna source contains professional doctor names and business contact data; it is not
patient data, but it still needs appropriate personal-data handling and review.

Not included in this first increment:

- The hospital workbook's capacity/department sheets (`Standorte Akutversorgung` and
  `Rohdaten Standorte`). They are not needed for the initial facility/doctor landing set.
- A nationwide individual-doctor register. The Austrian Medical Chamber page is a search
  interface, not a documented bulk export, and bulk reuse permission was not established.
  It was not scraped.
- Phone normalization to E.164, address deduplication, geocoding, coordinate transformation,
  opening-hours inference, language inference, or real-time availability claims.
- Website/API changes, server wiring, market enablement, or outbound calls.

## Source manifest and downloads

The authoritative manifest is in `internal/doctors/sources.go`. The initial files were
cached under `data/doctors/raw/`; that directory is gitignored. Use `-download` to fetch
the files again rather than committing source data to the repository.

| Key | Local file | Source page |
|---|---|---|
| `at_hospitals` | `austrian_hospitals_2026-09-18.xlsx` | [Health Ministry hospital list](https://www.sozialministerium.gv.at/Themen/Gesundheit/Gesundheitssystem/Krankenanstalten/Krankenanstalten-und-selbststaendige-Ambulatorien-in-Oesterreich/Krankenanstalten-in-Oesterreich.html) |
| `at_outpatient` | `austrian_outpatient_clinics_2026-12-11.xlsx` | [Health Ministry outpatient list](https://www.sozialministerium.gv.at/Themen/Gesundheit/Gesundheitssystem/Krankenanstalten/Krankenanstalten-und-selbststaendige-Ambulatorien-in-Oesterreich/Selbststaendige-Ambulatorien-in-Oesterreich.html) |
| `vienna_arzttogd` | `vienna_doctor_practices.csv` | [Vienna doctor practice locations dataset](https://www.data.gv.at/katalog/dataset/fdcaabe5-0efd-4701-8fd9-49935c0d9cff) |

The direct download URLs, including dated file names and the Vienna WFS query, are kept
in the source manifest so an operator can update them deliberately when a publisher
rotates a file.

The importer records `source_license = unspecified` for these initial imports because an
explicit reuse licence was not verified during implementation. **That value is not
permission to redistribute the data.** License, provenance, privacy, and production-use
review remain required before production deployment or public redistribution.

Initial file hashes from the validated dry run:

```text
at_hospitals     13e618ab5eb52112f5863b7f9ac9d91053fbe00ad6e98159abca917fcbceb894
at_outpatient    bcf3590ccb848113bdd0749217c1fd653f1b8aefa3e4e42ff05497a214fa3130
vienna_arzttogd  08f8c0c1e1a84bd9822c8b99129fcb521a0d78f551279207e67899f8af346b79
```

## Module layout

```text
internal/doctors/
  model.go                 source/domain types and stable ID helpers
  sources.go               source manifest, local paths, and HTTP downloader
  parse.go                 XLSX/CSV parsing and source-specific mapping
  validate.go              structural and provenance validation
  parse_test.go            in-memory parser and validator tests
  postgres/
    store.go               standalone pgx pool, migration, upserts, and counts
    migrations/0001_initial.sql
cmd/insteadly-doctors-import/
  main.go                  operator-only download/parse/import command
docs/doctors-data.md       this runbook
```

The package uses `github.com/xuri/excelize/v2` for XLSX input and the Go standard CSV
reader for Vienna. It does not import the HTTP API, web app, or application composition
root.

## Postgres model

All objects are in the separate `doctors_data` schema:

- `doctors_data.import_runs` — source key/name/URL/license, file SHA-256, source/facility/
  doctor counts, and start/completion timestamps. Each source batch gets its own run row.
- `doctors_data.facilities` — one row per imported source row. The stable ID is
  `source_key:source_record_id`. It includes normalized address/specialty fields, the
  complete source row as JSONB in `payload`, optional raw `source_geometry`, and
  verification fields.
- `doctors_data.doctor_profiles` — individual doctor rows from Vienna. The stable ID is
  `source_key:doctor:source_record_id`; `facility_id` links to the corresponding facility.
- `doctors_data.schema_migrations` — the standalone migration sequence. It is deliberately
  separate from the server's `public.schema_migrations` sequence.

The initial schema has no PostGIS dependency. Vienna's original `SHAPE` value uses
**EPSG:31256** and is preserved as raw WKT in `source_geometry` and in the source payload.
It is not silently treated as WGS84. A later migration can add a `geography(Point,4326)`
column and perform an explicit `ST_Transform` after PostGIS availability and privileges
are confirmed.

### Verification and re-import behavior

- Every initial facility and doctor row has `verification_status = 'unverified'` and
  `is_synthetic = false`.
- The importer validates required source IDs/names, known record types, duplicate source
  IDs, counts, timestamps, and doctor-to-facility references before writing.
- Each source batch is imported in one transaction. The CLI parses and validates all
  selected sources before opening the database connection, so a parse/validation failure
  does not partially import the selection.
- Upserts are keyed by `(source_key, source_record_id)`. Re-importing updates source data
  and resets verification fields to the supplied values (currently `unverified`), so a
  refresh cannot silently inherit an old review decision.
- Import-run rows are audit history and are appended on each import. Facility and doctor
  counts remain stable when the same source is imported repeatedly; the number of import
  runs can grow.

## Operator commands

Run commands from the repository root. The CLI never accepts a DSN as a command-line
argument. It reads `DOCTORS_POSTGRES_DSN` first and falls back to the existing
`INSTEADLY_POSTGRES_DSN` variable.

### Validate without a database

```bash
go run ./cmd/insteadly-doctors-import \
  -input-dir data/doctors/raw \
  -dry-run
```

Expected initial output counts are 254 hospitals, 945 outpatient clinics, and 7,662
Vienna facility/doctor rows. No DSN or database connection is needed for this mode.

### Download and import

```bash
export DOCTORS_POSTGRES_DSN='host=/tmp user=q dbname=insteadly_dev sslmode=disable'
go run ./cmd/insteadly-doctors-import \
  -input-dir data/doctors/raw \
  -download
```

The local development database used for this increment was created separately with:

```bash
createdb --host=/tmp --username=q insteadly_dev
```

Do not create or select a database implicitly in the importer. For another environment,
set the appropriate DSN in the environment and review the target before running the
command. The same standalone schema and importer can be used later with an authorized
production DSN; production use still requires the normal owner, security, licensing, and
migration approvals.

Select a subset when needed:

```bash
go run ./cmd/insteadly-doctors-import -source hospitals -dry-run
go run ./cmd/insteadly-doctors-import -source vienna -dry-run
go run ./cmd/insteadly-doctors-import -source hospitals,vienna -dry-run
```

## Verification

The initial load was checked with read-only aggregate queries:

```text
database=insteadly_dev
facilities=8861
doctors=7662
import_runs=3
unverified_facilities=8861
unverified_doctors=7662
orphan_doctors=0
public_tables=0
```

The facility type counts were `hospital=254`, `outpatient_clinic=945`, and
`doctor_practice=7662`. `public_tables=0` confirms that this increment did not create or
modify the server's public schema in the development database.

Useful read-only checks for a future operator:

```bash
psql "$DOCTORS_POSTGRES_DSN" -c \
  "SELECT source_key, source_row_count, facility_count, doctor_count
   FROM doctors_data.import_runs ORDER BY source_key;"
psql "$DOCTORS_POSTGRES_DSN" -c \
  "SELECT record_type, count(*) FROM doctors_data.facilities
   GROUP BY record_type ORDER BY record_type;"
```

Do not print source rows or DSNs in logs or evidence.

## Focused checks

```bash
go test ./internal/doctors/... ./cmd/insteadly-doctors-import
go vet ./internal/doctors/... ./cmd/insteadly-doctors-import
```

## Promote to directory batch

Build a strict `DirectoryBatch` JSON from the landed rows, then import it with the
existing reviewed importer. Build never calls import and never writes directory tables.

```bash
go run ./cmd/insteadly-directory-build -output /tmp/dir-batch.json
go run ./cmd/insteadly-directory-import \
  -file /tmp/dir-batch.json \
  -operator <you> -source-name <name> -source-url <url> -source-license <licence>
```

`insteadly-directory-build` reads `DOCTORS_POSTGRES_DSN` (then `INSTEADLY_POSTGRES_DSN`),
promotes the `vienna_arzttogd` source by default, and skips incomplete rows. Use
`-dry-run` to validate without writing, and `-hours-json` / `-languages` to override the
explicit defaults.

## Production gates before using this data for calls

1. Confirm reuse licences and provenance for every source; replace `unspecified` with an
   reviewed licence/reference where required.
2. Review personal-data handling for doctor names and business contact details, and keep
   patient health data out of this landing schema.
3. Normalize and deduplicate facilities/doctors, validate phone numbers and addresses,
   and perform an explicit reviewed verification process.
4. Add and test the PostGIS coordinate transformation and spatial indexes separately.
5. Obtain owner authorization before writing to any production database. Do not infer
   authorization from the existence of `insteadly_prod` or from this local import.
