// Package httpapi exposes the Insteadly JSON API. Handlers translate HTTP into calls
// on the core ports and map domain errors onto a stable JSON error envelope.
package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/events"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/web"
)

const (
	requestIDHeader = "X-Request-Id"
	sseHeartbeat    = 15 * time.Second
	sseRetryMS      = 3000
)

// API holds the handler dependencies. It is constructed once per process.
type API struct {
	cfg     config.Config
	app     *app.App
	version string
	started time.Time
	log     *slog.Logger

	// hub is the SSE source. Nil is tolerated (snapshot-only stream) so a bare test
	// App does not need an events hub.
	hub events.Subscriber
	// idem is the in-process place-call idempotency cache (prototype scope; C6 makes it
	// durable). TTL comes from api.idempotency_ttl.
	idem *idempotencyCache
	// heartbeat is the SSE comment interval; overridden by tests.
	heartbeat time.Duration
	// catalogue resolves the read-only public pack/market projection.
	catalogue *catalogue.Service
	// now is the injectable clock for effective-dated catalogue windows.
	now func() time.Time
	// limiter is the in-process rate limiter (default off).
	limiter *rateLimiter
	// metrics is the optional in-repo registry (nil unless metrics is enabled).
	metrics *metrics.Registry
}

// New builds the HTTP server, including middleware. The listener address comes from
// cfg.HTTP.Addr; binding happens when the caller runs ListenAndServe.
func New(cfg config.Config, a *app.App, version string) *http.Server {
	api := newAPI(cfg, a, version)
	return &http.Server{
		Addr:              cfg.HTTP.Addr,
		Handler:           api.withMiddleware(api.routes()),
		ReadHeaderTimeout: 5 * time.Second,
	}
}

