package publicsite

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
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
		page["provisional"] = false
		page["version"] = "test-" + id + "-1"
		page["effective_date"] = "2026-12-18"
		writeMapJSON(t, fsys, name, page)
	}
}

func TestShippedProvisionalLegalDocsAreRequiredAndReady(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	if !site.LegalReady() {
		t.Fatal("shipped reviewed, versioned, dated provisional legal set is not ready")
	}
	docs, err := site.RequiredLegalDocuments(context.Background(), "en")
	if err != nil {
		t.Fatalf("RequiredLegalDocuments: %v", err)
	}
	if len(docs) != 2 || docs[0].ID != "privacy" || docs[1].ID != "terms" {
		t.Fatalf("docs = %+v, want privacy and terms", docs)
	}
	for _, doc := range docs {
		if doc.Version != "phase6-placeholder-1" || doc.EffectiveDate != "2026-12-19" {
			t.Errorf("provisional legal metadata = %+v", doc)
		}
		if !strings.Contains(doc.Title, "provisional") {
			t.Errorf("provisional legal title does not identify its status: %q", doc.Title)
		}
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

func TestIdentityReplacementFlowsThroughPublicPages(t *testing.T) {
	fsys := embeddedMap(t)
	identity := readMapJSON(t, fsys, "content/legal-identity.json")
	identity["entity_name"] = "Example Operator GmbH"
	identity["registered_address"] = "Example Street 1, 1010 Vienna"
	identity["contact_email"] = "contact@example.test"
	writeMapJSON(t, fsys, "content/legal-identity.json", identity)
	site := siteFor(t, fsys, defaultCfg(), nil)
	for _, path := range []string{
		"/en/about", "/en/legal/privacy", "/en/legal/terms", "/en/legal/cookies",
		"/en/legal/imprint", "/en/legal/subprocessors", "/en/help",
	} {
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d", path, rec.Code)
			continue
		}
		body := bodyOf(rec)
		if !strings.Contains(body, "contact@example.test") {
			t.Errorf("%s did not resolve replacement contact", path)
		}
		if path == "/en/about" || path == "/en/legal/privacy" || path == "/en/legal/terms" || path == "/en/legal/imprint" {
			for _, needle := range []string{"Example Operator GmbH", "Example Street 1, 1010 Vienna"} {
				if !strings.Contains(body, needle) {
					t.Errorf("%s did not resolve replacement identity %q", path, needle)
				}
			}
		}
		if strings.Contains(body, "Dohn Doe, Foobar GmbH") || strings.Contains(body, "{{legal.") {
			t.Errorf("%s leaked the shipped placeholder or a raw token", path)
		}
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
	// A reviewed safety page links to the terms page, so remove that link in this
	// failure fixture; the required-legal set must still fail as a whole.
	safety := readMapJSON(t, fsys, "content/en/pages/safety.json")
	blocks := safety["blocks"].([]any)
	kept := make([]any, 0, len(blocks))
	for _, block := range blocks {
		if block.(map[string]any)["type"] != "links" {
			kept = append(kept, block)
		}
	}
	safety["blocks"] = kept
	writeMapJSON(t, fsys, "content/en/pages/safety.json", safety)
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
