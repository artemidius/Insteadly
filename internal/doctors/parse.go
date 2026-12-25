package doctors

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
)

// Parse reads one downloaded source into facility and optional doctor rows.
// Header keys in Payload are normalized; the original string values are kept.
func Parse(source Source, data []byte) ([]Facility, []Doctor, error) {
	var rows [][]string
	var err error
	switch source.Format {
	case FormatXLSX:
		rows, err = readXLSX(source, data)
	case FormatCSV:
		rows, err = readCSV(data)
	default:
		return nil, nil, fmt.Errorf("unsupported source format %q", source.Format)
	}
	if err != nil {
		return nil, nil, err
	}
	return parseRows(source, rows)
}

func readXLSX(source Source, data []byte) ([][]string, error) {
	file, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("open XLSX %s: %w", source.Key, err)
	}
	defer func() { _ = file.Close() }()
	rows, err := file.GetRows(source.Sheet)
	if err != nil {
		return nil, fmt.Errorf("read XLSX sheet %s/%s: %w", source.Key, source.Sheet, err)
	}
	return rows, nil
}

func readCSV(data []byte) ([][]string, error) {
	reader := csv.NewReader(bytes.NewReader(data))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read CSV: %w", err)
	}
	return rows, nil
}

func parseRows(source Source, rows [][]string) ([]Facility, []Doctor, error) {
	if source.HeaderRow < 1 || source.HeaderRow > len(rows) {
		return nil, nil, fmt.Errorf("%s: header row %d is outside the sheet with %d rows", source.Key, source.HeaderRow, len(rows))
	}
	headers := rows[source.HeaderRow-1]
	normalizedHeaders := make([]string, len(headers))
	seenHeaders := make(map[string]bool, len(headers))
	for i, header := range headers {
		key := headerKey(header, i)
		if seenHeaders[key] {
			return nil, nil, fmt.Errorf("%s: duplicate normalized header %q", source.Key, key)
		}
		seenHeaders[key] = true
		normalizedHeaders[i] = key
	}

	facilities := make([]Facility, 0, len(rows)-source.HeaderRow)
	doctors := make([]Doctor, 0)
	for rowIndex := source.HeaderRow; rowIndex < len(rows); rowIndex++ {
		row := rows[rowIndex]
		if emptyRow(row) {
			continue
		}
		values := make(map[string]string, len(normalizedHeaders))
		for i, key := range normalizedHeaders {
			values[key] = cell(row, i)
		}
		facility, doctor, err := parseRow(source, headers, values)
		if err != nil {
			return nil, nil, fmt.Errorf("%s row %d: %w", source.Key, rowIndex+1, err)
		}
		facilities = append(facilities, facility)
		if doctor != nil {
			doctors = append(doctors, *doctor)
		}
	}
	return facilities, doctors, nil
}

func parseRow(source Source, headers []string, row map[string]string) (Facility, *Doctor, error) {
	switch source.Kind {
	case KindHospital:
		facility, err := hospitalFacility(source, row)
		return facility, nil, err
	case KindOutpatient:
		facility, err := outpatientFacility(source, headers, row)
		return facility, nil, err
	case KindVienna:
		facility, doctor, err := viennaRows(source, row)
		if err != nil {
			return Facility{}, nil, err
		}
		return facility, &doctor, nil
	default:
		return Facility{}, nil, fmt.Errorf("unsupported source kind %q", source.Kind)
	}
}

func hospitalFacility(source Source, row map[string]string) (Facility, error) {
	id, err := requiredValue(row, "kanr")
	if err != nil {
		return Facility{}, err
	}
	name, err := requiredValue(row, "bezeichnung")
	if err != nil {
		return Facility{}, err
	}
	region := optionalValue(row, "bundesland")
	facility := baseFacility(source, id, RecordTypeHospital, name, row)
	facility.Region = region
	facility.Phone = optionalValue(row, "telefon")
	facility.Website = optionalValue(row, "website")
	facility.Address = Address{
		Line1:       optionalValue(row, "adresse"),
		Region:      region,
		CountryCode: "AT",
	}
	facility.Specialties = nonEmptyValues(
		optionalValue(row, "versorgungssektor"),
		optionalValue(row, "versorgungsbereich"),
	)
	return facility, nil
}

