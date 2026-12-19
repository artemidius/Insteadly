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

var allLegalPageIDs = []string{
	"call-consent", "call-transcript-consent", "cookies", "health-data-consent", "imprint",
	"privacy", "refund-and-withdrawal", "subprocessors", "terms",
}

func completeLegalIdentity() LegalIdentity {
	return LegalIdentity{
		EntityName:          "Example Operator GmbH",
		RegisteredAddress:   "Example Street 1, 1010 Vienna",
		ContactEmail:        "contact@example.test",
		VATNumber:           "ATU00000000",
		TaxCode:             "ATU00000000",
		REANumber:           "REA-000",
		RegistrationCourt:   "Example Court",
		ShareCapital:        "EUR 10,000",
		PEC:                 "pec@example.test",
		LegalRepresentative: "Example Director",
	}
}

func writeFixtureLegalIdentity(t *testing.T, fsys fstest.MapFS, identity LegalIdentity) {
	t.Helper()
	writeMapJSON(t, fsys, "content/legal-identity.json", identity)
}

func finalizeAllLegal(t *testing.T, fsys fstest.MapFS) {
	t.Helper()
	writeFixtureLegalIdentity(t, fsys, completeLegalIdentity())
	for _, id := range allLegalPageIDs {
		name := "content/en/legal/" + id + ".json"
		page := readMapJSON(t, fsys, name)
		page["reviewed"] = true
		page["provisional"] = false
		page["title"] = strings.TrimSuffix(page["title"].(string), " (provisional)")
		page["description"] = "Test final legal page."
		page["updated"] = "2026-12-18"
		page["version"] = "test-" + id + "-final-1"
		page["effective_date"] = "2026-12-18"
		blocks := page["blocks"].([]any)
		kept := make([]any, 0, len(blocks))
		for _, block := range blocks {
			if block.(map[string]any)["type"] != "provisional_notice" {
				kept = append(kept, block)
			}
		}
		page["blocks"] = kept
		writeMapJSON(t, fsys, name, page)
	}
}

