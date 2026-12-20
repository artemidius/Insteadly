package publicsite

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/artemidius/insteadly/internal/core/launch"
)

const (
	syntheticTemporaryVersion = "test-temporary-1"
	syntheticTemporaryDate    = "2026-12-31"
	syntheticTermsVAT         = "Synthetic temporary tax statement: prices are exclusive of VAT; no VAT registration is assumed."
	syntheticRefundTax        = "Synthetic temporary refund tax statement: refunds follow the exclusive-of-VAT price declaration."
	syntheticCopySource       = "synthetic owner/legal fixture"
)

func temporaryBoolPtr(value bool) *bool { return &value }

func replaceLegalText(t *testing.T, fsys fstest.MapFS, id, old, replacement string) {
	t.Helper()
	name := "content/en/legal/" + id + ".json"
	data := string(fsys[name].Data)
	if count := strings.Count(data, old); count != 1 {
		t.Fatalf("%s: expected exactly one %q, found %d", id, old, count)
	}
	fsys[name] = &fstest.MapFile{Data: []byte(strings.Replace(data, old, replacement, 1))}
}

// temporaryLegalFixture is a synthetic owner-approved temporary legal set. It keeps the
// shipped structure and caveats, bumps only the versions/dates and replaces the two
// required tax/VAT notes with clearly synthetic test text (not legal wording).
func temporaryLegalFixture(t *testing.T) fstest.MapFS {
	t.Helper()
	fsys := embeddedMap(t)
	writeFixtureLegalIdentity(t, fsys, completeLegalIdentity())
	for _, id := range allLegalPageIDs {
		page := readMapJSON(t, fsys, "content/en/legal/"+id+".json")
		page["version"] = syntheticTemporaryVersion
		page["effective_date"] = syntheticTemporaryDate
		page["updated"] = syntheticTemporaryDate
		writeMapJSON(t, fsys, "content/en/legal/"+id+".json", page)
	}
	replaceLegalText(t, fsys, "terms", "Prices are in euro and exclude VAT. Any applicable VAT is added at checkout where applicable.", syntheticTermsVAT)
	replaceLegalText(t, fsys, "refund-and-withdrawal", "Taxes: refunds include the VAT/tax charged on the refunded part at checkout, as required by law.", syntheticRefundTax)
	return fsys
}

func temporaryAuthorization() *launch.Authorization {
	pages := make([]launch.LegalPage, 0, len(allLegalPageIDs))
	for _, id := range allLegalPageIDs {
		pages = append(pages, launch.LegalPage{
			Locale: "en", ID: id, Version: syntheticTemporaryVersion, EffectiveDate: syntheticTemporaryDate,
		})
	}
	copyPages := make([]launch.TemporaryCopyPage, 0, len(launch.InventoryPageIDs()))
	for _, id := range launch.InventoryPageIDs() {
		notes, _ := launch.InventoryNotes(id)
		resolutions := make([]launch.NoteResolution, 0, len(notes))
		for _, note := range notes {
			resolution := launch.NoteResolution{Key: note.Key, Action: launch.ActionKeep}
			switch note.Key {
			case "terms-prices-vat":
				resolution = launch.NoteResolution{
					Key: note.Key, Action: launch.ActionReplace,
					Replacement: syntheticTermsVAT, Source: syntheticCopySource, Date: syntheticTemporaryDate,
				}
			case "refund-tax-inclusive":
				resolution = launch.NoteResolution{
					Key: note.Key, Action: launch.ActionReplace,
					Replacement: syntheticRefundTax, Source: syntheticCopySource, Date: syntheticTemporaryDate,
				}
			}
			resolutions = append(resolutions, resolution)
		}
		copyPages = append(copyPages, launch.TemporaryCopyPage{Locale: "en", ID: id, Notes: resolutions})
	}
	identity := completeLegalIdentity()
	return &launch.Authorization{
		SchemaVersion:   launch.SchemaVersion,
		Environment:     launch.EnvironmentProduction,
		Scope:           launch.ScopeTemporaryCheckoutOnly,
		Owner:           "synthetic-owner",
		AuthorizedAt:    "2026-12-20T10:00:00Z",
		CounselReviewed: temporaryBoolPtr(false),
		OperatorIdentity: launch.OperatorIdentity{
			EntityName: identity.EntityName, RegisteredAddress: identity.RegisteredAddress, ContactEmail: identity.ContactEmail,
		},
		LaunchLocales: append([]string(nil), launch.RequiredLaunchLocales...),
		LegalPages:    pages,
		MarketIDs:     append([]string(nil), launch.RequiredMarketIDs...),
		OfferIDs:      append([]string(nil), launch.RequiredOfferIDs...),
		Withdrawal: &launch.WithdrawalCoverage{
			Covered: temporaryBoolPtr(true), PolicyVersion: syntheticTemporaryVersion,
			TermsVersion: syntheticTemporaryVersion, CalculationVersion: launch.SupportedWithdrawalCalculationVersion,
			WindowDays: 14, CounselReviewed: temporaryBoolPtr(false),
		},
		TemporaryCopy:    &launch.TemporaryCopy{Pages: copyPages},
		DeferredControls: append([]string(nil), launch.RequiredDeferredControls...),
	}
}

