package publicsite

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func reviewFixtureLegal(t *testing.T, fsys fstest.MapFS) {
	identity := readMapJSON(t, fsys, "content/legal-identity.json")
	identity["entity_name"] = "Example Operator GmbH"
	identity["registered_address"] = "Example Street 1, 1010 Vienna"
	identity["contact_email"] = "contact@example.test"
	writeMapJSON(t, fsys, "content/legal-identity.json", identity)
	for _, id := range []string{"privacy", "terms"} {
		name := "content/en/legal/" + id + ".json"
		page := readMapJSON(t, fsys, name)
		page["reviewed"] = true
		page["version"] = "test-" + id + "-1"
		page["effective_date"] = "2026-12-18"
		writeMapJSON(t, fsys, name, page)
	}
}

func TestRequiredLegalManifestFailsClosedWithDraftContent(t *testing.T) {
	fsys := embeddedMap(t)
	site := siteFor(t, fsys, defaultCfg(), nil)
	if _, err := site.RequiredLegalDocuments(context.Background(), "en"); !errors.Is(err, ports.ErrLegalUnavailable) {
		t.Fatalf("draft required docs err = %v, want ErrLegalUnavailable", err)
	}
	if site.LegalReady() {
		t.Error("draft legal pages reported ready")
	}
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatal(err)
	}
	if got := content.RequiredLegal["en"]; len(got) != 2 || got[0] != "privacy" || got[1] != "terms" {
		t.Errorf("required legal = %v, want privacy, terms", got)
	}
	if strings.Contains(string(mustRead(t, embeddedFS, "content/en/legal/privacy.json")), "fixture-privacy") {
		t.Error("fixture legal version leaked into shipped content")
	}
}

func TestRequiredLegalDocumentsReviewedSet(t *testing.T) {
	fsys := embeddedMap(t)
	reviewFixtureLegal(t, fsys)
	site := siteFor(t, fsys, defaultCfg(), nil)
	if !site.LegalReady() {
		t.Fatal("reviewed fixture is not ready")
	}
	docs, err := site.RequiredLegalDocuments(context.Background(), "")
	if err != nil {
		t.Fatalf("RequiredLegalDocuments: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("docs = %d, want 2", len(docs))
	}
	if docs[0].ID != "privacy" || docs[0].Version != "test-privacy-1" ||
		docs[0].EffectiveDate != "2026-12-18" || docs[0].Path != "/en/legal/privacy" ||
		docs[0].Title == "" || docs[1].ID != "terms" {
		t.Errorf("docs = %+v", docs)
	}
	if got := site.ReviewedLocales(); len(got) != 1 || got[0].Code != "en" {
		t.Errorf("reviewed locales = %+v", got)
	}
}

func TestRequiredLegalDocumentsOneDraftOrUnknownLocaleFailsWholeSet(t *testing.T) {
	fsys := embeddedMap(t)
	reviewFixtureLegal(t, fsys)
	page := readMapJSON(t, fsys, "content/en/legal/terms.json")
	page["reviewed"] = false
	writeMapJSON(t, fsys, "content/en/legal/terms.json", page)
	site := siteFor(t, fsys, defaultCfg(), nil)
	if _, err := site.RequiredLegalDocuments(context.Background(), "en"); !errors.Is(err, ports.ErrLegalUnavailable) {
		t.Fatalf("one draft err = %v", err)
	}
	if _, err := site.RequiredLegalDocuments(context.Background(), "fr"); !errors.Is(err, ports.ErrLegalUnavailable) {
		t.Errorf("unknown locale err = %v", err)
	}
}

func TestConsentRequiredManifestValidation(t *testing.T) {
	cases := []struct {
		name string
		doc  string
	}{
		{"unknown page", `{"schema":1,"locales":{"en":["privacy","nope"]}}`},
		{"duplicate page", `{"schema":1,"locales":{"en":["privacy","privacy"]}}`},
		{"unknown locale", `{"schema":1,"locales":{"fr":["privacy"]}}`},
		{"empty list", `{"schema":1,"locales":{"en":[]}}`},
		{"bad schema", `{"schema":2,"locales":{"en":["privacy"]}}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := embeddedMap(t)
			fsys["content/consent-required.json"] = &fstest.MapFile{Data: []byte(tc.doc)}
			if _, err := Load(fsys); err == nil {
				t.Fatalf("Load accepted invalid consent-required manifest")
			}
		})
	}
}

func mustRead(t *testing.T, fsys fs.FS, name string) []byte {
	t.Helper()
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
