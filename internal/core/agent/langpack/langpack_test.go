package langpack

import (
	"strings"
	"testing"
)

func TestGermanPackIsEmbeddedAndComplete(t *testing.T) {
	p, ok := Get("de")
	if !ok {
		t.Fatal("de pack is not embedded")
	}
	if p.ID != "de" || !strings.Contains(p.GreetingDisclosure, "KI-Assistent") ||
		!strings.Contains(p.PromptPolicy, "Auftragsdaten") || p.PleaseRepeat == "" ||
		p.Recovery.InvalidOutcome == "" || p.Recovery.Default == "" ||
		!strings.Contains(p.PromptGreetingMissingBoth, "KI-Assistent") {
		t.Fatalf("pack = %+v", p)
	}
	if _, ok := Get("en"); ok {
		t.Fatal("unreviewed language pack exists")
	}
}
