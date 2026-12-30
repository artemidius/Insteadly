# PR 1 — Promote `doctors_data` into a strict `DirectoryBatch`

**Status:** planned · 2026-12-30  
**Base:** `main` `cc61951`  
**Parent plan:** [7d-directory-calls.md](./7d-directory-calls.md) (PR 1 only)  
**Out of scope:** migrations, dialing/telephony/scheduler/speech/dialogue, provider adapters, prices, market enablement, shipping-seed edits, wiring into the HTTP server. The existing `insteadly-directory-import` remains the only writer into directory tables.

## Goal

One-way, pure, testable promotion from the standalone `doctors_data` schema into a JSON `domain.DirectoryBatch` that already passes `directory.ValidateImportBatch`. One operator command reads Postgres and writes that batch file. Incomplete rows are **skipped**, never guessed.

Operator flow after this PR:

```bash
go run ./cmd/insteadly-directory-build -output /tmp/dir-batch.json ...
go run ./cmd/insteadly-directory-import -file /tmp/dir-batch.json -operator ... -source-name ... -source-url ... -source-license ...
```

Build does **not** call import. Import stays unchanged.

## Decisions (locked)

| Topic | Decision |
|---|---|
| Default source | `vienna_arzttogd` only (`-source vienna`). Hospitals/outpatient are national switchboards / incomplete for `at-vienna` and stay out of the default path. Optional later via explicit source keys, not this PR’s default. |
| Market | `-market at-vienna` (default). Every emitted practice uses this `market_id`. |
| IDs | Reuse landing IDs: practice `id = doctors.FacilityID(source_key, source_record_id)` → `vienna_arzttogd:ARZTOGD.…`; doctor `id = doctors.DoctorID(...)` → `vienna_arzttogd:doctor:ARZTOGD.…`. Text PKs already accept these; stable across re-import/upsert. |
| Verification | Incomplete rows are omitted. Every emitted practice/doctor is `verification_status=verified`, `is_synthetic=false`. Never emit `unverified` into the batch (validator rejects it). |
| Hours / languages | Not in source. **Required promotion inputs** (CLI flags / defaults below). Same values applied to every promoted practice and its doctors. |
| Specialty taxonomy | Emit `DirectoryBatch.Specialties` for every code used. Version constant `promote-at-vienna-1`. Active=true. Codes are English snake_case (extends the demo trio). |
| Provenance | Per record from the latest `doctors_data.import_runs` row for that `source_key` (name, URL, license) + `source_record_id`. `last_verified_at` = promotion clock (`time.Now().UTC()` at build). If license is still `unspecified`, still copy it — import operator must supply reviewed run-level license separately; do not invent a licence. |
| Store reads | `doctors_data` store today has write/counts only. Add read helpers (no schema change). |
| Package boundary | Pure transform lives under `internal/doctors/promote` (does not import HTTP/app). Core `directory.ValidateImportBatch` is the acceptance gate. |

## Mapping table (implement exactly)

| Directory field | Source | Rule |
|---|---|---|
| `practice.id` | `source_key` + `source_record_id` | `doctors.FacilityID` |
| `doctor.id` | same | `doctors.DoctorID` |
| `doctor.practice_id` | facility id | Must equal promoted practice id; drop orphan doctors |
| `name` / `display_name` | `facilities.name` / `doctor_profiles.display_name` | Trim; skip if empty |
| `phone_e164` | facility/doctor `phone` | `NormalizePhoneE164` (below); doctor falls back to facility phone; skip practice if unusable |
| `address` | facility address JSON + Vienna `ADRESSE` shape | `SplitViennaAddress` (below) |
| `opening_hours` | promotion options | Required; default weekday profile if flag omitted |
| `languages` | promotion options | Required non-empty BCP-47-ish tags, default `de` |
| `specialty_codes` | facility `specialties[]` and/or doctor `specialty` | `MapSpecialtyCodes`; skip if none map |
| `provenance` | latest import_run + record id | See above |
| `specialties[]` taxonomy rows | union of mapped codes | One row per code for the market |

### E.164 — `NormalizePhoneE164(raw, defaultAreaCode string) (e164 string, ok bool)`

`defaultAreaCode` for `at-vienna` is `"1"` (Vienna). Pattern after success must match core `^\+[1-9][0-9]{6,14}$`.