// routes registers every route on a fresh mux. Tests use it directly so they can wrap
// the handlers with their own middleware/round-tripper.
func (a *API) routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.health)

	// Stage 2 public bootstrap and Firebase exchange. Auth/account responses are no-store.
	mux.HandleFunc("GET /api/v1/public/client-config", noStore(a.clientConfig))
	mux.HandleFunc("POST /api/v1/auth/firebase/exchange", noStore(a.rateLimited("auth", a.firebaseExchange)))

	// C6 auth surface. sessionAuth is a passthrough in auth.mode=off, where the handlers
	// themselves answer 501 so the C5 no-env API is unchanged. Legacy password routes
	// answer 404 in firebase mode and never dereference a password service.
	mux.HandleFunc("POST /api/v1/auth/register", noStore(a.rateLimited("auth", a.register)))
	mux.HandleFunc("POST /api/v1/auth/login", noStore(a.rateLimited("auth", a.login)))
	mux.HandleFunc("POST /api/v1/auth/logout", noStore(a.sessionAuth(a.rateLimited("auth", a.logout))))
	mux.HandleFunc("GET /api/v1/auth/me", noStore(a.sessionAuth(a.rateLimited("general", a.me))))

	// Stage 1 admin account management: Firebase admin session only, no-store/nosniff.
	// The admin role is read from storage on every request; no client role is accepted.
	mux.HandleFunc("GET /api/v1/admin/users", noSniffNoStore(a.requireAdminSession(a.rateLimited("account", a.adminUsers))))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/promote", noSniffNoStore(a.requireAdminSession(a.rateLimited("account", a.adminPromote))))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/demote", noSniffNoStore(a.requireAdminSession(a.rateLimited("account", a.adminDemote))))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/suspend", noSniffNoStore(a.requireAdminSession(a.rateLimited("account", a.adminSuspend))))
	mux.HandleFunc("POST /api/v1/admin/users/{id}/unsuspend", noSniffNoStore(a.requireAdminSession(a.rateLimited("account", a.adminUnsuspend))))
	// Stage 2 admin promo-code creation and listing. No redemption/activation route.
	mux.HandleFunc("GET /api/v1/admin/promotions", noSniffNoStore(a.requireAdminSession(a.rateLimited("account", a.adminPromotions))))
	mux.HandleFunc("POST /api/v1/admin/promotions", noSniffNoStore(a.requireAdminSession(a.rateLimited("account", a.adminCreatePromoCode))))

	// Stage 3A directory routes: authenticated account only (phone not required). Search
	// text is in the POST body, never in the URL or logs; no public directory route exists.
	mux.HandleFunc("POST /api/v1/directory/search", noStore(a.arrangeSurface(a.requireAccountSession(a.rateLimited("general", a.directorySearch)))))
	mux.HandleFunc("GET /api/v1/directory/practices/{id}", noStore(a.arrangeSurface(a.requireAccountSession(a.rateLimited("general", a.directoryPractice)))))

	// Stage 3A call-card/request/assistant routes require a Firebase account session AND
	// the server-verified phone. They fail closed in off/cookie modes via the account
	// middleware and never accept a client phone flag.
	mux.HandleFunc("GET /api/v1/call-cards/requirements", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.callCardRequirements)))))
	mux.HandleFunc("POST /api/v1/call-cards", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.createCallCard)))))
	mux.HandleFunc("GET /api/v1/call-cards", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.listCallCards)))))
	mux.HandleFunc("GET /api/v1/call-cards/{id}", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.getCallCard)))))
	mux.HandleFunc("PUT /api/v1/call-cards/{id}", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.updateCallCard)))))
	mux.HandleFunc("POST /api/v1/call-cards/{id}/confirm", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.confirmCallCard)))))
	mux.HandleFunc("POST /api/v1/intake/assistant/drafts", noStore(a.callSurface(a.requireAccountSession(a.requireVerifiedPhone(a.rateLimited("intake", a.assistantDraft))))))
	mux.HandleFunc("GET /api/v1/call-requests", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.listCallRequests)))))
	mux.HandleFunc("GET /api/v1/call-requests/{id}", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.getCallRequest)))))
	mux.HandleFunc("POST /api/v1/call-requests/{id}/cancel", noStore(a.arrangeSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.cancelCallRequest)))))
	mux.HandleFunc("GET /api/v1/call-requests/{id}/events", noStore(a.callSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.callRequestEvents)))))
	mux.HandleFunc("GET /api/v1/call-requests/{id}/transcript", noStore(a.callSurface(a.accountWithVerifiedPhone(a.rateLimited("transcript", a.getCallRequestTranscript)))))
	mux.HandleFunc("GET /api/v1/call-requests/{id}/transcript/stream", noStore(a.callSurface(a.accountWithVerifiedPhone(a.rateLimited("transcript", a.callRequestTranscriptEvents)))))
	mux.HandleFunc("GET /api/v1/appointments", noStore(a.callSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.listAppointments)))))
	mux.HandleFunc("GET /api/v1/appointments/{id}", noStore(a.callSurface(a.accountWithVerifiedPhone(a.rateLimited("general", a.getAppointment)))))

	// Stage 5A notification centre/preferences: owner account session, safe fields only.
	mux.HandleFunc("GET /api/v1/notifications", noStore(a.requireAccountSession(a.rateLimited("account", a.listNotifications))))
	mux.HandleFunc("POST /api/v1/notifications/{id}/read", noStore(a.requireAccountSession(a.rateLimited("account", a.markNotificationRead))))
	mux.HandleFunc("GET /api/v1/account/notification-preferences", noStore(a.requireAccountSession(a.rateLimited("account", a.getNotificationPreferences))))
	mux.HandleFunc("PUT /api/v1/account/notification-preferences", noStore(a.requireAccountSession(a.rateLimited("account", a.updateNotificationPreferences))))

	// Stage 7E PR2 owner support intake and durable in-account receipts. No attachments
	// and no free-text search; strict JSON, bounded message and the intake rate class.
	mux.HandleFunc("GET /api/v1/support/requests", noSniffNoStore(a.requireAccountSession(a.rateLimited("support_intake", a.supportRequests))))
	mux.HandleFunc("POST /api/v1/support/requests", noSniffNoStore(a.requireAccountSession(a.rateLimited("support_intake", a.supportRequestSubmit))))

	// Stage 5A audited support read path: staff Firebase session + DB allowlist + JIT
	// grant. Read routes are GET; the only staff write is a fixed-code status action.
	// no-store/nosniff, fail closed when support is disabled.
	mux.HandleFunc("GET /api/v1/support/me", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportMe))))
	mux.HandleFunc("GET /api/v1/support/grants", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportGrants))))
	mux.HandleFunc("GET /api/v1/support/call-requests/{id}", noSniffNoStore(a.callSurface(a.requireAccountSession(a.rateLimited("support", a.supportCallRequest)))))
	mux.HandleFunc("GET /api/v1/support/call-requests/{id}/transcript", noSniffNoStore(a.callSurface(a.requireAccountSession(a.rateLimited("support", a.supportCallRequestTranscript)))))
	mux.HandleFunc("GET /api/v1/support/purchases/{id}", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportPurchase))))
	mux.HandleFunc("GET /api/v1/support/credit-lots/{id}", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportCreditLot))))
	mux.HandleFunc("GET /api/v1/support/audit", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportAudit))))

	// Stage 7E PR2 staff support queue: active operator metadata reads and scoped,
	// audited message reads; status actions use fixed safe reason codes.
	mux.HandleFunc("GET /api/v1/support/queue", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportQueue))))
	mux.HandleFunc("GET /api/v1/support/queue/{id}", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportQueueRequest))))
	mux.HandleFunc("GET /api/v1/support/queue/{id}/message", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportQueueMessage))))
	mux.HandleFunc("POST /api/v1/support/queue/{id}/status", noSniffNoStore(a.requireAccountSession(a.rateLimited("support", a.supportQueueStatus))))

	// Stage 3B credit routes: owner account session; checkout also requires verified
	// phone. Pack facts and prices come from the server catalogue; no Stripe IDs leak.
	mux.HandleFunc("GET /api/v1/credits/packs", noStore(a.requireAccountSession(a.rateLimited("general", a.creditsPacks))))
	checkoutHandler := a.requireVerifiedPhone(a.rateLimited("checkout", a.creditsCheckout))
	if a.checkoutOnly() {
		// The temporary checkout-only launch does not require phone verification for a
		// credit purchase; account/session authentication remains mandatory.
		checkoutHandler = a.rateLimited("checkout", a.creditsCheckout)
	}
	mux.HandleFunc("POST /api/v1/credits/checkout", noStore(a.requireAccountSession(checkoutHandler)))
	mux.HandleFunc("GET /api/v1/credits/balance", noStore(a.requireAccountSession(a.rateLimited("general", a.creditsBalance))))
	mux.HandleFunc("POST /api/v1/credits/promo", noSniffNoStore(a.requireAccountSession(a.rateLimited("account", a.creditsRedeemPromo))))
	mux.HandleFunc("GET /api/v1/credits/ledger", noStore(a.requireAccountSession(a.rateLimited("general", a.creditsLedger))))
	mux.HandleFunc("GET /api/v1/credits/purchases", noStore(a.requireAccountSession(a.rateLimited("general", a.creditsPurchases))))
	mux.HandleFunc("GET /api/v1/credits/purchases/{id}", noStore(a.requireAccountSession(a.rateLimited("general", a.creditsPurchase))))
	// Stage 7C PR2 consumer withdrawal routes. They are mounted only when the explicit
	// legal gate is open; otherwise the same paths answer a JSON 404. Submission also
	// requires a fresh Firebase reauthentication and never accepts amounts or Stripe ids.
	if a.app != nil && a.app.Credits != nil && a.app.Credits.WithdrawalsOpen() {
		mux.HandleFunc("GET /api/v1/credits/withdrawal-requests", noStore(a.requireAccountSession(a.rateLimited("account", a.creditsWithdrawalRequests))))
		mux.HandleFunc("POST /api/v1/credits/purchases/{id}/withdrawal-requests", noStore(a.requireAccountSession(a.rateLimited("account", a.creditsWithdrawalSubmit))))
	} else {
		mux.HandleFunc("GET /api/v1/credits/withdrawal-requests", notFound)
		mux.HandleFunc("POST /api/v1/credits/purchases/{id}/withdrawal-requests", notFound)
	}

	// The 6E demo seed route is retired. Keep an explicit JSON 404 so a stale client
	// never receives the SPA fallback or a confusing 405.
	mux.HandleFunc("POST /api/v1/demo/seed", notFound)

	// Stage 2 account routes use their own fail-closed middleware, never sessionAuth.
	mux.HandleFunc("POST /api/v1/account/identity-sync", noStore(a.requireAccountSession(a.rateLimited("account", a.identitySync))))
	// The Stage 6C test-phone endpoint was removed in Stage 7B. Keep an explicit JSON
	// 404 so a stale client never receives the GET-fallback 405.
	mux.HandleFunc("POST /api/v1/account/test-phone-verification", notFound)
	mux.HandleFunc("GET /api/v1/account/consents", noStore(a.requireAccountSession(a.rateLimited("account", a.accountConsents))))
	mux.HandleFunc("POST /api/v1/account/legal-acceptances", noStore(a.requireAccountSession(a.rateLimited("account", a.accountLegalAcceptances))))
	mux.HandleFunc("POST /api/v1/account/deletion-requests", noStore(a.requireAccountSession(a.rateLimited("account", a.accountDeletionRequest))))
	mux.HandleFunc("POST /api/v1/account/exports", noStore(a.requireAccountSession(a.rateLimited("export", a.accountExport))))

	// Order routes are scoped to the session user in cookie mode.
	mux.HandleFunc("GET /api/v1/orders", a.sessionAuth(a.rateLimited("general", a.listOrders)))
	mux.HandleFunc("POST /api/v1/orders", a.sessionAuth(a.rateLimited("general", a.createOrder)))
	mux.HandleFunc("GET /api/v1/orders/{id}", a.sessionAuth(a.rateLimited("general", a.getOrder)))
	mux.HandleFunc("GET /api/v1/orders/{id}/events", a.sessionAuth(a.rateLimited("general", a.orderEvents)))
	mux.HandleFunc("POST /api/v1/orders/{id}/checkout", a.sessionAuth(a.rateLimited("checkout", a.checkout)))
	mux.HandleFunc("GET /api/v1/orders/{id}/checkout/simulate", a.sessionAuth(a.rateLimited("general", a.simulateCheckout)))

	// C5 orchestration surface. Place-call is an eligibility endpoint, never a direct
	// dial: the scheduler picks the order up on its next tick. It stays API-key-gated and
	// is deliberately not the user payment path.
	mux.HandleFunc("POST /api/v1/orders/{id}/call", a.callSurface(a.apiKeyAuth(a.callOrder)))

	// Read-only public catalogue/market projections. No auth, no writes, no CORS.
	mux.HandleFunc("GET /api/v1/public/catalogue", a.publicCatalogue)
	mux.HandleFunc("GET /api/v1/public/markets", a.publicMarkets)

	// Public unsubscribe/preferences pages use an opaque authenticated token; GET never
	// changes state and POST implements RFC 8058 one-click (and the page form).
	mux.HandleFunc("GET /unsubscribe", noStore(a.unsubscribeGET))
	mux.HandleFunc("POST /unsubscribe", noStore(a.unsubscribePOST))

	// Provider webhooks are mounted only when the selected adapter has them. They are
	// not part of the JSON API: Twilio posts form-encoded requests and expects TwiML.
	if a.app != nil && a.app.Webhooks != nil {
		// The provider handler serves POST callbacks and one GET WebSocket route; method
		// patterns keep Go's ServeMux from conflicting with the GET-only SPA fallback.
		mux.Handle("GET /webhooks/telephony/twilio/", a.app.Webhooks)
		mux.Handle("POST /webhooks/telephony/twilio/", a.app.Webhooks)
	}
	if a.paymentsProvider() == "stripe" {
		mux.HandleFunc("POST /webhooks/payments/stripe", a.stripeWebhook)
	}
	// The separate pack webhook exists only in an active pack mode (test or live) with
	// its own signature and mode-specific secret.
	if a.app != nil && a.app.Credits != nil && a.app.Credits.Mode.CheckoutEnabled() && a.app.PackPayments != nil {
		mux.HandleFunc("POST /webhooks/payments/stripe/credits", a.creditsWebhook)
	}
	// Resend bounce/complaint feedback is verified with the separate webhook signing
	// secret; when notifications or the secret are absent the handler answers 404.
	mux.HandleFunc("POST /webhooks/email/resend", a.resendEmailWebhook)
	// An unmounted webhook path is 404, not the SPA and not a confusing 405.
	mux.HandleFunc("GET /webhooks/", notFound)
	mux.HandleFunc("POST /webhooks/", notFound)

	// The authenticated SPA lives under /app/ (Stage 1 entry change), with the legacy
	// /dashboard and /orders checkout return paths. Every app response is noindex.
	appHandler := noIndex(web.Handler())
	mux.Handle("GET /app", appHandler)
	mux.Handle("GET /app/", appHandler)
	mux.Handle("GET /dashboard", appHandler)
	mux.Handle("GET /dashboard/", appHandler)
	mux.Handle("GET /orders", appHandler)
	mux.Handle("GET /orders/", appHandler)
	mux.Handle("GET /assets/", appHandler)

	// Everything else GET reaches the public SSR site. /api/, /webhooks/, /healthz and
	// explicit routes win above; unknown API/webhook paths stay JSON 404 in that handler.
	if a.app != nil && a.app.PublicSite != nil {
		mux.Handle("GET /", a.app.PublicSite.Handler())
	} else {
		mux.Handle("GET /", publicNotFound())
	}
	return mux
}

