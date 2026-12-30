package promote

import (
	"regexp"
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// viennaDistrictPrefix matches Vienna ARZTOGD address lines of the form
// "19., Heiligenstädter Str. 46-48/5.Stock".
var viennaDistrictPrefix = regexp.MustCompile(`^(\d{2})\.\s*,\s*(.+)$`)

// SplitViennaAddress turns a source address into a validated domain.Address.
// It prefers already-structured fields (outpatient shape) and otherwise parses
// the Vienna district prefix. It never geocodes.
func SplitViennaAddress(line1, postal, city, region, country string) (domain.Address, bool) {
	line1 = strings.TrimSpace(line1)
	postal = strings.TrimSpace(postal)
	city = strings.TrimSpace(city)
	region = strings.TrimSpace(region)
	country = strings.TrimSpace(country)

	// Structured fields already present and no district prefix: use them.
	if postal != "" && city != "" && line1 != "" && !viennaDistrictPrefix.MatchString(line1) {
		countryCode := country
		if countryCode == "" {
			countryCode = "AT"
		}
		addr := domain.Address{
			Line1:       line1,
			PostalCode:  postal,
			City:        city,
			District:    region,
			CountryCode: countryCode,
		}
		if validAddress(addr) {
			return addr, true
		}
		return domain.Address{}, false
	}

	m := viennaDistrictPrefix.FindStringSubmatch(line1)
	if m == nil {
		return domain.Address{}, false
	}
	district := m[1]
	if district < "01" || district > "23" {
		return domain.Address{}, false
	}
	street := strings.TrimSpace(m[2])
	if street == "" {
		return domain.Address{}, false
	}
	cityValue := city
	if cityValue == "" {
		cityValue = "Wien"
	}
	countryCode := country
	if countryCode == "" {
		countryCode = "AT"
	}
	addr := domain.Address{
		Line1:       street,
		PostalCode:  "1" + district + "0",
		City:        cityValue,
		District:    district,
		CountryCode: countryCode,
	}
	if !validAddress(addr) {
		return domain.Address{}, false
	}
	return addr, true
}

func validAddress(a domain.Address) bool {
	return strings.TrimSpace(a.Line1) != "" &&
		strings.TrimSpace(a.PostalCode) != "" &&
		strings.TrimSpace(a.City) != "" &&
		strings.TrimSpace(a.CountryCode) != ""
}