1. Trim; strip spaces, `-`, `(`, `)`, `/`, `.`.
2. Empty → not ok.
3. If already matches E.164 regex → ok.
4. If starts with `00`, replace prefix with `+`, then re-check digits-only tail; validate E.164.
5. If starts with `+`, keep `+` and digits only; validate.
6. If starts with `0`, convert to `+43` + digits after the trunk `0`; validate.
7. If all digits and starts with `43`, prefix `+`; validate.
8. If all digits, length 5–8, and `defaultAreaCode != ""`: form `+43` + `defaultAreaCode` + digits (explicit Vienna local rule for this market only — document in code comment). Validate.
9. Otherwise not ok — **skip**, do not invent country/area.

Reject numbers that normalize but fail the regex. No SMS/fax heuristics beyond the above.

### Address — `SplitViennaAddress(line1, postal, city, region, country string) (domain.Address, ok bool)`

Vienna ARZTOGD lines look like `19., Heiligenstädter Str. 46-48/5.Stock` (all 7,662 rows match `NN., …`).

1. Prefer structured fields when present: if `postal` and `city` and a street `line1` without the district prefix are already set (outpatient shape), use them with `country_code=AT` (or given), `district` from region/district if any.
2. Else match `^(\d{2})\.\s*,\s*(.+)$` on `line1` (or the raw address line):
   - `district` = the two-digit capture (e.g. `"19"`).
   - `line1` = street capture (trimmed); must be non-empty.
   - `postal_code` = `1` + district + `0` (e.g. `19` → `1190`). Only for districts `01`–`23`; otherwise not ok.
   - `city` = `Wien` if empty.
   - `country_code` = `AT` if empty.
3. Require final `line1`, `postal_code`, `city`, `country_code` non-empty (validator contract). Else not ok → skip.
4. Do not geocode. Do not parse floor/door into `line2` unless trivially split later; leave `line2` empty in v1.

### Specialty taxonomy — `MapSpecialtyCodes(texts []string) []string`

Normalize each input: trim, lowercase, fold `ä→ae`, `ö→oe`, `ü→ue`, `ß→ss`, collapse spaces.

**Exact map** (after normalize) — include at least these Vienna top strings:

| Source (normalized examples) | Code | Label |
|---|---|---|
| `allgemeinmedizin`, `allgemein- und familienmedizin` | `general_medicine` | General medicine |
| `innere medizin` (+ subspecialty prefixes that start with it when no tighter match) | `internal_medicine` | Internal medicine |
| `frauenheilkunde u. geburtshilfe`, `frauenheilkunde und geburtshilfe` | `gynecology` | Gynecology and obstetrics |
| `allgemeine chirurgie u. viszeralchirurgie`, `chirurgie` | `surgery` | Surgery |
| `orthopaedie u. orthopaedische chirurgie`, `orthopaedie und traumatologie` | `orthopedics` | Orthopedics |
| `kinder- u. jugendheilkunde`, `kinderheilkunde` | `pediatrics` | Pediatrics |
| `augenheilkunde u. optometrie` | `ophthalmology` | Ophthalmology |
| `haut- u. geschlechtskrankheiten` | `dermatology` | Dermatology |
| `psychiatrie u. psychotherapeutische medizin`, `psychiatrie` | `psychiatry` | Psychiatry |
| `hals-, nasen- u. ohrenheilkunde` | `ent` | ENT |
| `urologie` | `urology` | Urology |
| `neurologie` | `neurology` | Neurology |
| `unfallchirurgie` | `trauma_surgery` | Trauma surgery |
| `plastische, rekonstruktive u. aesthetische chirurgie` | `plastic_surgery` | Plastic surgery |
| `anaesthesiologie u. intensivmedizin` | `anesthesiology` | Anesthesiology |
| `radiologie` | `radiology` | Radiology |
| `physikalische medizin u. allgemeine rehabilitation` | `physical_medicine` | Physical medicine |
| `neurochirurgie` | `neurosurgery` | Neurosurgery |
| `lungenkrankheiten` | `pulmonology` | Pulmonology |
| `medizinische u. chemische labordiagnostik` | `lab_diagnostics` | Laboratory diagnostics |

**Compound rows** with explicit dual entries (e.g. `psychiatrie und neurologie`, `neurologie und psychiatrie`) → both `psychiatry` and `neurology`.