// checkoutOnly reports the temporary checkout-only launch scope.
func (a *API) checkoutOnly() bool {
	return a.app != nil && a.app.CheckoutOnly
}

// arrangeCalls reports the arrange-calls launch scope.
func (a *API) arrangeCalls() bool {
	return a.app != nil && a.app.ArrangeCalls
}

// callSurface is the Stage 7F server-side shutdown for the engine-adjacent call,
// intake, transcript and appointment surfaces. When either restricted launch scope is
// active the route is replaced by an explicit JSON 404 before any session/phone
// middleware runs, so no handler, row read or create path is reachable. The arrange
// scope mounts its arrangement subset through arrangeSurface instead.
func (a *API) callSurface(handler http.HandlerFunc) http.HandlerFunc {
	if a.checkoutOnly() || a.arrangeCalls() {
		return notFound
	}
	return handler
}

// arrangeSurface blocks a route only in the checkout-only scope. It serves both the
// arrange-calls scope and full mode; none of these routes dials.
func (a *API) arrangeSurface(handler http.HandlerFunc) http.HandlerFunc {
	if a.checkoutOnly() {
		return notFound
	}
	return handler
}

func notFound(w http.ResponseWriter, _ *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
}

// noStore marks auth/account and runtime-config responses non-cacheable.
func noStore(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		handler(w, r)
	}
}

