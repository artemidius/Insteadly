package app

import "testing"

func TestNewWiresCatalogueAndPublicSite(t *testing.T) {
	a, err := New(testConfig(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if a.Catalogue == nil {
		t.Error("catalogue source not wired")
	}
	if a.PublicSite == nil {
		t.Error("public site not wired")
	}
}
