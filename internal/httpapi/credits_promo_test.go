package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func createPromoForHTTP(t *testing.T, stage *creditsStage, creator domain.UserID, code string, points, limit int, deadline time.Time) domain.PromoCode {
	t.Helper()
	promo := domain.PromoCode{
		ID: domain.NewPromoCodeID(), Code: code, Points: points,
		ActivateBefore: deadline, ActivationLimit: limit, ActivationsUsed: 0,
		CreatedBy: creator, CreatedAt: deadline.Add(-time.Hour),
	}
	audit := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: promo.CreatedAt, ActorKind: "admin",
		ActorUserID: creator, ActorRole: "admin", Action: domain.PromoActionCodeCreate,
		SubjectType: domain.PromoSubjectType, SubjectID: promo.ID,
		Outcome: "allowed", ReasonCode: domain.PromoReasonCodeCreated,
	}
	if err := stage.store.CreatePromoCode(context.Background(), promo, audit); err != nil {
		t.Fatalf("CreatePromoCode: %v", err)
	}
	return promo
}

func promoActivationAuditCount(t *testing.T, stage *creditsStage) int {
	t.Helper()
	events, _, err := stage.store.ListOperatorAudit(context.Background(), 200, "")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, event := range events {
		if event.Action == domain.PromoActionCodeActivate {
			count++
		}
	}
	return count
}

func decodePromoError(t *testing.T, resp *http.Response) (errEnvelope, string) {
	t.Helper()
	raw := readBody(t, resp)
	var envelope errEnvelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("decode error envelope: %v; body=%s", err, raw)
	}
	return envelope, raw
}