func reviewFixtureLegal(t *testing.T, fsys fstest.MapFS) {
	t.Helper()
	finalizeAllLegal(t, fsys)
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
		if doc.Version != "phase7-provisional-1" || doc.EffectiveDate != "2026-12-19" {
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
	if content.Identity.EntityName != "Insteadly S.r.l." ||
		content.Identity.RegisteredAddress != "Via Campania 38A, 80017 Melito di Napoli (NA), Italy" ||
		content.Identity.ContactEmail != "contact@insteadly.org" {
		t.Errorf("owner-confirmed legal identity = %+v", content.Identity)
	}
	identityJSON := string(mustRead(t, embeddedFS, "content/legal-identity.json"))
	for _, key := range []string{"vat_number", "tax_code", "rea_number", "registration_court", "share_capital", "pec", "legal_representative"} {
		if !strings.Contains(identityJSON, `"`+key+`"`) {
			t.Errorf("legal identity field %s is missing from the JSON", key)
		}
	}
	for _, id := range allLegalPageIDs {
		page := content.PageByID("en", id)
		if page == nil {
			t.Errorf("expected legal page %q", id)
			continue
		}
		if !page.Legal || !page.Reviewed || !page.Provisional {
			t.Errorf("legal page %q must be legal, reviewed and provisional: %+v", id, page)
		}
		if content.Indexable[id] {
			t.Errorf("provisional legal page %q must not be indexable", id)
		}
		if page.Nav != nil {
			t.Errorf("legal page %q must not be in primary navigation", id)
		}
		if page.Version != "phase7-provisional-1" || page.EffectiveDate != "2026-12-19" {
			t.Errorf("legal page %q metadata = %q / %q", id, page.Version, page.EffectiveDate)
		}
		if !strings.HasSuffix(page.Title, " (provisional)") {
			t.Errorf("legal page %q title = %q, want a provisional suffix", id, page.Title)
		}
		if len(page.Blocks) == 0 || page.Blocks[0].Type != "provisional_notice" {
			t.Errorf("legal page %q must lead with the provisional notice", id)
		}
	}
	if strings.Contains(string(mustRead(t, embeddedFS, "content/en/legal/privacy.json")), "fixture-privacy") {
		t.Error("fixture legal version leaked into shipped content")
	}
	for _, old := range []string{"Dohn Doe", "Foobar GmbH", "phase6-placeholder-1"} {
		if strings.Contains(string(mustRead(t, embeddedFS, "content/en/legal/privacy.json")), old) ||
			strings.Contains(string(mustRead(t, embeddedFS, "content/en/legal/imprint.json")), old) {
			t.Errorf("shipped content still contains %q", old)
		}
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
	for _, path := range []string{"/en/about", "/en/legal/imprint", "/en/help"} {
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d", path, rec.Code)
			continue
		}
		body := bodyOf(rec)
		if !strings.Contains(body, "contact@example.test") {
			t.Errorf("%s did not resolve replacement contact", path)
		}
		if path != "/en/help" {
			for _, needle := range []string{"Example Operator GmbH", "Example Street 1, 1010 Vienna"} {
				if !strings.Contains(body, needle) {
					t.Errorf("%s did not resolve replacement identity %q", path, needle)
				}
			}
		}
	}
	for _, path := range []string{"/en/about", "/en/help", "/en/legal/imprint", "/en/legal/privacy", "/en/legal/terms"} {
		body := bodyOf(request(t, site, http.MethodGet, path, "example.test"))
		if strings.Contains(body, "Dohn Doe, Foobar GmbH") || strings.Contains(body, "{{legal.") {
			t.Errorf("%s leaked the shipped placeholder or a raw token", path)
		}
	}
	// Registration fields remain draft tokens until the owner supplies them.
	imprint := bodyOf(request(t, site, http.MethodGet, "/en/legal/imprint", "example.test"))
	if got := strings.Count(imprint, "To be supplied by the owner"); got < 7 {
		t.Errorf("imprint rendered %d draft registration markers, want at least seven", got)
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
	if docs[0].ID != "privacy" || docs[0].Version != "test-privacy-final-1" ||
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
	site := siteFor(t, fsys, defaultCfg(), nil)
	site.content.Pages["en"]["terms"].Reviewed = false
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
	wantIDs := []string{"call-consent", "health-data-consent", "call-transcript-consent"}
	if len(docs) != len(wantIDs) {
		t.Fatalf("call consent docs = %+v, want %v", docs, wantIDs)
	}
	for i, id := range wantIDs {
		if docs[i].ID != id {
			t.Errorf("call consent doc[%d] = %q, want %q", i, docs[i].ID, id)
		}
		if docs[i].Version != "phase7-provisional-1" || docs[i].EffectiveDate != "2026-12-19" ||
			docs[i].Path == "" || docs[i].Title == "" || !strings.Contains(docs[i].Title, "provisional") {
			t.Errorf("call consent metadata = %+v", docs[i])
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
		for _, id := range wantIDs {
			if doc.ID == id {
				t.Errorf("account scope absorbed the call consent document %q", doc.ID)
			}
		}
	}
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatal(err)
	}
	if got := content.CallConsentRequired["en"]; len(got) != 3 || got[0] != wantIDs[0] || got[1] != wantIDs[1] || got[2] != wantIDs[2] {
		t.Errorf("call consent manifest = %v", got)
	}
	if got := content.RequiredLegal["en"]; len(got) != 2 || got[0] != "privacy" || got[1] != "terms" {
		t.Errorf("account manifest = %v, want privacy and terms only", got)
	}
	for _, id := range allLegalPageIDs {
		path := "/en/legal/" + id
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d", path, rec.Code)
			continue
		}
		body := bodyOf(rec)
		for _, needle := range []string{
			`<meta name="robots" content="noindex,nofollow">`, "Insteadly S.r.l.",
			"phase7-provisional-1", "2026-12-19", "ds-legal-banner",
			"The operator identity is owner-confirmed",
			`href="` + path + `"`,
		} {
			if !strings.Contains(body, needle) {
				t.Errorf("%s missing %q", path, needle)
			}
		}
		for _, stale := range []string{"Dohn Doe", "Foobar GmbH", "phase6-placeholder-1", "placeholder operator details", "{{legal."} {
			if strings.Contains(body, stale) {
				t.Errorf("%s contains stale content %q", path, stale)
			}
		}
		if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("%s X-Robots-Tag = %q", path, rec.Header().Get("X-Robots-Tag"))
		}
		if strings.Contains(body, `rel="canonical"`) || strings.Contains(body, `hreflang=`) {
			t.Errorf("%s emitted canonical/hreflang", path)
		}
	}
	imprint := bodyOf(request(t, site, http.MethodGet, "/en/legal/imprint", "example.test"))
	for _, label := range []string{"VAT number", "Tax code", "REA number", "Registration court", "Share capital", "PEC (certified email)", "Legal representative"} {
		if !strings.Contains(imprint, label) {
			t.Errorf("imprint missing registration field %q", label)
		}
	}
	for _, needle := range []string{
		"Information about the provider of the website and Service, provided under applicable Italian e-commerce and company-information law.",
		"Tax code (if different)",
		"Share capital (if applicable)",
	} {
		if !strings.Contains(imprint, needle) {
			t.Errorf("imprint missing pack wording %q", needle)
		}
	}
	if got := strings.Count(imprint, "To be supplied by the owner"); got < 7 {
		t.Errorf("imprint rendered %d draft registration markers, want at least seven", got)
	}
	// The footer must link every legal page, including the call consents and new pages.
	body := bodyOf(request(t, site, http.MethodGet, "/en/legal/terms", "example.test"))
	for _, id := range allLegalPageIDs {
		if !strings.Contains(body, `href="/en/legal/`+id+`"`) {
			t.Errorf("legal footer does not link /en/legal/%s", id)
		}
	}
}