func TestAuthorizedTemporaryPublicationHidesOnlyPresentationLabels(t *testing.T) {
	fsys := temporaryLegalFixture(t)
	cfg := defaultCfg()
	cfg.AnalyticsProvider = "ga4"
	cfg.GA4MeasurementID = "G-SYNTHETIC123"
	site := siteFor(t, fsys, cfg, nil)

	unauthorized := bodyOf(request(t, site, http.MethodGet, "/en/legal/terms", "example.test"))
	for _, want := range []string{"Terms of service (provisional)", "ds-legal-banner", "This is a provisional legal document", "not final legal or compliance approval"} {
		if !strings.Contains(unauthorized, want) {
			t.Errorf("unauthorized render missing %q", want)
		}
	}
	if provider, _ := site.AnalyticsBootstrap(); provider != "off" {
		t.Fatalf("provisional content exposed analytics %q", provider)
	}

	authorization := temporaryAuthorization()
	if err := site.ValidateProductionLegalWithAuthorization(authorization); err != nil {
		t.Fatalf("synthetic authorized fixture rejected: %v", err)
	}
	if err := site.EnableTemporaryPublication(authorization); err != nil {
		t.Fatalf("EnableTemporaryPublication: %v", err)
	}

	for _, id := range allLegalPageIDs {
		rec := request(t, site, http.MethodGet, "/en/legal/"+id, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d", id, rec.Code)
			continue
		}
		body := bodyOf(rec)
		for _, absent := range []string{
			"(provisional)", "ds-legal-banner", "This is a provisional legal document",
			"ds-badge--warning", "counsel review is still pending",
			"not final legal or compliance approval", "phase7-provisional-1",
		} {
			if strings.Contains(body, absent) {
				t.Errorf("%s still shows presentation label %q", id, absent)
			}
		}
		for _, present := range []string{syntheticTemporaryVersion, syntheticTemporaryDate, "noindex,nofollow"} {
			if !strings.Contains(body, present) {
				t.Errorf("%s missing %q", id, present)
			}
		}
		page := site.content.PageByID("en", id)
		if page == nil || !page.Provisional {
			t.Errorf("%s lost its internal provisional status", id)
			continue
		}
		if status := site.FinalLegalDocument("en", id); status.Final {
			t.Errorf("%s became final through the temporary authorization", id)
		}
	}
	terms := bodyOf(request(t, site, http.MethodGet, "/en/legal/terms", "example.test"))
	if strings.Contains(terms, "include applicable VAT") || !strings.Contains(terms, syntheticTermsVAT) {
		t.Error("temporary terms did not keep the approved VAT replacement only")
	}
	refund := bodyOf(request(t, site, http.MethodGet, "/en/legal/refund-and-withdrawal", "example.test"))
	if strings.Contains(refund, "refunds include the VAT/tax included") || !strings.Contains(refund, syntheticRefundTax) {
		t.Error("temporary refund page did not keep the approved tax replacement only")
	}
	if !strings.Contains(bodyOf(request(t, site, http.MethodGet, "/en/legal/call-consent", "example.test")),
		"The production call script must include the approved wording equivalent to:") {
		t.Error("kept in-body caveat disappeared")
	}
	imprint := bodyOf(request(t, site, http.MethodGet, "/en/legal/imprint", "example.test"))
	for _, present := range []string{"Example Operator GmbH", "Example Street 1, 1010 Vienna", "contact@example.test"} {
		if !strings.Contains(imprint, present) {
			t.Errorf("authorized imprint missing identity field %q", present)
		}
	}
	status := site.WithdrawalPolicyStatus("en")
	if status.PolicyFinal || status.TermsFinal {
		t.Fatalf("temporary publication opened final withdrawal status: %+v", status)
	}
	if status.WindowDays != 14 {
		t.Fatalf("published withdrawal window = %d, want 14", status.WindowDays)
	}
	if provider, measurement := site.AnalyticsBootstrap(); provider != "off" || measurement != "" {
		t.Fatalf("temporary publication opened analytics: %q %q", provider, measurement)
	}
	required, err := site.RequiredLegalDocuments(context.Background(), "en")
	if err != nil {
		t.Fatalf("RequiredLegalDocuments: %v", err)
	}
	for _, doc := range required {
		if strings.Contains(doc.Title, "provisional") {
			t.Errorf("authorized legal acceptance title still has a provisional label: %q", doc.Title)
		}
	}
	consents, err := site.RequiredCallConsentDocuments(context.Background(), "en")
	if err != nil {
		t.Fatalf("RequiredCallConsentDocuments: %v", err)
	}
	for _, doc := range consents {
		if strings.Contains(doc.Title, "provisional") {
			t.Errorf("authorized call consent title still has a provisional label: %q", doc.Title)
		}
	}
}