func TestCreditsPromoRedeemSuccessIsContentFreeAndNoStore(t *testing.T) {
	stage := newCreditsStage(t, nil)
	ctx := context.Background()
	const email = "promo-success@example.test"
	cookie := signInCredits(t, stage, "promo-success-uid", email, "+43123456789")
	user, err := stage.store.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2030, 2, 28, 10, 0, 0, 0, time.UTC)
	stage.credits.Now = func() time.Time { return fixed }
	promo := createPromoForHTTP(t, stage, user.ID, "0123456789AB", 250, 1, fixed.Add(24*time.Hour))

	resp := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{
		"code": " 0123-4567-89ab ",
	}, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	body := readBody(t, resp)
	if strings.Contains(body, "0123456789AB") || strings.Contains(body, "0123-4567-89ab") ||
		strings.Contains(body, promo.ID) {
		t.Fatalf("success response leaked the code or promo id: %s", body)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode success: %v", err)
	}
	if len(payload) != 2 {
		t.Fatalf("success payload keys = %v, want only credits_granted and expires_at", payload)
	}
	wantExpiry := time.Date(2031, 3, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
	if payload["credits_granted"] != float64(250) || payload["expires_at"] != wantExpiry {
		t.Fatalf("success payload = %v", payload)
	}
	lots, err := stage.store.ListAllLots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := stage.store.ListAllLedger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(lots) != 1 || len(ledger) != 1 {
		t.Fatalf("rows = lots %d ledger %d, want 1/1", len(lots), len(ledger))
	}
	if lots[0].Source != domain.CreditLotPromo || lots[0].UserID != user.ID ||
		lots[0].MarketID != domain.PromoGlobalMarketID || lots[0].MarketTimezone != domain.PromoGlobalMarketTimezone {
		t.Fatalf("promo lot = %+v", lots[0])
	}
	if ledger[0].Kind != domain.CreditGrant || ledger[0].Credits != 250 ||
		ledger[0].IdempotencyKey != domain.PromoActivationLedgerKey(promo.ID, user.ID) {
		t.Fatalf("grant ledger = %+v", ledger[0])
	}
	if promoActivationAuditCount(t, stage) != 1 {
		t.Fatal("success did not write exactly one activation audit")
	}
	balanceResp := postJSON(t, stage.ts, http.MethodGet, "/api/v1/credits/balance", nil, cookie)
	if balanceResp.StatusCode != http.StatusOK {
		t.Fatalf("balance status = %d", balanceResp.StatusCode)
	}
	var balance creditsBalanceResponse
	if err := json.NewDecoder(balanceResp.Body).Decode(&balance); err != nil {
		t.Fatal(err)
	}
	if balance.Available != 250 || len(balance.Lots) != 1 || balance.Lots[0].Source != string(domain.CreditLotPromo) {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestCreditsPromoErrorMappingNeverEchoesTheCode(t *testing.T) {
	stage := newCreditsStage(t, nil)
	ctx := context.Background()
	const creatorEmail = "promo-errors@example.test"
	creatorCookie := signInCredits(t, stage, "promo-errors-uid", creatorEmail, "+43123456789")
	creator, err := stage.store.GetUserByEmail(ctx, creatorEmail)
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC)
	stage.credits.Now = func() time.Time { return fixed }
	createPromoForHTTP(t, stage, creator.ID, "0123456789AC", 10, 1, fixed)                // equal deadline
	createPromoForHTTP(t, stage, creator.ID, "0123456789AD", 10, 5, fixed.Add(time.Hour)) // repeat use
	exhausted := createPromoForHTTP(t, stage, creator.ID, "0123456789AE", 10, 1, fixed.Add(time.Hour))

	cases := []struct {
		name    string
		body    string
		status  int
		code    string
		notCode string
	}{
		{"unknown", `{"code":"ZZZZZZZZZZZZ"}`, http.StatusUnprocessableEntity, "promo_code_invalid", "ZZZZZZZZZZZZ"},
		{"expired", `{"code":"0123456789AC"}`, http.StatusUnprocessableEntity, "promo_code_expired", "0123456789AC"},
		{"malformed_json", `{"code":`, http.StatusBadRequest, "bad_request", ""},
		{"wrong_type", `{"code":123}`, http.StatusBadRequest, "bad_request", ""},
		{"unknown_field", `{"code":"ZZZZZZZZZZZZ","user_id":"someone"}`, http.StatusBadRequest, "bad_request", "ZZZZZZZZZZZZ"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp := doWithCookie(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", tc.body, creatorCookie)
			envelope, raw := decodePromoError(t, resp)
			if resp.StatusCode != tc.status || envelope.Error.Code != tc.code {
				t.Fatalf("status/code = %d/%s, want %d/%s", resp.StatusCode, envelope.Error.Code, tc.status, tc.code)
			}
			if tc.notCode != "" && strings.Contains(raw, tc.notCode) {
				t.Fatalf("error echoed the submitted code: %s", raw)
			}
		})
	}

	repeatCookie := signInCredits(t, stage, "promo-repeat-uid", "promo-repeat@example.test", "+43123456789")
	first := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "0123456789AD"}, repeatCookie)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first repeat-use status = %d", first.StatusCode)
	}
	second := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "0123456789AD"}, repeatCookie)
	envelope, raw := decodePromoError(t, second)
	if second.StatusCode != http.StatusConflict || envelope.Error.Code != "promo_code_already_activated" {
		t.Fatalf("repeat status/code = %d/%s", second.StatusCode, envelope.Error.Code)
	}
	if strings.Contains(raw, "0123456789AD") {
		t.Fatalf("already-activated error echoed the code: %s", raw)
	}

	firstExhaust := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": exhausted.Code}, creatorCookie)
	if firstExhaust.StatusCode != http.StatusOK {
		t.Fatalf("first exhausted-promo status = %d", firstExhaust.StatusCode)
	}
	secondCookie := signInCredits(t, stage, "promo-exhausted-uid", "promo-exhausted@example.test", "+43123456789")
	exhaustedResp := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": exhausted.Code}, secondCookie)
	envelope, raw = decodePromoError(t, exhaustedResp)
	if exhaustedResp.StatusCode != http.StatusConflict || envelope.Error.Code != "promo_code_exhausted" {
		t.Fatalf("exhausted status/code = %d/%s", exhaustedResp.StatusCode, envelope.Error.Code)
	}
	if strings.Contains(raw, exhausted.Code) {
		t.Fatalf("exhausted error echoed the code: %s", raw)
	}

	// Failed attempts never write activation audit rows for the rejected cases. Only the
	// two successful activations above produced audit rows.
	if audits := promoActivationAuditCount(t, stage); audits != 2 {
		t.Fatalf("activation audits = %d, want only the 2 successes", audits)
	}
}