func TestCallConsentScopeFailsClosed(t *testing.T) {
	manifestCases := []struct {
		name    string
		doc     string
		wantErr string
	}{
		{"non-legal page", `{"schema":1,"locales":{"en":["help"]}}`, "not a legal page"},
		{"duplicate page", `{"schema":1,"locales":{"en":["call-consent","call-consent"]}}`, "duplicate document"},
		{"unknown page", `{"schema":1,"locales":{"en":["call-consent","nope"]}}`, "unknown legal page"},
		{"bad schema", `{"schema":2,"locales":{"en":["call-consent"]}}`, "schema must be 1"},
	}
	for _, tc := range manifestCases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := embeddedMap(t)
			fsys["content/call-consent-required.json"] = &fstest.MapFile{Data: []byte(tc.doc)}
			if _, err := Load(fsys); err == nil {
				t.Fatal("invalid call consent manifest accepted")
			} else if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("error = %v, want %q", err, tc.wantErr)
			}
		})
	}
	pageCases := []struct {
		name string
		edit func(map[string]*Page)
	}{
		{"missing page", func(pages map[string]*Page) { delete(pages, "health-data-consent") }},
		{"draft page", func(pages map[string]*Page) { pages["call-consent"].Reviewed = false }},
		{"unversioned page", func(pages map[string]*Page) { pages["call-transcript-consent"].Version = "" }},
		{"undated page", func(pages map[string]*Page) { pages["call-consent"].EffectiveDate = "" }},
	}
	for _, tc := range pageCases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := embeddedMap(t)
			reviewFixtureLegal(t, fsys)
			site := siteFor(t, fsys, defaultCfg(), nil)
			tc.edit(site.content.Pages["en"])
			if _, err := site.RequiredCallConsentDocuments(context.Background(), "en"); !errors.Is(err, ports.ErrLegalUnavailable) {
				t.Errorf("call consent err = %v, want ErrLegalUnavailable", err)
			}
		})
	}
}