func TestTemporaryPublicationGateFailsClosedOnMismatchOrDeletedCaveat(t *testing.T) {
	cases := []struct {
		name       string
		want       string
		mutateFS   func(t *testing.T, fsys fstest.MapFS)
		mutateSite func(t *testing.T, site *Site)
	}{
		{
			name: "kept caveat deleted",
			want: "required caveat",
			mutateFS: func(t *testing.T, fsys fstest.MapFS) {
				replaceLegalText(t, fsys, "subprocessors",
					"These providers are enabled only after the corresponding production gates, DPAs and transfer assessments are approved. They are the intended production stack; the final list must be confirmed with counsel/owner and kept current.",
					"Synthetic replacement that removes the required caveat.")
			},
		},
		{
			name: "required replacement missing",
			want: "approved replacement",
			mutateFS: func(t *testing.T, fsys fstest.MapFS) {
				replaceLegalText(t, fsys, "terms", syntheticTermsVAT, "Prices are in euro and include applicable VAT unless stated otherwise.")
			},
		},
		{
			name: "replaced caveat still published",
			want: "replaced caveat",
			mutateFS: func(t *testing.T, fsys fstest.MapFS) {
				replaceLegalText(t, fsys, "terms", syntheticTermsVAT,
					"Prices are in euro and include applicable VAT unless stated otherwise. "+syntheticTermsVAT)
			},
		},
		{
			name: "identity mismatch",
			want: "identity",
			mutateFS: func(t *testing.T, fsys fstest.MapFS) {
				identity := readMapJSON(t, fsys, "content/legal-identity.json")
				identity["contact_email"] = "other@example.test"
				writeMapJSON(t, fsys, "content/legal-identity.json", identity)
			},
		},
		{
			name: "version mismatch",
			want: "version",
			mutateFS: func(t *testing.T, fsys fstest.MapFS) {
				page := readMapJSON(t, fsys, "content/en/legal/terms.json")
				page["version"] = "other-temporary-1"
				writeMapJSON(t, fsys, "content/en/legal/terms.json", page)
			},
		},
		{
			name: "unreviewed page",
			want: "not reviewed",
			mutateSite: func(t *testing.T, site *Site) {
				site.content.Pages["en"]["terms"].Reviewed = false
			},
		},
		{
			name: "published withdrawal window mismatch",
			want: "withdrawal window",
			mutateSite: func(t *testing.T, site *Site) {
				site.content.Pages["en"]["refund-and-withdrawal"].WithdrawalWindowDays = 7
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := temporaryLegalFixture(t)
			if tc.mutateFS != nil {
				tc.mutateFS(t, fsys)
			}
			site := siteFor(t, fsys, defaultCfg(), nil)
			if tc.mutateSite != nil {
				tc.mutateSite(t, site)
			}
			err := site.ValidateProductionLegalWithAuthorization(temporaryAuthorization())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
			if site.temporaryPublication != nil {
				t.Fatal("failed gate stored an authorization")
			}
		})
	}
}

func TestTemporaryPublicationGateRejectsAuthorizationWindowMismatch(t *testing.T) {
	fsys := temporaryLegalFixture(t)
	site := siteFor(t, fsys, defaultCfg(), nil)
	authorization := temporaryAuthorization()
	authorization.Withdrawal.WindowDays = 7
	err := site.ValidateProductionLegalWithAuthorization(authorization)
	if err == nil || !strings.Contains(err.Error(), "withdrawal window") {
		t.Fatalf("err = %v", err)
	}
}

func TestTemporaryPublicationGateRejectsExtraContentLegalPage(t *testing.T) {
	fsys := temporaryLegalFixture(t)
	site := siteFor(t, fsys, defaultCfg(), nil)
	site.content.Pages["en"]["unexpected"] = &Page{
		ID: "unexpected", Slug: "legal/unexpected", Locale: "en", Title: "Unexpected",
		Description: "Synthetic extra page.", Reviewed: true, Provisional: true,
		Version: syntheticTemporaryVersion, EffectiveDate: syntheticTemporaryDate,
		Legal: true,
	}
	err := site.ValidateProductionLegalWithAuthorization(temporaryAuthorization())
	if err == nil || !strings.Contains(err.Error(), "not covered by the launch authorization") {
		t.Fatalf("err = %v", err)
	}
}

func TestShippedLegalContentPreservesEveryInventoryCaveat(t *testing.T) {
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range launch.InventoryPageIDs() {
		page := content.PageByID("en", id)
		if page == nil {
			t.Errorf("missing legal page %q", id)
			continue
		}
		joined := strings.Join(legalPageTexts(page), "\n")
		approvedReplacements := map[string]string{
			"terms-prices-vat":     "Prices are in euro and exclude VAT. Any applicable VAT is added at checkout where applicable.",
			"refund-tax-inclusive": "Taxes: refunds include the VAT/tax charged on the refunded part at checkout, as required by law.",
		}
		notes, _ := launch.InventoryNotes(id)
		for _, note := range notes {
			if strings.Contains(joined, note.Caveat) {
				continue
			}
			if note.Requirement == launch.ReplaceRequired && strings.Contains(joined, approvedReplacements[note.Key]) {
				continue
			}
			t.Errorf("%s: inventory caveat %q was silently deleted", id, note.Key)
		}
	}
}