**Keyword fallback** (only if exact map misses): ordered keyword → code list (first wins per text, can accumulate across texts):  
`haut`→dermatology, `kinder`→pediatrics, `allgemein`/`hausarzt`→general_medicine, `augen`→ophthalmology, `orthop`→orthopedics, `urolog`→urology, `neuro` (but not neurochirurgie already handled), `hno`/`ohren`→ent, `gyn`/`frauen`→gynecology, `chirurgie`→surgery, `innere`→internal_medicine.

**Skip tokens:** empty, `unbekannt`, `approbierte*r aerzt*in` / approbierte without a specialty — do not map to general_medicine by guess.

Deduplicate codes preserving first-seen order. Empty result → row skipped.

`TaxonomyEntries(marketID, codes) []domain.Specialty` builds rows with `version=promote-at-vienna-1`, labels from the table above, `active=true`. Unknown code must not appear (mapper only emits table codes).

### Opening hours / languages

```go
type Options struct {
    MarketID       string              // default "at-vienna"
    SourceKey      string              // default doctors.SourceKeyVienna
    Languages      []string            // default []string{"de"}
    OpeningHours   domain.OpeningHours // required non-zero
    DefaultAreaCode string             // default "1" for at-vienna
    Now            time.Time           // injectable for tests; default time.Now().UTC()
}
```

**Default hours** (used when CLI does not pass `-hours-json`): timezone `Europe/Vienna`; days Mon–Fri (1–5); ranges `09:00–12:00` and `13:00–17:00`. Must pass `domain.ValidateOpeningHours`. This is an **explicit operator default**, not inferred from source data — document that on the flag help text.

Languages: comma-separated `-languages de,en`; trim; reject empty list.

### Completeness gate (skip reasons)

A facility becomes a practice only if all succeed: name, phone E.164, address split, ≥1 specialty code, ≥1 language, valid opening hours, provenance fields non-empty.  
A doctor is emitted only if its practice was promoted and doctor has display name, ≥1 specialty (doctor text else facility codes), ≥1 language, provenance. Doctor without phone uses practice phone only for practice; doctors have no phone field in domain.

Collect `Stats`: `FacilitiesSeen`, `PracticesEmitted`, `DoctorsEmitted`, `SkippedNoPhone`, `SkippedBadAddress`, `SkippedNoSpecialty`, `SkippedNoName`, etc.

### Batch assembly — signature

```go
// Package promote
func BuildBatch(
    run doctors.ImportRun,          // latest run for provenance template
    facilities []doctors.Facility,
    doctorRows []doctors.Doctor,
    opt Options,
) (domain.DirectoryBatch, Stats, error)
```

- Filter input to `opt.SourceKey` (and non-synthetic).
- Index doctors by `FacilityID`.
- Deterministic order: practices sorted by `id`, doctors by `id`, specialties by `code`.
- `error` only for programmer/config problems (invalid default hours, empty market/languages). Skip reasons are stats, not errors.
- After build, callers run `directory.ValidateImportBatch(batch)` (CLI always does before write).

## New / touched files

| Path | Role |
|---|---|
| `internal/doctors/promote/promote.go` | `Options`, `Stats`, `BuildBatch` |
| `internal/doctors/promote/phone.go` | `NormalizePhoneE164` |
| `internal/doctors/promote/address.go` | `SplitViennaAddress` |
| `internal/doctors/promote/specialty.go` | exact/keyword maps, `MapSpecialtyCodes`, `TaxonomyEntries` |
| `internal/doctors/promote/promote_test.go` | build + ValidateImportBatch dry run, stable ids, re-build equality |
| `internal/doctors/promote/phone_test.go` | E.164 cases |
| `internal/doctors/promote/address_test.go` | district/postal splits + reject |
| `internal/doctors/promote/specialty_test.go` | exact, compound, keyword, skip unknown |
| `internal/doctors/postgres/store.go` | add read API (below) |
| `cmd/insteadly-directory-build/main.go` | operator CLI |
| `docs/doctors-data.md` | short “Promote to directory batch” section (commands only) |

**Do not edit:** `cmd/insteadly-directory-import`, `internal/core/directory/import.go` validator semantics, embedded shipping seed, demo/fixture JSON except if a test wants a local golden snippet under `promote/`.

### Store read API

```go
func (s *Store) LatestImportRun(ctx context.Context, sourceKey string) (doctors.ImportRun, error)
func (s *Store) ListFacilities(ctx context.Context, sourceKey string) ([]doctors.Facility, error)
func (s *Store) ListDoctors(ctx context.Context, sourceKey string) ([]doctors.Doctor, error)
```