func TestCreditsPromoAuthSessionAndSuspensionGate(t *testing.T) {
	stage := newCreditsStage(t, nil)
	resp := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "ZZZZZZZZZZZZ"}, nil)
	envelope, raw := decodePromoError(t, resp)
	if resp.StatusCode != http.StatusUnauthorized || envelope.Error.Code != "unauthorized" {
		t.Fatalf("unauthenticated status/code = %d/%s", resp.StatusCode, envelope.Error.Code)
	}
	if strings.Contains(raw, "ZZZZZZZZZZZZ") {
		t.Fatal("401 response echoed the code")
	}

	const email = "promo-suspended@example.test"
	cookie := signInCredits(t, stage, "promo-suspended-uid", email, "+43123456789")
	user, err := stage.store.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stage.store.SetUserSuspended(context.Background(), user.ID, user.ID, true, "admin", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	resp = postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "ZZZZZZZZZZZZ"}, cookie)
	envelope, raw = decodePromoError(t, resp)
	if resp.StatusCode != http.StatusForbidden || envelope.Error.Code != "account_suspended" {
		t.Fatalf("suspended status/code = %d/%s", resp.StatusCode, envelope.Error.Code)
	}
	if strings.Contains(raw, "ZZZZZZZZZZZZ") {
		t.Fatal("suspended response echoed the code")
	}
}

func TestCreditsPromoUsesExistingAccountRateLimitClass(t *testing.T) {
	stage := newCreditsStage(t, func(cfg *config.Config) {
		cfg.RateLimits = config.RateLimits{Enabled: true, JSON: `{"account":{"requests":1,"window_seconds":60}}`}
	})
	ctx := context.Background()
	const email = "promo-limit@example.test"
	cookie := signInCredits(t, stage, "promo-limit-uid", email, "+43123456789")
	user, err := stage.store.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC)
	stage.credits.Now = func() time.Time { return fixed }
	createPromoForHTTP(t, stage, user.ID, "0123456789AB", 1, 5, fixed.Add(time.Hour))
	first := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "0123456789AB"}, cookie)
	if first.StatusCode != http.StatusOK {
		t.Fatalf("first status = %d: %s", first.StatusCode, readBody(t, first))
	}
	second := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "0123456789AB"}, cookie)
	envelope, _ := decodePromoError(t, second)
	if second.StatusCode != http.StatusTooManyRequests || envelope.Error.Code != "rate_limited" {
		t.Fatalf("second status/code = %d/%s, want 429/rate_limited", second.StatusCode, envelope.Error.Code)
	}
	if second.Header.Get("Retry-After") == "" {
		t.Fatal("429 missing Retry-After")
	}
}

