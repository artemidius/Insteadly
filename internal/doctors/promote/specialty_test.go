package promote

import (
	"reflect"
	"testing"

	"github.com/artemidius/insteadly/internal/core/domain"
)

func TestMapSpecialtyCodes(t *testing.T) {
	tests := []struct {
		name  string
		texts []string
		want  []string
	}{
		{name: "exact general", texts: []string{"Allgemeinmedizin"}, want: []string{"general_medicine"}},
		{name: "exact dermatology", texts: []string{"Haut- u. Geschlechtskrankheiten"}, want: []string{"dermatology"}},
		{name: "exact pediatrics", texts: []string{"Kinder- u. Jugendheilkunde"}, want: []string{"pediatrics"}},
		{name: "exact surgery", texts: []string{"Chirurgie"}, want: []string{"surgery"}},
		{name: "compound psychiatry and neurology", texts: []string{"Psychiatrie und Neurologie"}, want: []string{"psychiatry", "neurology"}},
		{name: "compound reversed", texts: []string{"Neurologie und Psychiatrie"}, want: []string{"neurology", "psychiatry"}},
		{name: "unknown skip", texts: []string{"unbekannt"}, want: nil},
		{name: "approbierte skip", texts: []string{"approbierte*r aerzt*in"}, want: nil},
		{name: "umlaut fold", texts: []string{"Orthopädie und Traumatologie"}, want: []string{"orthopedics"}},
		{name: "keyword fallback hausarzt", texts: []string{"Facharzt für Hausarzt"}, want: []string{"general_medicine"}},
		{name: "keyword fallback augen", texts: []string{"Augenheilkunde"}, want: []string{"ophthalmology"}},
		{name: "dedupe", texts: []string{"Allgemeinmedizin", "allgemeinmedizin"}, want: []string{"general_medicine"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MapSpecialtyCodes(tt.texts)
			if !reflect.DeepEqual(got, tt.want) {
				t.Fatalf("MapSpecialtyCodes(%v) = %v, want %v", tt.texts, got, tt.want)
			}
		})
	}
}

func TestTaxonomyEntries(t *testing.T) {
	got := TaxonomyEntries("at-vienna", []string{"general_medicine", "dermatology"})
	want := []domain.Specialty{
		{MarketID: "at-vienna", Code: "general_medicine", Label: "General medicine", Version: taxonomyVersion, Active: true},
		{MarketID: "at-vienna", Code: "dermatology", Label: "Dermatology", Version: taxonomyVersion, Active: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("TaxonomyEntries(...) = %+v, want %+v", got, want)
	}
	// Unknown codes must not appear.
	if got := TaxonomyEntries("at-vienna", []string{"does_not_exist"}); len(got) != 0 {
		t.Fatalf("TaxonomyEntries with unknown code = %+v, want empty", got)
	}
}
