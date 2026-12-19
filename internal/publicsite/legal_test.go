package publicsite

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
	"time"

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

func TestCallConsentScopeIsSeparateProvisionalAndReady(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	docs, err := site.RequiredCallConsentDocuments(context.Background(), "en")
	if err != nil {
		t.Fatalf("RequiredCallConsentDocuments: %v", err)
	}
	if len(docs) != 2 || docs[0].ID != "call-consent" || docs[1].ID != "call-transcript-consent" {
		t.Fatalf("call consent docs = %+v, want call-consent and call-transcript-consent", docs)
	}
	for _, doc := range docs {
		if doc.Version != "phase6-placeholder-1" || doc.EffectiveDate != "2026-12-19" ||
			doc.Path == "" || doc.Title == "" || !strings.Contains(doc.Title, "provisional") {
			t.Errorf("call consent metadata = %+v", doc)
		}
	}
	account, err := site.RequiredLegalDocuments(context.Background(), "en")
	if err != nil {
		t.Fatalf("RequiredLegalDocuments: %v", err)
	}
	if len(account) != 2 || account[0].ID != "privacy" || account[1].ID != "terms" {
		t.Errorf("account scope = %+v, want only privacy and terms", account)
	}
	for _, doc := range account {
		if doc.ID == "call-consent" || doc.ID == "call-transcript-consent" {
			t.Errorf("account scope absorbed the call consent document %q", doc.ID)
		}
	}
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatal(err)
	}
	if got := content.CallConsentRequired["en"]; len(got) != 2 || got[0] != "call-consent" || got[1] != "call-transcript-consent" {
		t.Errorf("call consent manifest = %v", got)
	}
	if got := content.RequiredLegal["en"]; len(got) != 2 || got[0] != "privacy" || got[1] != "terms" {
		t.Errorf("account manifest = %v, want privacy and terms only", got)
	}
	for _, path := range []string{"/en/legal/call-consent", "/en/legal/call-transcript-consent"} {
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d", path, rec.Code)
			continue
		}
		body := bodyOf(rec)
		for _, needle := range []string{
			`<meta name="robots" content="noindex,nofollow">`, "Dohn Doe, Foobar GmbH",
			"phase6-placeholder-1", "2026-12-19", "ds-legal-banner",
			"This is a provisional legal document with placeholder operator details",
			`href="` + path + `"`,
		} {
			if !strings.Contains(body, needle) {
				t.Errorf("%s missing %q", path, needle)
			}
		}
		if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("%s X-Robots-Tag = %q", path, rec.Header().Get("X-Robots-Tag"))
		}
	}
	if !strings.Contains(bodyOf(request(t, site, http.MethodGet, "/en/legal/terms", "example.test")), `href="/en/legal/call-consent"`) {
		t.Error("legal footer does not link the call consent page")
	}
}

func TestCallConsentScopeFailsClosed(t *testing.T) {
	cases := []struct {
		name    string
		edit    func(*testing.T, fstest.MapFS, map[string]any)
		wantErr string
	}{
		{"missing page", func(t *testing.T, fsys fstest.MapFS, _ map[string]any) {
			delete(fsys, "content/en/legal/call-consent.json")
		}, "unknown legal page"},
		{"draft page", func(t *testing.T, fsys fstest.MapFS, _ map[string]any) {
			page := readMapJSON(t, fsys, "content/en/legal/call-consent.json")
			page["reviewed"] = false
			writeMapJSON(t, fsys, "content/en/legal/call-consent.json", page)
		}, "legal documents unavailable"},
		{"unversioned page", func(t *testing.T, fsys fstest.MapFS, _ map[string]any) {
			page := readMapJSON(t, fsys, "content/en/legal/call-consent.json")
			page["provisional"] = false
			page["version"] = ""
			writeMapJSON(t, fsys, "content/en/legal/call-consent.json", page)
		}, "requires version and effective_date"},
		{"non-legal page", func(t *testing.T, fsys fstest.MapFS, _ map[string]any) {
			fsys["content/call-consent-required.json"] = &fstest.MapFile{Data: []byte(`{"schema":1,"locales":{"en":["help"]}}`)}
		}, "not a legal page"},
		{"duplicate page", func(t *testing.T, fsys fstest.MapFS, _ map[string]any) {
			fsys["content/call-consent-required.json"] = &fstest.MapFile{Data: []byte(`{"schema":1,"locales":{"en":["call-consent","call-consent"]}}`)}
		}, "duplicate document"},
		{"unknown page", func(t *testing.T, fsys fstest.MapFS, _ map[string]any) {
			fsys["content/call-consent-required.json"] = &fstest.MapFile{Data: []byte(`{"schema":1,"locales":{"en":["call-consent","nope"]}}`)}
		}, "unknown legal page"},
		{"bad schema", func(t *testing.T, fsys fstest.MapFS, _ map[string]any) {
			fsys["content/call-consent-required.json"] = &fstest.MapFile{Data: []byte(`{"schema":2,"locales":{"en":["call-consent"]}}`)}
		}, "schema must be 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := embeddedMap(t)
			tc.edit(t, fsys, nil)
			var err error
			if _, loadErr := Load(fsys); loadErr != nil {
				err = loadErr
			} else {
				site, siteErr := newSite(defaultCfg(), nil, fsys, func() time.Time { return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC) })
				if siteErr != nil {
					err = siteErr
				} else if _, callErr := site.RequiredCallConsentDocuments(context.Background(), "en"); callErr != nil {
					err = callErr
				}
			}
			if err == nil {
				t.Fatal("invalid call consent scope accepted")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}