func TestCreditsPromoAdminRedemptionStillUsesTheRealLedger(t *testing.T) {
	stage := newCreditsStage(t, nil)
	ctx := context.Background()
	const email = "promo-admin@example.test"
	cookie := signInCredits(t, stage, "promo-admin-uid", email, "+43123456789")
	user, err := stage.store.GetUserByEmail(ctx, email)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stage.store.SetUserRole(ctx, user.ID, user.ID, domain.UserRoleAdmin, "admin", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	requestID := domain.CallRequestID("admin-display-request")
	stage.credits.Requests = promoCallRequests{
		CallCardStore: stage.store,
		request: domain.CallRequest{
			ID: requestID, UserID: user.ID, MarketID: "at-vienna", Status: domain.RequestConfirmed,
		},
	}
	if _, err := stage.credits.Reserve(ctx, corecredits.ReserveInput{
		UserID: user.ID, RequestID: requestID, Actor: "test", Reason: "display not spendable",
		IdempotencyKey: "admin-display-not-spendable",
	}); !errors.Is(err, ports.ErrInsufficientCredits) {
		t.Fatalf("admin display balance became spendable: %v", err)
	}
	fixed := time.Date(2030, 3, 1, 10, 0, 0, 0, time.UTC)
	stage.credits.Now = func() time.Time { return fixed }
	createPromoForHTTP(t, stage, user.ID, "0123456789AB", 10, 1, fixed.Add(time.Hour))
	resp := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "0123456789AB"}, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin redeem status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if _, err := stage.credits.Reserve(ctx, corecredits.ReserveInput{
		UserID: user.ID, RequestID: requestID, Actor: "test", Reason: "real promo lot",
		IdempotencyKey: "admin-real-promo-reserve",
	}); err != nil {
		t.Fatalf("admin real promo lot was not spendable: %v", err)
	}
	lots, err := stage.store.ListAllLots(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := stage.store.ListAllLedger(ctx)
	if err != nil {
		t.Fatal(err)
	}
	grants := 0
	for _, entry := range ledger {
		if entry.Kind == domain.CreditGrant {
			grants++
		}
	}
	if len(lots) != 1 || lots[0].UserID != user.ID || lots[0].CreditsGranted != 10 || grants != 1 {
		t.Fatalf("admin redemption rows: lots=%d grants=%d", len(lots), grants)
	}
	balanceResp := postJSON(t, stage.ts, http.MethodGet, "/api/v1/credits/balance", nil, cookie)
	if balanceResp.StatusCode != http.StatusOK {
		t.Fatalf("balance status = %d", balanceResp.StatusCode)
	}
	var balance creditsBalanceResponse
	if err := json.NewDecoder(balanceResp.Body).Decode(&balance); err != nil {
		t.Fatal(err)
	}
	if balance.Available != adminDisplayedCredits {
		t.Fatalf("admin displayed balance = %d, want %d", balance.Available, adminDisplayedCredits)
	}
	if len(balance.Lots) != 1 || balance.Lots[0].Source != string(domain.CreditLotPromo) ||
		balance.Lots[0].CreditsGranted != 10 {
		t.Fatalf("admin real lots = %+v", balance.Lots)
	}
}

type promoCallRequests struct {
	ports.CallCardStore
	request domain.CallRequest
}

func (f promoCallRequests) GetCallRequest(_ context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	if f.request.UserID != userID || f.request.ID != id {
		return domain.CallRequest{}, ports.ErrNotFound
	}
	return f.request, nil
}

type failingPromoStore struct {
	ports.CreditStore
}

func (s failingPromoStore) RedeemPromo(context.Context, ports.PromoRedemptionRequest) (ports.PromoRedemptionResult, error) {
	return ports.PromoRedemptionResult{}, errors.New("synthetic promo store failure")
}

func TestCreditsPromoStoreFailureIsGenericAndDoesNotLogTheCode(t *testing.T) {
	stage := newCreditsStage(t, nil)
	const email = "promo-store-fail@example.test"
	cookie := signInCredits(t, stage, "promo-store-fail-uid", email, "+43123456789")
	stage.credits.Store = failingPromoStore{CreditStore: stage.store}
	var logs bytes.Buffer
	stage.app.Log = slog.New(slog.NewTextHandler(&logs, nil))
	ts := httptest.NewServer(New(stage.cfg, stage.app, "test").Handler)
	t.Cleanup(ts.Close)
	stage.ts = ts
	resp := postJSON(t, stage.ts, http.MethodPost, "/api/v1/credits/promo", map[string]any{"code": "0123456789AB"}, cookie)
	envelope, raw := decodePromoError(t, resp)
	if resp.StatusCode != http.StatusInternalServerError || envelope.Error.Code != "internal" {
		t.Fatalf("store failure status/code = %d/%s", resp.StatusCode, envelope.Error.Code)
	}
	if strings.Contains(raw, "0123456789AB") || strings.Contains(raw, "synthetic") {
		t.Fatalf("store failure leaked details: %s", raw)
	}
	logged := logs.String()
	if strings.Contains(logged, "0123456789AB") {
		t.Fatalf("logs leaked the promo code: %s", logged)
	}
	if !strings.Contains(logged, "/api/v1/credits/promo") || !strings.Contains(logged, "request_id") {
		t.Fatalf("failure log missing route/request id: %s", logged)
	}
}