// noIndex marks every SPA response noindex,nofollow, including the app assets.
func noIndex(handler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		handler.ServeHTTP(w, r)
	})
}

// publicNotFound is the fallback for a hand-built test App without a public site. It
// keeps unknown API/webhook paths on the JSON envelope and never serves the SPA at /.
func publicNotFound() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/webhooks/") {
			writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("not found\n"))
	})
}

// httpClassForPath maps a request path to the fixed low-cardinality rate-limit/metrics
// class. It is only a label; authorization is always enforced separately.
func httpClassForPath(path string) string {
	switch {
	case strings.HasPrefix(path, "/api/v1/auth/"):
		return "auth"
	case strings.HasPrefix(path, "/api/v1/account/exports"):
		return "export"
	case strings.HasPrefix(path, "/api/v1/account/") && strings.Contains(path, "deletion"):
		return "account"
	case strings.HasPrefix(path, "/api/v1/intake/"):
		return "intake"
	case strings.HasPrefix(path, "/api/v1/credits/checkout"):
		return "checkout"
	case strings.HasPrefix(path, "/api/v1/credits/promo"):
		return "account"
	case strings.HasPrefix(path, "/api/v1/support/"):
		return "support"
	case strings.HasPrefix(path, "/api/v1/call-requests/") && strings.Contains(path, "/transcript"):
		return "transcript"
	case strings.HasPrefix(path, "/api/v1/account/"):
		return "account"
	default:
		return "general"
	}
}

