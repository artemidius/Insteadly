package promote

import "testing"

func TestSplitViennaAddress(t *testing.T) {
	tests := []struct {
		name         string
		line1        string
		postal       string
		city         string
		region       string
		country      string
		wantOK       bool
		wantLine1    string
		wantPostal   string
		wantCity     string
		wantDistrict string
		wantCountry  string
	}{
		{
			name:         "vienna district prefix",
			line1:        "19., Heiligenstädter Str. 46-48/5.Stock",
			region:       "Wien",
			country:      "AT",
			wantOK:       true,
			wantLine1:    "Heiligenstädter Str. 46-48/5.Stock",
			wantPostal:   "1190",
			wantCity:     "Wien",
			wantDistrict: "19",
			wantCountry:  "AT",
		},
		{
			name:         "district one",
			line1:        "01., Am Graben 1",
			region:       "Wien",
			country:      "AT",
			wantOK:       true,
			wantLine1:    "Am Graben 1",
			wantPostal:   "1010",
			wantCity:     "Wien",
			wantDistrict: "01",
			wantCountry:  "AT",
		},
		{
			name:         "structured outpatient shape",
			line1:        "Landstraßer Hauptstraße 1",
			postal:       "1030",
			city:         "Wien",
			region:       "Wien",
			country:      "AT",
			wantOK:       true,
			wantLine1:    "Landstraßer Hauptstraße 1",
			wantPostal:   "1030",
			wantCity:     "Wien",
			wantDistrict: "Wien",
			wantCountry:  "AT",
		},
		{
			name:    "missing street",
			line1:   "19.,",
			region:  "Wien",
			country: "AT",
			wantOK:  false,
		},
		{
			name:    "district out of range",
			line1:   "24., Some Street 1",
			region:  "Wien",
			country: "AT",
			wantOK:  false,
		},
		{
			name:    "no district prefix and no structured fields",
			line1:   "Some Street 1",
			region:  "Wien",
			country: "AT",
			wantOK:  false,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := SplitViennaAddress(tt.line1, tt.postal, tt.city, tt.region, tt.country)
			if ok != tt.wantOK {
				t.Fatalf("SplitViennaAddress(...) ok = %v, want %v (addr=%+v)", ok, tt.wantOK, got)
			}
			if !tt.wantOK {
				return
			}
			if got.Line1 != tt.wantLine1 || got.PostalCode != tt.wantPostal ||
				got.City != tt.wantCity || got.District != tt.wantDistrict ||
				got.CountryCode != tt.wantCountry {
				t.Fatalf("SplitViennaAddress(...) = %+v, want line1=%q postal=%q city=%q district=%q country=%q",
					got, tt.wantLine1, tt.wantPostal, tt.wantCity, tt.wantDistrict, tt.wantCountry)
			}
		})
	}
}
