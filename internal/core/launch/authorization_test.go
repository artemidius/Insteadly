package launch

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func boolPtr(value bool) *bool { return &value }

func validTemporaryCopy() *TemporaryCopy {
	pages := make([]TemporaryCopyPage, 0, len(InventoryPageIDs()))
	for _, id := range InventoryPageIDs() {
		notes, _ := InventoryNotes(id)
		resolutions := make([]NoteResolution, 0, len(notes))
		for _, note := range notes {
			resolution := NoteResolution{Key: note.Key, Action: ActionKeep}
			if note.Requirement == ReplaceRequired {
				resolution = NoteResolution{
					Key: note.Key, Action: ActionReplace,
					Replacement: "Synthetic owner-approved replacement for " + note.Key + ".",
					Source:      "synthetic owner/legal fixture", Date: "2026-12-31",
				}
			}
			resolutions = append(resolutions, resolution)
		}
		pages = append(pages, TemporaryCopyPage{Locale: "en", ID: id, Notes: resolutions})
	}
	return &TemporaryCopy{Pages: pages}
}

func validAuthorization() Authorization {
	pages := make([]LegalPage, 0, len(InventoryPageIDs()))
	for _, id := range InventoryPageIDs() {
		pages = append(pages, LegalPage{
			Locale: "en", ID: id, Version: "test-temporary-1", EffectiveDate: "2026-12-31",
		})
	}
	return Authorization{
		SchemaVersion:   SchemaVersion,
		Environment:     EnvironmentProduction,
		Scope:           ScopeTemporaryCheckoutOnly,
		Owner:           "synthetic-owner",
		AuthorizedAt:    "2026-12-20T10:00:00Z",
		CounselReviewed: boolPtr(false),
		OperatorIdentity: OperatorIdentity{
			EntityName: "Example Operator S.r.l.", RegisteredAddress: "Example Street 1, 1010 Vienna",
			ContactEmail: "contact@example.test",
		},
		LaunchLocales: append([]string(nil), RequiredLaunchLocales...),
		LegalPages:    pages,
		MarketIDs:     append([]string(nil), RequiredMarketIDs...),
		OfferIDs:      append([]string(nil), RequiredOfferIDs...),
		Withdrawal: &WithdrawalCoverage{
			Covered: boolPtr(true), PolicyVersion: "test-temporary-1", TermsVersion: "test-temporary-1",
			CalculationVersion: SupportedWithdrawalCalculationVersion, WindowDays: 14,
			CounselReviewed: boolPtr(false),
		},
		TemporaryCopy:    validTemporaryCopy(),
		DeferredControls: append([]string(nil), RequiredDeferredControls...),
	}
}

func TestAuthorizationValidSyntheticFixture(t *testing.T) {
	authorization := validAuthorization()
	if err := authorization.Validate(); err != nil {
		t.Fatalf("valid synthetic authorization rejected: %v", err)
	}
	if page, ok := authorization.FindPage("en", "terms"); !ok || page.Version != "test-temporary-1" {
		t.Fatalf("FindPage = %+v, %v", page, ok)
	}
}

func TestAuthorizationAcceptsArrangeCallsScope(t *testing.T) {
	checkoutOnly := validAuthorization()
	if !checkoutOnly.CheckoutOnly() || checkoutOnly.ArrangeCalls() {
		t.Fatalf("checkout-only scope predicates: checkout=%v arrange=%v", checkoutOnly.CheckoutOnly(), checkoutOnly.ArrangeCalls())
	}
	arrange := validAuthorization()
	arrange.Scope = ScopeArrangeCalls
	if err := arrange.Validate(); err != nil {
		t.Fatalf("valid arrange-calls authorization rejected: %v", err)
	}
	if !arrange.ArrangeCalls() || arrange.CheckoutOnly() {
		t.Fatalf("arrange scope predicates: checkout=%v arrange=%v", arrange.CheckoutOnly(), arrange.ArrangeCalls())
	}
	path := filepath.Join(t.TempDir(), "arrange.json")
	data, err := json.Marshal(arrange)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadAuthorization(path)
	if err != nil {
		t.Fatalf("arrange-calls authorization not loaded: %v", err)
	}
	if !loaded.ArrangeCalls() || loaded.Scope != ScopeArrangeCalls {
		t.Fatalf("loaded arrange scope = %q", loaded.Scope)
	}
}

func TestLoadAuthorizationIsStrictAndExplicit(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	data, err := json.Marshal(validAuthorization())
	if err != nil {
		t.Fatal(err)
	}
	valid := string(data)
	if _, err := LoadAuthorization(write("valid.json", valid)); err != nil {
		t.Fatalf("valid authorization rejected: %v", err)
	}
	if _, err := LoadAuthorization(""); err == nil {
		t.Fatal("empty authorization path accepted")
	}
	if _, err := LoadAuthorization(write("empty.json", "")); err == nil {
		t.Fatal("empty authorization file accepted")
	}
	if _, err := LoadAuthorization(write("unknown.json", strings.TrimSuffix(valid, "}")+`,"extra":true}`)); err == nil {
		t.Fatal("unknown authorization field accepted")
	}
	if _, err := LoadAuthorization(write("trailing.json", valid+"{}")); err == nil {
		t.Fatal("trailing authorization content accepted")
	}
	if _, err := LoadAuthorization(write("malformed.json", "{")); err == nil {
		t.Fatal("malformed authorization accepted")
	}
	withoutCounsel := strings.Replace(valid, `"counsel_reviewed":false,`, "", 1)
	if _, err := LoadAuthorization(write("no-counsel.json", withoutCounsel)); err == nil {
		t.Fatal("authorization without counsel_reviewed accepted")
	}
}

