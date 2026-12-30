package promote

import "testing"

func TestNormalizePhoneE164(t *testing.T) {
	tests := []struct {
		name            string
		raw             string
		defaultAreaCode string
		want            string
		wantOK          bool
	}{
		{name: "formatted international", raw: "+43 1 3323322", defaultAreaCode: "1", want: "+4313323322", wantOK: true},
		{name: "trunk zero", raw: "01 934 62 38", defaultAreaCode: "1", want: "+4319346238", wantOK: true},
		{name: "mobile trunk", raw: "0664 4372244", defaultAreaCode: "1", want: "+436644372244", wantOK: true},
		{name: "double zero prefix", raw: "00 43 1 3323322", defaultAreaCode: "1", want: "+4313323322", wantOK: true},
		{name: "bare local with area", raw: "2045955", defaultAreaCode: "1", want: "+4312045955", wantOK: true},
		{name: "bare local without area", raw: "2045955", defaultAreaCode: "", want: "", wantOK: false},
		{name: "already valid", raw: "+4313323322", defaultAreaCode: "1", want: "+4313323322", wantOK: true},
		{name: "national with country code", raw: "4313323322", defaultAreaCode: "1", want: "+4313323322", wantOK: true},
		{name: "empty", raw: "", defaultAreaCode: "1", want: "", wantOK: false},
		{name: "garbage", raw: "n/a", defaultAreaCode: "1", want: "", wantOK: false},
		{name: "too short local", raw: "1234", defaultAreaCode: "1", want: "", wantOK: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := NormalizePhoneE164(tt.raw, tt.defaultAreaCode)
			if ok != tt.wantOK || got != tt.want {
				t.Fatalf("NormalizePhoneE164(%q, %q) = (%q, %v), want (%q, %v)",
					tt.raw, tt.defaultAreaCode, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