func outpatientFacility(source Source, headers []string, row map[string]string) (Facility, error) {
	id, err := requiredValue(row, "anr")
	if err != nil {
		return Facility{}, err
	}
	name, err := requiredValue(row, "bezeichnung")
	if err != nil {
		return Facility{}, err
	}
	region := optionalValue(row, "bundesland")
	facility := baseFacility(source, id, RecordTypeOutpatientClinic, name, row)
	facility.Region = region
	facility.Phone = optionalValue(row, "telefonnr")
	facility.Website = optionalValue(row, "website")
	facility.Address = Address{
		Line1:       optionalValue(row, "strasse"),
		PostalCode:  optionalValue(row, "postleitzahl"),
		City:        optionalValue(row, "ortsbezeichnung"),
		Region:      region,
		CountryCode: "AT",
	}
	for i, header := range headers {
		if i < source.SpecialtyStart {
			continue
		}
		if optionalValue(row, headerKey(header, i)) != "" {
			facility.Specialties = append(facility.Specialties, displayHeader(header))
		}
	}
	return facility, nil
}

func viennaRows(source Source, row map[string]string) (Facility, Doctor, error) {
	id, err := requiredValue(row, "fid")
	if err != nil {
		return Facility{}, Doctor{}, err
	}
	name, err := requiredValue(row, "name")
	if err != nil {
		return Facility{}, Doctor{}, err
	}
	address := Address{
		Line1:       optionalValue(row, "adresse"),
		Region:      "Wien",
		CountryCode: "AT",
	}
	specialty := optionalValue(row, "fach")
	facility := baseFacility(source, id, RecordTypeDoctorPractice, name, row)
	facility.Region = "Wien"
	facility.Phone = optionalValue(row, "telefon")
	facility.Website = optionalValue(row, "internet")
	facility.Address = address
	facility.Specialties = nonEmptyValues(specialty)
	facility.SourceGeometry = optionalValue(row, "shape")
	doctor := Doctor{
		FacilityID:         FacilityID(source.Key, id),
		SourceKey:          source.Key,
		SourceRecordID:     id,
		DisplayName:        name,
		Specialty:          specialty,
		Phone:              facility.Phone,
		Website:            facility.Website,
		Address:            address,
		Payload:            row,
		SourceGeometry:     facility.SourceGeometry,
		VerificationStatus: VerificationUnverified,
		IsSynthetic:        false,
	}
	return facility, doctor, nil
}

func baseFacility(source Source, id, recordType, name string, row map[string]string) Facility {
	return Facility{
		SourceKey:          source.Key,
		SourceRecordID:     id,
		RecordType:         recordType,
		CountryCode:        "AT",
		Name:               name,
		Payload:            row,
		VerificationStatus: VerificationUnverified,
		IsSynthetic:        false,
	}
}

func requiredValue(row map[string]string, key string) (string, error) {
	value := optionalValue(row, key)
	if value == "" {
		return "", fmt.Errorf("field %s is required", key)
	}
	return value, nil
}

func optionalValue(row map[string]string, key string) string {
	return strings.TrimSpace(row[key])
}

func nonEmptyValues(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

func headerKey(header string, index int) string {
	key := normalizeHeader(header)
	if key == "" {
		return fmt.Sprintf("column_%d", index+1)
	}
	return key
}

func normalizeHeader(value string) string {
	var out strings.Builder
	for _, r := range strings.ToLower(value) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func displayHeader(value string) string {
	return strings.Join(strings.Fields(value), " ")
}

func cell(row []string, index int) string {
	if index >= len(row) {
		return ""
	}
	return row[index]
}

func emptyRow(row []string) bool {
	for _, value := range row {
		if strings.TrimSpace(value) != "" {
			return false
		}
	}
	return true
}
