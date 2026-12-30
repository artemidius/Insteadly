package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
)

var promoHTTPNow = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func newPromoAdminServer(t *testing.T) (*httptest.Server, *app.App, *local.Store, *idfake.Fake, *http.Cookie, domain.User) {
	t.Helper()
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	a.Admin.Now = func() time.Time { return promoHTTPNow }
	adminCookie, _ := signedInFirebase(t, ts, provider, "uid-promo-admin", "promo-admin@example.test")
	admin := adminUserFor(t, store, "uid-promo-admin")
	if _, err := store.BootstrapAdmin(context.Background(), "operator", "bootstrap", admin.ID, promoHTTPNow); err != nil {
		t.Fatal(err)
	}
	return ts, a, store, provider, adminCookie, admin
}

func promoCreateBody(t *testing.T, fields map[string]any) string {
	t.Helper()
	body, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func promoAuditEvents(t *testing.T, store *local.Store) []domain.OperatorAuditEvent {
	t.Helper()
	events, _, err := store.ListOperatorAudit(context.Background(), 100, "")
	if err != nil {
		t.Fatal(err)
	}
	out := make([]domain.OperatorAuditEvent, 0)
	for _, event := range events {
		if event.Action == domain.PromoActionCodeCreate {
			out = append(out, event)
		}
	}
	return out
}

func TestAdminPromotionsRequireAdminCreateListAndAudit(t *testing.T) {
	ts, _, store, provider, adminCookie, admin := newPromoAdminServer(t)
	plainCookie, _ := signedInFirebase(t, ts, provider, "uid-promo-plain", "promo-plain@example.test")

	for _, check := range []struct {
		cookie *http.Cookie
		status int
	}{
		{nil, http.StatusUnauthorized},
		{plainCookie, http.StatusForbidden},
	} {
		resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions", "", check.cookie)
		if resp.StatusCode != check.status {
			t.Fatalf("list status = %d, want %d", resp.StatusCode, check.status)
		}
		resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/promotions",
			promoCreateBody(t, map[string]any{"points": 10, "activate_before": "2026-12-31"}), check.cookie)
		if resp.StatusCode != check.status {
			t.Fatalf("create status = %d, want %d", resp.StatusCode, check.status)
		}
	}
	if events := promoAuditEvents(t, store); len(events) != 0 {
		t.Fatalf("unauthorized creates audited: %+v", events)
	}

	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/promotions",
		promoCreateBody(t, map[string]any{"points": 250, "activate_before": "2026-12-31"}), adminCookie)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("create headers not no-store/nosniff: %v", resp.Header)
	}
	var created adminPromoCodeResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || len(created.Code) != domain.PromoCodeLength {
		t.Fatalf("created = %+v", created)
	}
	if created.Points != 250 || created.ActivateBefore != "2026-12-31" ||
		created.ActivationLimit != 1 || created.ActivationsUsed != 0 ||
		!created.CreatedAt.Equal(promoHTTPNow) {
		t.Fatalf("created shape = %+v", created)
	}

	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("list headers not no-store/nosniff: %v", resp.Header)
	}
	var list adminPromotionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.PromoCodes) != 1 || list.NextCursor != "" {
		t.Fatalf("list = %+v", list)
	}
	if list.PromoCodes[0] != created {
		t.Fatalf("listed = %+v, want %+v", list.PromoCodes[0], created)
	}
	audits := promoAuditEvents(t, store)
	if len(audits) != 1 {
		t.Fatalf("promo audit rows = %d, want 1", len(audits))
	}
	audit := audits[0]
	if audit.ActorKind != "admin" || audit.ActorRole != "admin" || audit.ActorUserID != admin.ID ||
		audit.SubjectType != "promo_code" || audit.SubjectID != created.ID ||
		audit.Outcome != "allowed" || audit.ReasonCode != "promo_code_created" || len(audit.Metadata) != 0 {
		t.Fatalf("audit = %+v", audit)
	}
	lots, err := store.ListAllLots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := store.ListAllLedger(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 0 || len(ledger) != 0 {
		t.Fatalf("promo listed/created wrote credits: lots=%d ledger=%d", len(lots), len(ledger))
	}
	for _, limit := range []string{"0", "101", "abc"} {
		resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions?limit="+limit, "", adminCookie)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("limit %s status = %d, want 400", limit, resp.StatusCode)
		}
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions?cursor=bad", "", adminCookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("invalid cursor status = %d, want 400", resp.StatusCode)
	}
}