func TestAuthorizationRejectsIncompleteOrBroaderRecords(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Authorization)
	}{
		{"schema", func(a *Authorization) { a.SchemaVersion = "launch-authorization-v2" }},
		{"environment", func(a *Authorization) { a.Environment = "development" }},
		{"scope", func(a *Authorization) { a.Scope = "full-production" }},
		{"owner missing", func(a *Authorization) { a.Owner = " " }},
		{"authorized_at", func(a *Authorization) { a.AuthorizedAt = "yesterday" }},
		{"counsel missing", func(a *Authorization) { a.CounselReviewed = nil }},
		{"counsel true", func(a *Authorization) { a.CounselReviewed = boolPtr(true) }},
		{"identity missing", func(a *Authorization) { a.OperatorIdentity.ContactEmail = "" }},
		{"identity placeholder", func(a *Authorization) { a.OperatorIdentity.EntityName = "[TO BE PROVIDED]" }},
		{"locales extra", func(a *Authorization) { a.LaunchLocales = []string{"en", "de"} }},
		{"locales missing", func(a *Authorization) { a.LaunchLocales = nil }},
		{"locales duplicate", func(a *Authorization) { a.LaunchLocales = []string{"en", "en"} }},
		{"page missing", func(a *Authorization) { a.LegalPages = a.LegalPages[1:] }},
		{"page extra", func(a *Authorization) {
			a.LegalPages = append(a.LegalPages, LegalPage{Locale: "en", ID: "marketing", Version: "test-temporary-1", EffectiveDate: "2026-12-31"})
		}},
		{"page duplicate", func(a *Authorization) { a.LegalPages = append(a.LegalPages, a.LegalPages[0]) }},
		{"page version missing", func(a *Authorization) { a.LegalPages[0].Version = "" }},
		{"page final version", func(a *Authorization) { a.LegalPages[0].Version = "phase7-final-1" }},
		{"page date", func(a *Authorization) { a.LegalPages[0].EffectiveDate = "2026-13-40" }},
		{"market extra", func(a *Authorization) { a.MarketIDs = []string{"at-vienna", "de-vienna"} }},
		{"market missing", func(a *Authorization) { a.MarketIDs = nil }},
		{"offer extra", func(a *Authorization) { a.OfferIDs = []string{"calls-5", "calls-10", "calls-20", "calls-50"} }},
		{"offer missing", func(a *Authorization) { a.OfferIDs = []string{"calls-5"} }},
		{"withdrawal missing", func(a *Authorization) { a.Withdrawal = nil }},
		{"withdrawal covered missing", func(a *Authorization) { a.Withdrawal.Covered = nil }},
		{"withdrawal uncovered with fields", func(a *Authorization) {
			a.Withdrawal.Covered = boolPtr(false)
		}},
		{"withdrawal policy missing", func(a *Authorization) { a.Withdrawal.PolicyVersion = "" }},
		{"withdrawal calc", func(a *Authorization) { a.Withdrawal.CalculationVersion = "invented" }},
		{"withdrawal window", func(a *Authorization) { a.Withdrawal.WindowDays = 0 }},
		{"withdrawal counsel missing", func(a *Authorization) { a.Withdrawal.CounselReviewed = nil }},
		{"withdrawal counsel true", func(a *Authorization) { a.Withdrawal.CounselReviewed = boolPtr(true) }},
		{"withdrawal policy version mismatch", func(a *Authorization) { a.Withdrawal.PolicyVersion = "other" }},
		{"withdrawal terms version mismatch", func(a *Authorization) { a.Withdrawal.TermsVersion = "other" }},
		{"temporary copy missing", func(a *Authorization) { a.TemporaryCopy = nil }},
		{"temporary copy page missing", func(a *Authorization) { a.TemporaryCopy.Pages = a.TemporaryCopy.Pages[1:] }},
		{"temporary copy page extra", func(a *Authorization) {
			a.TemporaryCopy.Pages = append(a.TemporaryCopy.Pages, TemporaryCopyPage{Locale: "en", ID: "marketing"})
		}},
		{"temporary copy unknown note", func(a *Authorization) {
			a.TemporaryCopy.Pages[0].Notes = append(a.TemporaryCopy.Pages[0].Notes, NoteResolution{Key: "unknown", Action: ActionKeep})
		}},
		{"temporary copy missing note", func(a *Authorization) {
			for i := range a.TemporaryCopy.Pages {
				if a.TemporaryCopy.Pages[i].ID == "terms" {
					a.TemporaryCopy.Pages[i].Notes = a.TemporaryCopy.Pages[i].Notes[1:]
				}
			}
		}},
		{"required replacement kept", func(a *Authorization) {
			for i := range a.TemporaryCopy.Pages {
				if a.TemporaryCopy.Pages[i].ID != "terms" {
					continue
				}
				for j := range a.TemporaryCopy.Pages[i].Notes {
					if a.TemporaryCopy.Pages[i].Notes[j].Key == "terms-prices-vat" {
						a.TemporaryCopy.Pages[i].Notes[j] = NoteResolution{Key: "terms-prices-vat", Action: ActionKeep}
					}
				}
			}
		}},
		{"keep carries replacement", func(a *Authorization) {
			a.TemporaryCopy.Pages[0].Notes = append(a.TemporaryCopy.Pages[0].Notes, NoteResolution{
				Key: "call-consent-production-script", Action: ActionKeep, Replacement: "extra",
			})
		}},
		{"replace missing text", func(a *Authorization) {
			for i := range a.TemporaryCopy.Pages {
				if a.TemporaryCopy.Pages[i].ID != "terms" {
					continue
				}
				for j := range a.TemporaryCopy.Pages[i].Notes {
					if a.TemporaryCopy.Pages[i].Notes[j].Key == "terms-prices-vat" {
						a.TemporaryCopy.Pages[i].Notes[j].Replacement = ""
					}
				}
			}
		}},
		{"replace missing source", func(a *Authorization) {
			for i := range a.TemporaryCopy.Pages {
				if a.TemporaryCopy.Pages[i].ID != "terms" {
					continue
				}
				for j := range a.TemporaryCopy.Pages[i].Notes {
					if a.TemporaryCopy.Pages[i].Notes[j].Key == "terms-prices-vat" {
						a.TemporaryCopy.Pages[i].Notes[j].Source = ""
					}
				}
			}
		}},
		{"replace bad date", func(a *Authorization) {
			for i := range a.TemporaryCopy.Pages {
				if a.TemporaryCopy.Pages[i].ID != "terms" {
					continue
				}
				for j := range a.TemporaryCopy.Pages[i].Notes {
					if a.TemporaryCopy.Pages[i].Notes[j].Key == "terms-prices-vat" {
						a.TemporaryCopy.Pages[i].Notes[j].Date = "soon"
					}
				}
			}
		}},
		{"replace repeats caveat", func(a *Authorization) {
			for i := range a.TemporaryCopy.Pages {
				if a.TemporaryCopy.Pages[i].ID != "terms" {
					continue
				}
				for j := range a.TemporaryCopy.Pages[i].Notes {
					if a.TemporaryCopy.Pages[i].Notes[j].Key == "terms-prices-vat" {
						for _, note := range InventoryPages["terms"] {
							if note.Key == "terms-prices-vat" {
								a.TemporaryCopy.Pages[i].Notes[j].Replacement = note.Caveat
							}
						}
					}
				}
			}
		}},
		{"deferred missing", func(a *Authorization) { a.DeferredControls = a.DeferredControls[1:] }},
		{"deferred extra", func(a *Authorization) { a.DeferredControls = append(a.DeferredControls, "other") }},
		{"deferred duplicate", func(a *Authorization) { a.DeferredControls = append(a.DeferredControls, "alerting") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			authorization := validAuthorization()
			tc.mutate(&authorization)
			if err := authorization.Validate(); err == nil {
				t.Fatal("invalid authorization accepted")
			}
		})
	}
}

