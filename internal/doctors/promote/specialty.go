package promote

import (
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// taxonomyVersion is the reviewed version stamp applied to every emitted
// specialty taxonomy row in this promotion path.
const taxonomyVersion = "promote-at-vienna-1"

// specialtyLabels is the canonical code → label table. MapSpecialtyCodes only
// emits codes present here, so TaxonomyEntries never emits an unknown code.
var specialtyLabels = map[string]string{
	"general_medicine":  "General medicine",
	"internal_medicine": "Internal medicine",
	"gynecology":        "Gynecology and obstetrics",
	"surgery":           "Surgery",
	"orthopedics":       "Orthopedics",
	"pediatrics":        "Pediatrics",
	"ophthalmology":     "Ophthalmology",
	"dermatology":       "Dermatology",
	"psychiatry":        "Psychiatry",
	"ent":               "ENT",
	"urology":           "Urology",
	"neurology":         "Neurology",
	"trauma_surgery":    "Trauma surgery",
	"plastic_surgery":   "Plastic surgery",
	"anesthesiology":    "Anesthesiology",
	"radiology":         "Radiology",
	"physical_medicine": "Physical medicine",
	"neurosurgery":      "Neurosurgery",
	"pulmonology":       "Pulmonology",
	"lab_diagnostics":   "Laboratory diagnostics",
}

// specialtyExact maps normalized source strings to one or more codes.
var specialtyExact = map[string][]string{
	"allgemeinmedizin":                          {"general_medicine"},
	"allgemein- und familienmedizin":            {"general_medicine"},
	"innere medizin":                            {"internal_medicine"},
	"frauenheilkunde u. geburtshilfe":           {"gynecology"},
	"frauenheilkunde und geburtshilfe":          {"gynecology"},
	"allgemeine chirurgie u. viszeralchirurgie": {"surgery"},
	"chirurgie": {"surgery"},
	"orthopaedie u. orthopaedische chirurgie":              {"orthopedics"},
	"orthopaedie und traumatologie":                        {"orthopedics"},
	"kinder- u. jugendheilkunde":                           {"pediatrics"},
	"kinderheilkunde":                                      {"pediatrics"},
	"augenheilkunde u. optometrie":                         {"ophthalmology"},
	"haut- u. geschlechtskrankheiten":                      {"dermatology"},
	"psychiatrie u. psychotherapeutische medizin":          {"psychiatry"},
	"psychiatrie":                                          {"psychiatry"},
	"hals-, nasen- u. ohrenheilkunde":                      {"ent"},
	"urologie":                                             {"urology"},
	"neurologie":                                           {"neurology"},
	"unfallchirurgie":                                      {"trauma_surgery"},
	"plastische, rekonstruktive u. aesthetische chirurgie": {"plastic_surgery"},
	"anaesthesiologie u. intensivmedizin":                  {"anesthesiology"},
	"radiologie":                                           {"radiology"},
	"physikalische medizin u. allgemeine rehabilitation":   {"physical_medicine"},
	"neurochirurgie":                                       {"neurosurgery"},
	"lungenkrankheiten":                                    {"pulmonology"},
	"medizinische u. chemische labordiagnostik":            {"lab_diagnostics"},
	// Compound dual-entry rows.
	"psychiatrie und neurologie": {"psychiatry", "neurology"},
	"neurologie und psychiatrie": {"neurology", "psychiatry"},
}

// specialtyKeywords is the ordered keyword fallback. First match per text wins.
var specialtyKeywords = []struct {
	sub  string
	code string
}{
	{"haut", "dermatology"},
	{"kinder", "pediatrics"},
	{"allgemein", "general_medicine"},
	{"hausarzt", "general_medicine"},
	{"augen", "ophthalmology"},
	{"orthop", "orthopedics"},
	{"urolog", "urology"},
	{"neurochirurgie", "neurosurgery"},
	{"neuro", "neurology"},
	{"hno", "ent"},
	{"ohren", "ent"},
	{"gyn", "gynecology"},
	{"frauen", "gynecology"},
	{"chirurgie", "surgery"},
	{"innere", "internal_medicine"},
}

// MapSpecialtyCodes maps arbitrary source specialty strings to canonical
// taxonomy codes. Incomplete or unknown strings are skipped rather than guessed.
func MapSpecialtyCodes(texts []string) []string {
	var codes []string
	seen := make(map[string]bool)
	for _, text := range texts {
		norm := normalizeSpecialty(text)
		if isSkipToken(norm) {
			continue
		}
		var matched []string
		if exact, ok := specialtyExact[norm]; ok {
			matched = exact
		} else {
			matched = keywordCodes(norm)
		}
		for _, code := range matched {
			if !seen[code] {
				seen[code] = true
				codes = append(codes, code)
			}
		}
	}
	return codes
}

// TaxonomyEntries builds active taxonomy rows for the given market from a set of
// canonical codes. Codes without a known label are dropped.
func TaxonomyEntries(marketID string, codes []string) []domain.Specialty {
	entries := make([]domain.Specialty, 0, len(codes))
	for _, code := range codes {
		label, ok := specialtyLabels[code]
		if !ok {
			continue
		}
		entries = append(entries, domain.Specialty{
			MarketID: marketID,
			Code:     code,
			Label:    label,
			Version:  taxonomyVersion,
			Active:   true,
		})
	}
	return entries
}

func keywordCodes(norm string) []string {
	for _, kw := range specialtyKeywords {
		if strings.Contains(norm, kw.sub) {
			return []string{kw.code}
		}
	}
	return nil
}

func isSkipToken(norm string) bool {
	if norm == "" || norm == "unbekannt" {
		return true
	}
	// "approbierte*r aerzt*in" and bare "approbierte" rows carry no specialty.
	if strings.HasPrefix(norm, "approbierte") {
		return true
	}
	return false
}

func normalizeSpecialty(value string) string {
	s := strings.ToLower(strings.TrimSpace(value))
	replacer := strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss")
	s = replacer.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}