func TestAdminPromotionCreateRejectsInvalidBodiesWithoutRows(t *testing.T) {
	ts, _, store, _, adminCookie, _ := newPromoAdminServer(t)
	valid := `{"points":10,"activate_before":"2026-12-31"}`
	invalid := []string{
		`{"activate_before":"2026-12-31"}`,
		`{"points":10}`,
		`{"points":0,"activate_before":"2026-12-31"}`,
		`{"points":-1,"activate_before":"2026-12-31"}`,
		`{"points":1.5,"activate_before":"2026-12-31"}`,
		`{"points":"10","activate_before":"2026-12-31"}`,
		`{"points":2147483648,"activate_before":"2026-12-31"}`,
		`{"points":null,"activate_before":"2026-12-31"}`,
		`{"points":10,"activate_before":null}`,
		`{"points":10,"activate_before":"2026-12-30"}`,
		`{"points":10,"activate_before":"2026-12-30T12:00:00Z"}`,
		`{"points":10,"activate_before":"12/31/2026"}`,
		`{"points":10,"activate_before":"2026-13-01"}`,
		`{"points":10,"activate_before":"2026-2-1"}`,
		`{"points":10,"activate_before":"2026-12-31","activation_limit":0}`,
		`{"points":10,"activate_before":"2026-12-31","activation_limit":-1}`,
		`{"points":10,"activate_before":"2026-12-31","activation_limit":1.5}`,
		`{"points":10,"activate_before":"2026-12-31","activation_limit":"1"}`,
		`{"points":10,"activate_before":"2026-12-31","activation_limit":null}`,
		`{"points":10,"activate_before":"2026-12-31","activation_limit":2147483648}`,
		`{"points":10,"activate_before":"2026-12-31","code":"0123456789AB"}`,
		`{"points":10,"activate_before":"2026-12-31","id":"client-id"}`,
		`{"points":10,"activate_before":"2026-12-31","created_by":"client"}`,
		`{"points":10,"activate_before":"2026-12-31","activations_used":1}`,
		`{"points":10,"activate_before":"2026-12-31","unknown":true}`,
		`{`,
		valid + ` {}`,
	}
	for _, body := range invalid {
		resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/promotions", body, adminCookie)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("body %s status = %d, want 400", body, resp.StatusCode)
		}
	}
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/admin/promotions", strings.NewReader(valid))
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(adminCookie)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("missing Content-Type status = %d, want 400", resp.StatusCode)
	}

	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list after invalid creates status = %d", resp.StatusCode)
	}
	var list adminPromotionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.PromoCodes) != 0 {
		t.Fatalf("invalid creates left promos: %+v", list.PromoCodes)
	}
	if events := promoAuditEvents(t, store); len(events) != 0 {
		t.Fatalf("invalid creates left audit rows: %+v", events)
	}
	lots, err := store.ListAllLots(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := store.ListAllLedger(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 0 || len(ledger) != 0 {
		t.Fatalf("invalid creates wrote credits: lots=%d ledger=%d", len(lots), len(ledger))
	}
}

func TestAdminPromotionCreateRequiresStrictlyFutureDeadline(t *testing.T) {
	ts, a, _, _, adminCookie, _ := newPromoAdminServer(t)
	a.Admin.Now = func() time.Time { return time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC) }
	for _, date := range []string{"2026-12-31", "2026-12-30"} {
		resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/promotions",
			promoCreateBody(t, map[string]any{"points": 10, "activate_before": date}), adminCookie)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("deadline %s status = %d, want 400", date, resp.StatusCode)
		}
	}
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/promotions",
		promoCreateBody(t, map[string]any{"points": 10, "activate_before": "2027-01-01"}), adminCookie)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("future deadline status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var created adminPromoCodeResponse
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ActivateBefore != "2027-01-01" {
		t.Fatalf("activate_before = %q", created.ActivateBefore)
	}
}