func TestAuthorizationAllowsExplicitUncoveredWithdrawal(t *testing.T) {
	authorization := validAuthorization()
	authorization.Withdrawal = &WithdrawalCoverage{Covered: boolPtr(false)}
	if err := authorization.Validate(); err != nil {
		t.Fatalf("explicit uncovered withdrawal rejected: %v", err)
	}
	authorization.Withdrawal = &WithdrawalCoverage{Covered: boolPtr(false), PolicyVersion: "test-temporary-1"}
	if err := authorization.Validate(); err == nil {
		t.Fatal("uncovered withdrawal carrying version fields accepted")
	}
}

func TestInventoryCoversEveryLegalPageAndRequiredReplacement(t *testing.T) {
	ids := InventoryPageIDs()
	if len(ids) != 9 {
		t.Fatalf("inventory pages = %v", ids)
	}
	required := map[string]bool{"terms-prices-vat": true, "refund-tax-inclusive": true}
	for _, id := range ids {
		notes, ok := InventoryNotes(id)
		if !ok {
			t.Errorf("inventory page %q missing", id)
			continue
		}
		for _, note := range notes {
			if note.Key == "" || note.Caveat == "" {
				t.Errorf("inventory page %q has an empty note: %+v", id, note)
			}
			if note.Requirement == ReplaceRequired {
				if !required[note.Key] {
					t.Errorf("unexpected required replacement %q", note.Key)
				}
				delete(required, note.Key)
			}
		}
	}
	if len(required) != 0 {
		t.Errorf("required replacements not marked: %v", required)
	}
}