func statusClass(status int) string {
	switch {
	case status >= 500:
		return "5xx"
	case status >= 400:
		return "4xx"
	case status >= 300:
		return "3xx"
	case status >= 200:
		return "2xx"
	default:
		return "1xx"
	}
}

// withMiddleware wraps h with the shared middleware chain. Outermost first: recoverer ->
// requestID -> logger. A panic is still logged with its request id, and the access log
// line records the final status.
func (a *API) withMiddleware(h http.Handler) http.Handler {
	h = a.logRequests(h)
	h = requestID(h)
	h = a.recoverer(h)
	return h
}

// newAPI builds the handler set. New wraps it in middleware and a server; tests use
// it directly to exercise individual middlewares.
func newAPI(cfg config.Config, a *app.App, version string) *API {
	api := &API{
		cfg:       cfg,
		app:       a,
		version:   version,
		started:   time.Now(),
		log:       a.Log,
		idem:      newIdempotencyCache(cfg.API.IdempotencyTTL),
		heartbeat: sseHeartbeat,
		now:       time.Now,
		limiter:   newRateLimiter(cfg.RateLimits),
	}
	if a != nil {
		api.metrics = a.Metrics
	}
	var source ports.CatalogueSource
	if a != nil {
		source = a.Catalogue
	}
	api.catalogue = &catalogue.Service{Source: source}
	if a.Events != nil {
		api.hub = a.Events
	}
	if cfg.API.Key == "" {
		api.log.Warn("place-call auth is disabled: INSTEADLY_API_KEY is not set (development only)")
	}
	return api
}