func TestLegalIdentityCompleteRequiresEveryFieldAndRejectsPlaceholders(t *testing.T) {
	if err := completeLegalIdentity().IdentityComplete(); err != nil {
		t.Fatalf("complete fixture identity rejected: %v", err)
	}
	fields := []struct {
		name string
		ptr  func(*LegalIdentity) *string
	}{
		{"entity_name", func(l *LegalIdentity) *string { return &l.EntityName }},
		{"registered_address", func(l *LegalIdentity) *string { return &l.RegisteredAddress }},
		{"contact_email", func(l *LegalIdentity) *string { return &l.ContactEmail }},
		{"vat_number", func(l *LegalIdentity) *string { return &l.VATNumber }},
		{"tax_code", func(l *LegalIdentity) *string { return &l.TaxCode }},
		{"rea_number", func(l *LegalIdentity) *string { return &l.REANumber }},
		{"registration_court", func(l *LegalIdentity) *string { return &l.RegistrationCourt }},
		{"share_capital", func(l *LegalIdentity) *string { return &l.ShareCapital }},
		{"pec", func(l *LegalIdentity) *string { return &l.PEC }},
		{"legal_representative", func(l *LegalIdentity) *string { return &l.LegalRepresentative }},
	}
	t.Run("valid value containing a marker substring", func(t *testing.T) {
		identity := completeLegalIdentity()
		identity.LegalRepresentative = "Todor Petrov"
		if err := identity.IdentityComplete(); err != nil {
			t.Fatalf("valid legal representative rejected: %v", err)
		}
	})
	t.Run("bare placeholder word", func(t *testing.T) {
		identity := completeLegalIdentity()
		identity.LegalRepresentative = "TBD"
		if err := identity.IdentityComplete(); err == nil || !strings.Contains(err.Error(), "legal_representative (placeholder)") {
			t.Fatalf("bare placeholder err = %v", err)
		}
	})
	for _, field := range fields {
		t.Run(field.name+"/missing", func(t *testing.T) {
			identity := completeLegalIdentity()
			*field.ptr(&identity) = ""
			err := identity.IdentityComplete()
			if err == nil || !strings.Contains(err.Error(), field.name) || !strings.Contains(err.Error(), "missing") {
				t.Fatalf("err = %v, want missing %s", err, field.name)
			}
		})
		t.Run(field.name+"/placeholder", func(t *testing.T) {
			identity := completeLegalIdentity()
			*field.ptr(&identity) = "[TO BE PROVIDED]"
			err := identity.IdentityComplete()
			if err == nil || !strings.Contains(err.Error(), field.name) || !strings.Contains(err.Error(), "placeholder") {
				t.Fatalf("err = %v, want placeholder %s", err, field.name)
			}
		})
	}
}

func TestValidateProductionLegalRejectsShippedContent(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	err := site.ValidateProductionLegal()
	if err == nil {
		t.Fatal("shipped provisional content passed the production legal gate")
	}
	for _, want := range []string{"legal identity incomplete", "vat_number", "privacy: provisional", "imprint: provisional", "call-consent required set"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v, want %q", err, want)
		}
	}
}

func TestValidateProductionLegalRejectsEveryMissingIdentityField(t *testing.T) {
	fsys := embeddedMap(t)
	reviewFixtureLegal(t, fsys)
	site := siteFor(t, fsys, defaultCfg(), nil)
	if err := site.ValidateProductionLegal(); err != nil {
		t.Fatalf("complete fixture failed the production legal gate: %v", err)
	}
	fields := []struct {
		name string
		ptr  func(*LegalIdentity) *string
	}{
		{"entity_name", func(l *LegalIdentity) *string { return &l.EntityName }},
		{"registered_address", func(l *LegalIdentity) *string { return &l.RegisteredAddress }},
		{"contact_email", func(l *LegalIdentity) *string { return &l.ContactEmail }},
		{"vat_number", func(l *LegalIdentity) *string { return &l.VATNumber }},
		{"tax_code", func(l *LegalIdentity) *string { return &l.TaxCode }},
		{"rea_number", func(l *LegalIdentity) *string { return &l.REANumber }},
		{"registration_court", func(l *LegalIdentity) *string { return &l.RegistrationCourt }},
		{"share_capital", func(l *LegalIdentity) *string { return &l.ShareCapital }},
		{"pec", func(l *LegalIdentity) *string { return &l.PEC }},
		{"legal_representative", func(l *LegalIdentity) *string { return &l.LegalRepresentative }},
	}
	for _, field := range fields {
		t.Run(field.name+"/missing", func(t *testing.T) {
			identity := completeLegalIdentity()
			*field.ptr(&identity) = ""
			site.content.Identity = identity
			err := site.ValidateProductionLegal()
			if err == nil || !strings.Contains(err.Error(), field.name) {
				t.Fatalf("err = %v, want missing %s", err, field.name)
			}
		})
		t.Run(field.name+"/placeholder", func(t *testing.T) {
			identity := completeLegalIdentity()
			*field.ptr(&identity) = "[TO BE PROVIDED]"
			site.content.Identity = identity
			err := site.ValidateProductionLegal()
			if err == nil || !strings.Contains(err.Error(), field.name) || !strings.Contains(err.Error(), "placeholder") {
				t.Fatalf("err = %v, want placeholder %s", err, field.name)
			}
		})
	}
}