- `LatestImportRun`: `ORDER BY completed_at DESC, id DESC LIMIT 1`; `pgx.ErrNoRows` → clear error “no import run for source”.
- List queries select the columns already written by `ImportBatch`, unmarshal `address`/`specialties`/`payload` JSONB the same way they were stored.
- No new migration.

### CLI `insteadly-directory-build`

Flags:

| Flag | Default | Notes |
|---|---|---|
| `-output` | required | JSON path for `DirectoryBatch` (`json.Encoder`, no HTML escape) |
| `-source` | `vienna` | accepts `vienna` / `vienna_arzttogd` |
| `-market` | `at-vienna` | |
| `-languages` | `de` | comma-separated |
| `-hours-json` | empty | if empty, use default weekday profile; if set, file must decode to `domain.OpeningHours` |
| `-dry-run` | false | build + `ValidateImportBatch`; print stats; do not write |
| DSN | env | `DOCTORS_POSTGRES_DSN` then `INSTEADLY_POSTGRES_DSN` (same as doctors-import); never log DSN |

Stdout summary example:  
`promoted practices=N doctors=M specialties=K skipped_phone=A skipped_address=B skipped_specialty=C`.

Exit non-zero if config invalid, DB error, or `ValidateImportBatch` fails.

## Test plan (Coder must implement)

1. **E.164** table-driven: `+43 1 3323322` → `+4313323322`; `01 934 62 38` → `+4319346238`; `0664 4372244` → `+436644372244`; `00 43 1 …`; bare `2045955` + area `1` → `+4312045955`; empty/garbage → not ok; already-valid E.164 unchanged.
2. **Address**: `19., Heiligenstädter Str. 46-48/5.Stock` → district `19`, line1 street, postal `1190`, city `Wien`, country `AT`; `01., …` → `1010`; reject missing street / non-01–23 district.
3. **Specialty**: `Allgemeinmedizin` → `general_medicine`; `Haut- u. Geschlechtskrankheiten` → `dermatology`; `Kinder- u. Jugendheilkunde` → `pediatrics`; `Psychiatrie und Neurologie` → both; `unbekannt` → none; outpatient-style `Chirurgie` → `surgery`.
4. **Stable ids**: same facility/doctor inputs → identical practice/doctor ids (`FacilityID`/`DoctorID`); second `BuildBatch` deep-equal batch (inject fixed `Now`).
5. **Re-import stability**: ids depend only on source_key+source_record_id, not on run id or clock (except `last_verified_at`).
6. **Skip path**: no phone / bad address / unmappable specialty → absent from batch; stats incremented; no error.
7. **Dry ValidateImportBatch**: one minimal in-memory facility+doctor with complete fields → `BuildBatch` then `directory.ValidateImportBatch` returns nil; specialties non-empty; verification verified; not synthetic.
8. Package tests only under `internal/doctors/promote` (+ store read test optional with existing postgres test pattern if present; pure tests must not need DB).

Commands:

```bash
go test ./internal/doctors/promote/ ./internal/doctors/...
go vet ./internal/doctors/promote/ ./cmd/insteadly-directory-build
go run ./cmd/insteadly-directory-build -dry-run   # against local DSN when available
```

## Risks

1. **Phone coverage is tiny** (~177/7662 Vienna rows have any phone). Promotion will look “empty” unless operators add phones later or accept a small callable set — by design, do not scrape or guess.
2. **Bare local numbers** use Vienna area code `1`; wrong for non-Vienna digits mistakenly left in the feed. Mitigate by defaulting source to Vienna only and documenting the rule; prefer numbers that already carry `0`/`+43`.
3. **Specialty long-tail** (many rare `fach` strings) will be skipped until the map grows. Prefer skip over forced `general_medicine`.
4. **Licence still `unspecified`** on landing runs — promotion copies it into provenance; production use still needs a real licence review at import-operator time (existing gate).

## Explicit non-goals (this PR)

- Enabling `at-vienna` or `arrange-calls` (PR 2).
- Calling `ImportDirectory` or writing directory tables from the build command.
- Changing `ValidateImportBatch` or directory schema.
- Deduplicating multi-FID practices that share a phone/address.
- PostGIS / coordinates.
- Promoting hospitals/outpatient by default.