type healthResponse struct {
	Status        string            `json:"status"`
	Version       string            `json:"version"`
	UptimeSeconds int64             `json:"uptime_seconds"`
	Providers     map[string]string `json:"providers"`
}

// health reports liveness plus non-secret configuration, so ops can see which
// providers the process actually wired.
func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	notifyProvider := a.cfg.Notify.Provider
	if notifyProvider == "" {
		notifyProvider = "off" // zero Config == notifications disabled
	}
	writeJSON(w, http.StatusOK, healthResponse{
		Status:        "ok",
		Version:       a.version,
		UptimeSeconds: int64(time.Since(a.started).Seconds()),
		Providers: map[string]string{
			"telephony": a.cfg.Telephony.Provider,
			"stt":       a.cfg.STT.Provider,
			"tts":       a.cfg.TTS.Provider,
			"dialogue":  a.cfg.Dialogue.Provider,
			"storage":   a.cfg.Storage.Provider,
			"auth":      a.cfg.Auth.Mode,
			"payments":  a.cfg.Payments.Provider,
			"notify":    notifyProvider,
		},
	})
}

// Error envelope shared by every failure: {"error":{"code":...,"message":...}}.
type errorEnvelope struct {
	Error apiError `json:"error"`
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		// Cannot happen for the response types in this package; keep the client
		// contract intact rather than writing a partial body.
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorEnvelope{Error: apiError{Code: code, Message: message}})
}

// writeStoreError maps storage failures onto the API contract. Unexpected errors are
// logged with detail but never leaked to the client.
func (a *API) writeStoreError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
	case errors.Is(err, ports.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", "resource already exists")
	default:
		a.log.Error("request failed",
			"error", err,
			"method", r.Method,
			"path", r.URL.Path,
			"request_id", requestIDFrom(r.Context()),
		)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// --- middleware ---------------------------------------------------------------

type ctxKey int

const requestIDKey ctxKey = iota

func requestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// requestID honors an inbound X-Request-Id or generates one, then exposes it both in
// the response header and in the request context for logging.
func requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get(requestIDHeader)
		if id == "" {
			id = newRequestID()
		}
		w.Header().Set(requestIDHeader, id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

// newRequestID is local on purpose: request IDs are an HTTP concern and must not depend
// on the domain ID format.
func newRequestID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand failure is unrecoverable in practice; a timestamp still lets
		// logs correlate this request.
		return fmt.Sprintf("t%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// logRequests emits one structured access-log line per request.
func (a *API) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		a.log.Info("http request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", requestIDFrom(r.Context()),
		)
		if a.metrics != nil {
			a.metrics.Inc("insteadly_http_requests_total", map[string]string{
				"class": httpClassForPath(r.URL.Path), "status_class": statusClass(rec.status),
			})
		}
	})
}

// recoverer converts a handler panic into a logged 500 with the standard envelope.
func (a *API) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				a.log.Error("panic in handler",
					"panic", fmt.Sprint(v),
					"stack", string(debug.Stack()),
					"method", r.Method,
					"path", r.URL.Path,
					"request_id", requestIDFrom(r.Context()),
				)
				writeError(w, http.StatusInternalServerError, "internal", "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// statusRecorder captures the status code for the access log. Unwrap keeps it
// compatible with http.ResponseController (streaming endpoints arrive in C5).
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if r.wrote {
		return
	}
	r.wrote = true
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.wrote {
		r.WriteHeader(http.StatusOK)
	}
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