func TestValidateProductionLegalRejectsAProvisionalRequiredPage(t *testing.T) {
	fsys := embeddedMap(t)
	reviewFixtureLegal(t, fsys)
	for _, id := range []string{"privacy", "health-data-consent"} {
		t.Run(id, func(t *testing.T) {
			site := siteFor(t, fsys, defaultCfg(), nil)
			site.content.Pages["en"][id].Provisional = true
			err := site.ValidateProductionLegal()
			if err == nil || !strings.Contains(err.Error(), id+": provisional") {
				t.Fatalf("err = %v, want %s provisional", err, id)
			}
		})
	}
}

func TestValidateProductionLegalAcceptsCompleteFixture(t *testing.T) {
	fsys := embeddedMap(t)
	reviewFixtureLegal(t, fsys)
	site := siteFor(t, fsys, defaultCfg(), nil)
	if err := site.ValidateProductionLegal(); err != nil {
		t.Fatalf("complete final fixture failed the production legal gate: %v", err)
	}
}

func TestUnresolvedLegalTokenOnlyAllowedOnProvisionalPage(t *testing.T) {
	base := func() fstest.MapFS {
		fsys := embeddedMap(t)
		reviewFixtureLegal(t, fsys)
		identity := completeLegalIdentity()
		identity.VATNumber = ""
		writeFixtureLegalIdentity(t, fsys, identity)
		// Keep the imprint provisional so the only unresolved registration token can
		// live there while another page proves the final/non-provisional rule.
		imprint := readMapJSON(t, fsys, "content/en/legal/imprint.json")
		imprint["provisional"] = true
		imprint["version"] = "test-imprint-provisional-1"
		imprint["blocks"] = append([]any{map[string]any{"type": "provisional_notice"}}, imprint["blocks"].([]any)...)
		writeMapJSON(t, fsys, "content/en/legal/imprint.json", imprint)
		return fsys
	}
	t.Run("final legal page", func(t *testing.T) {
		fsys := base()
		page := readMapJSON(t, fsys, "content/en/legal/privacy.json")
		page["description"] = "VAT: {{legal.vat_number}}"
		writeMapJSON(t, fsys, "content/en/legal/privacy.json", page)
		if _, err := Load(fsys); err == nil || !strings.Contains(err.Error(), "unresolved legal token") {
			t.Fatalf("final legal page load err = %v", err)
		}
	})
	t.Run("reviewed non-legal page", func(t *testing.T) {
		fsys := base()
		page := readMapJSON(t, fsys, "content/en/pages/about.json")
		page["description"] = "VAT: {{legal.vat_number}}"
		writeMapJSON(t, fsys, "content/en/pages/about.json", page)
		if _, err := Load(fsys); err == nil || !strings.Contains(err.Error(), "unresolved legal token") {
			t.Fatalf("reviewed non-legal page load err = %v", err)
		}
	})
	t.Run("provisional legal page", func(t *testing.T) {
		fsys := base()
		page := readMapJSON(t, fsys, "content/en/legal/privacy.json")
		page["description"] = "VAT: {{legal.vat_number}}"
		page["provisional"] = true
		page["version"] = "test-provisional-1"
		blocks := append([]any{map[string]any{"type": "provisional_notice"}}, page["blocks"].([]any)...)
		page["blocks"] = blocks
		writeMapJSON(t, fsys, "content/en/legal/privacy.json", page)
		site := siteFor(t, fsys, defaultCfg(), nil)
		body := bodyOf(request(t, site, http.MethodGet, "/en/legal/privacy", "example.test"))
		if !strings.Contains(body, "VAT: To be supplied by the owner") {
			t.Error("provisional page did not render the draft-token message")
		}
		if strings.Contains(body, "{{legal.") {
			t.Error("provisional page rendered a raw legal token")
		}
	})
}