func TestAdminPromotionsListOrdersPagesAndLimits(t *testing.T) {
	ts, a, _, _, adminCookie, _ := newPromoAdminServer(t)
	now := promoHTTPNow
	a.Admin.Now = func() time.Time { return now }
	var created []adminPromoCodeResponse
	for i, points := range []int{10, 20, 30} {
		body := map[string]any{"points": points, "activate_before": "2027-01-10"}
		if i == 2 {
			body["activation_limit"] = 5
		}
		resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/promotions", promoCreateBody(t, body), adminCookie)
		if resp.StatusCode != http.StatusCreated {
			t.Fatalf("create %d status = %d: %s", i, resp.StatusCode, readBody(t, resp))
		}
		var promo adminPromoCodeResponse
		if err := json.NewDecoder(resp.Body).Decode(&promo); err != nil {
			t.Fatal(err)
		}
		created = append(created, promo)
		now = now.Add(time.Minute)
	}
	if created[2].ActivationLimit != 5 {
		t.Fatalf("explicit limit = %d, want 5", created[2].ActivationLimit)
	}

	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions?limit=2", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first page status = %d", resp.StatusCode)
	}
	var page adminPromotionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	if len(page.PromoCodes) != 2 || page.NextCursor == "" ||
		page.PromoCodes[0].ID != created[2].ID || page.PromoCodes[1].ID != created[1].ID {
		t.Fatalf("first page = %+v", page)
	}
	resp = doWithCookie(t, ts, http.MethodGet,
		"/api/v1/admin/promotions?limit=2&cursor="+url.QueryEscape(page.NextCursor), "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("second page status = %d", resp.StatusCode)
	}
	var rest adminPromotionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&rest); err != nil {
		t.Fatal(err)
	}
	if len(rest.PromoCodes) != 1 || rest.NextCursor != "" || rest.PromoCodes[0].ID != created[0].ID {
		t.Fatalf("second page = %+v", rest)
	}
	for _, promo := range append(page.PromoCodes, rest.PromoCodes...) {
		if promo.ActivationsUsed != 0 {
			t.Errorf("activations_used = %d, want 0", promo.ActivationsUsed)
		}
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("default limit status = %d", resp.StatusCode)
	}
	var all adminPromotionsResponse
	if err := json.NewDecoder(resp.Body).Decode(&all); err != nil {
		t.Fatal(err)
	}
	if len(all.PromoCodes) != 3 || all.NextCursor != "" {
		t.Fatalf("default page = %+v", all)
	}
}

func TestAdminPromotionsComposeWithAccountRateLimit(t *testing.T) {
	ts, _, provider, _, store := newFirebaseServer(t, func(cfg *config.Config) {
		cfg.RateLimits = config.RateLimits{
			Enabled: true,
			JSON:    `{"account":{"requests":1,"window_seconds":60}}`,
		}
	})
	adminCookie, _ := signedInFirebase(t, ts, provider, "uid-promo-ratelimit", "promo-ratelimit@example.test")
	admin := adminUserFor(t, store, "uid-promo-ratelimit")
	if _, err := store.BootstrapAdmin(context.Background(), "operator", "bootstrap", admin.ID, promoHTTPNow); err != nil {
		t.Fatal(err)
	}
	first := doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions", "", adminCookie)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d: %s", first.StatusCode, readBody(t, first))
	}
	second := doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/promotions", "", adminCookie)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.StatusCode)
	}
	if second.Header.Get("Retry-After") == "" ||
		second.Header.Get("Cache-Control") != "no-store" ||
		second.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("429 headers = %v", second.Header)
	}
	if code := decodeErr(t, second).Error.Code; code != "rate_limited" {
		t.Fatalf("429 code = %q", code)
	}
}
