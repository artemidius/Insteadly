package support_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

type fakeSupportStore struct {
	operators map[domain.UserID]domain.SupportOperator
	grants    map[string]domain.SupportGrant
	requests  map[string]domain.SupportRequest
	events    []domain.SupportRequestEvent
	audit     []domain.OperatorAuditEvent
	owners    map[string]domain.UserID
	failAudit bool
}

func newFakeSupportStore() *fakeSupportStore {
	return &fakeSupportStore{
		operators: map[domain.UserID]domain.SupportOperator{},
		grants:    map[string]domain.SupportGrant{},
		requests:  map[string]domain.SupportRequest{},
		owners:    map[string]domain.UserID{},
	}
}

func (f *fakeSupportStore) GetSupportOperator(_ context.Context, userID domain.UserID) (domain.SupportOperator, error) {
	op, ok := f.operators[userID]
	if !ok {
		return domain.SupportOperator{}, ports.ErrNotFound
	}
	return op, nil
}
func (f *fakeSupportStore) UpsertSupportOperator(_ context.Context, op domain.SupportOperator) error {
	f.operators[op.UserID] = op
	return nil
}
func (f *fakeSupportStore) ListSupportOperators(context.Context) ([]domain.SupportOperator, error) {
	out := make([]domain.SupportOperator, 0, len(f.operators))
	for _, op := range f.operators {
		out = append(out, op)
	}
	return out, nil
}
func (f *fakeSupportStore) CreateSupportGrant(_ context.Context, grant domain.SupportGrant) error {
	f.grants[grant.ID] = grant
	return nil
}
func (f *fakeSupportStore) GetSupportGrant(_ context.Context, id string) (domain.SupportGrant, error) {
	g, ok := f.grants[id]
	if !ok {
		return domain.SupportGrant{}, ports.ErrNotFound
	}
	return g, nil
}
func (f *fakeSupportStore) RevokeSupportGrant(_ context.Context, id, by string, at time.Time) error {
	g, ok := f.grants[id]
	if !ok {
		return ports.ErrNotFound
	}
	g.RevokedAt = &at
	g.RevokedBy = by
	f.grants[id] = g
	return nil
}
func (f *fakeSupportStore) ListSupportGrantsForOperator(_ context.Context, operatorID domain.UserID) ([]domain.SupportGrant, error) {
	out := []domain.SupportGrant{}
	for _, g := range f.grants {
		if g.OperatorUserID == operatorID {
			out = append(out, g)
		}
	}
	return out, nil
}
func (f *fakeSupportStore) ListSupportGrants(context.Context) ([]domain.SupportGrant, error) {
	out := make([]domain.SupportGrant, 0, len(f.grants))
	for _, g := range f.grants {
		out = append(out, g)
	}
	return out, nil
}
func (f *fakeSupportStore) FindActiveSupportGrant(_ context.Context, operatorID domain.UserID, subjectType, subjectID string, scopes []string, now time.Time) (domain.SupportGrant, bool, error) {
	for _, g := range f.grants {
		if g.OperatorUserID != operatorID || g.SubjectType != subjectType || g.SubjectID != subjectID {
			continue
		}
		if g.RevokedAt != nil || !g.ExpiresAt.After(now) {
			continue
		}
		for _, scope := range scopes {
			if g.Scope == scope {
				return g, true, nil
			}
		}
	}
	return domain.SupportGrant{}, false, nil
}
func (f *fakeSupportStore) ResolveSupportSubjectOwner(_ context.Context, subjectType, subjectID string) (domain.UserID, error) {
	owner, ok := f.owners[subjectType+":"+subjectID]
	if !ok {
		return "", ports.ErrNotFound
	}
	return owner, nil
}
func (f *fakeSupportStore) CreateSupportRequestWithAudit(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) (domain.SupportRequest, bool, error) {
	if f.failAudit {
		return domain.SupportRequest{}, false, errors.New("audit storage unavailable")
	}
	saved, duplicate, err := f.CreateSupportRequest(ctx, request, event)
	if err != nil {
		return domain.SupportRequest{}, false, err
	}
	audit.SubjectID = saved.ID
	f.audit = append(f.audit, audit)
	return saved, duplicate, nil
}

func (f *fakeSupportStore) ListSupportRequestEventsForUser(_ context.Context, userID domain.UserID, limit int) ([]domain.SupportRequestEvent, error) {
	out := make([]domain.SupportRequestEvent, 0)
	for _, event := range f.events {
		if event.UserID == userID {
			out = append(out, event)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (f *fakeSupportStore) TransitionSupportRequestWithAudit(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) error {
	if f.failAudit {
		return errors.New("audit storage unavailable")
	}
	if err := f.TransitionSupportRequest(ctx, id, fromStatuses, toStatus, reasonCode, actor, at, closedAt, event); err != nil {
		return err
	}
	audit.SubjectID = id
	f.audit = append(f.audit, audit)
	return nil
}

func (f *fakeSupportStore) CreateSupportRequest(_ context.Context, request domain.SupportRequest, event domain.SupportRequestEvent) (domain.SupportRequest, bool, error) {
	for _, existing := range f.requests {
		if existing.UserID == request.UserID && existing.IdempotencyKey == request.IdempotencyKey {
			return existing, true, nil
		}
	}
	f.requests[request.ID] = request
	f.events = append(f.events, event)
	return request, false, nil
}

func (f *fakeSupportStore) ListSupportRequestsForUser(_ context.Context, userID domain.UserID, limit int) ([]domain.SupportRequest, error) {
	out := make([]domain.SupportRequest, 0)
	for _, request := range f.requests {
		if request.UserID == userID {
			out = append(out, request)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID > out[j].ID
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func fakeRequestMetadata(request domain.SupportRequest) domain.SupportRequestMetadata {
	return domain.SupportRequestMetadata{
		ID: request.ID, UserID: request.UserID, ReceiptReference: request.ReceiptReference,
		Category: request.Category, Status: request.Status, Source: request.Source,
		HasMessage: request.Message != "", CreatedAt: request.CreatedAt,
		UpdatedAt: request.UpdatedAt, ClosedAt: request.ClosedAt,
		LastReasonCode: request.LastReasonCode,
	}
}

func (f *fakeSupportStore) ListSupportRequestMetadata(_ context.Context, limit int, cursor string) ([]domain.SupportRequestMetadata, string, error) {
	requests := make([]domain.SupportRequest, 0, len(f.requests))
	for _, request := range f.requests {
		requests = append(requests, request)
	}
	sort.Slice(requests, func(i, j int) bool {
		if !requests[i].CreatedAt.Equal(requests[j].CreatedAt) {
			return requests[i].CreatedAt.After(requests[j].CreatedAt)
		}
		return requests[i].ID > requests[j].ID
	})
	start := 0
	if cursor != "" {
		i := strings.Index(cursor, ":")
		if i <= 0 {
			return nil, "", ports.ErrInvalidInput
		}
		nanos, err := strconv.ParseInt(cursor[:i], 10, 64)
		if err != nil {
			return nil, "", ports.ErrInvalidInput
		}
		cursorTime, cursorID := time.Unix(0, nanos).UTC(), cursor[i+1:]
		for idx, request := range requests {
			if request.CreatedAt.Before(cursorTime) || (request.CreatedAt.Equal(cursorTime) && request.ID < cursorID) {
				start = idx
				break
			}
			start = idx + 1
		}
	}
	if start >= len(requests) {
		return []domain.SupportRequestMetadata{}, "", nil
	}
	end := start + limit
	next := ""
	if end < len(requests) {
		last := requests[end-1]
		next = fmt.Sprintf("%d:%s", last.CreatedAt.UnixNano(), last.ID)
	} else {
		end = len(requests)
	}
	out := make([]domain.SupportRequestMetadata, 0, end-start)
	for _, request := range requests[start:end] {
		out = append(out, fakeRequestMetadata(request))
	}
	return out, next, nil
}

func (f *fakeSupportStore) GetSupportRequestMetadata(_ context.Context, id string) (domain.SupportRequestMetadata, error) {
	request, ok := f.requests[id]
	if !ok {
		return domain.SupportRequestMetadata{}, ports.ErrNotFound
	}
	return fakeRequestMetadata(request), nil
}

func (f *fakeSupportStore) GetSupportRequestMessage(_ context.Context, id string) (string, error) {
	request, ok := f.requests[id]
	if !ok {
		return "", ports.ErrNotFound
	}
	return request.Message, nil
}

func (f *fakeSupportStore) TransitionSupportRequest(_ context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent) error {
	request, ok := f.requests[id]
	if !ok {
		return ports.ErrNotFound
	}
	allowed := false
	for _, from := range fromStatuses {
		if request.Status == from {
			allowed = true
			break
		}
	}
	if !allowed {
		return ports.ErrConflict
	}
	request.Status = toStatus
	request.UpdatedAt = at
	request.ClosedAt = closedAt
	request.LastActor = actor
	request.LastReasonCode = reasonCode
	f.requests[id] = request
	f.events = append(f.events, event)
	return nil
}

func (f *fakeSupportStore) AppendOperatorAudit(_ context.Context, event domain.OperatorAuditEvent) error {
	if f.failAudit {
		return errors.New("audit storage unavailable")
	}
	f.audit = append(f.audit, event)
	return nil
}
func (f *fakeSupportStore) ListOperatorAudit(_ context.Context, limit int, _ string) ([]domain.OperatorAuditEvent, string, error) {
	if len(f.audit) <= limit {
		return append([]domain.OperatorAuditEvent(nil), f.audit...), "", nil
	}
	return append([]domain.OperatorAuditEvent(nil), f.audit[:limit]...), "next", nil
}

func (f *fakeSupportStore) ListOperatorAuditForUser(_ context.Context, userID domain.UserID, limit int) ([]domain.OperatorAuditEvent, error) {
	out := make([]domain.OperatorAuditEvent, 0)
	for _, event := range f.audit {
		if event.SubjectType == "" || event.SubjectID == "" {
			continue
		}
		if f.owners[event.SubjectType+":"+event.SubjectID] != userID {
			continue
		}
		out = append(out, event)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

type fakeUsers struct {
	ports.AuthStore
	users map[domain.UserID]domain.User
}

func (f *fakeUsers) GetUser(_ context.Context, id domain.UserID) (domain.User, error) {
	user, ok := f.users[id]
	if !ok {
		return domain.User{}, ports.ErrNotFound
	}
	return user, nil
}

type fakeCalls struct {
	ports.CallStore
	request  domain.CallRequest
	attempts []domain.CallAttempt
}

func (f *fakeCalls) GetCallRequest(_ context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	if f.request.ID != id || f.request.UserID != userID {
		return domain.CallRequest{}, ports.ErrNotFound
	}
	return f.request, nil
}
func (f *fakeCalls) ListAttemptsByRequest(_ context.Context, userID domain.UserID, id domain.CallRequestID) ([]domain.CallAttempt, error) {
	if f.request.ID != id || f.request.UserID != userID {
		return nil, ports.ErrNotFound
	}
	return f.attempts, nil
}

type fakeTranscript struct {
	ports.TranscriptStore
	segments []domain.TranscriptSegment
}

func (f *fakeTranscript) ListTranscriptSegments(_ context.Context, userID domain.UserID, requestID domain.CallRequestID, _ time.Time) ([]domain.TranscriptSegment, error) {
	for _, seg := range f.segments {
		if seg.UserID == userID && seg.RequestID == requestID {
			return f.segments, nil
		}
	}
	return []domain.TranscriptSegment{}, nil
}

type fixture struct {
	store *fakeSupportStore
	svc   *support.Service
	now   time.Time
	admin domain.UserID
	agent domain.UserID
	owner domain.UserID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	store := newFakeSupportStore()
	admin, agent, owner, admin2 := domain.UserID("admin-1"), domain.UserID("agent-1"), domain.UserID("owner-1"), domain.UserID("admin-2")
	users := &fakeUsers{users: map[domain.UserID]domain.User{
		admin:  {ID: admin, Email: "admin@example.test", EmailVerified: true, Status: domain.UserActive},
		agent:  {ID: agent, Email: "agent@example.test", EmailVerified: true, Status: domain.UserActive},
		admin2: {ID: admin2, Email: "admin2@example.test", EmailVerified: true, Status: domain.UserActive},
		owner:  {ID: owner, Email: "owner@example.test", EmailVerified: true, Status: domain.UserActive},
	}}
	store.owners[domain.SupportSubjectCallRequest+":request-1"] = owner
	req := domain.CallRequest{
		ID: "request-1", UserID: owner, Status: domain.RequestCompleted,
		CardID: "card-1", CallLanguage: "de", Target: domain.CallCardTarget{Mode: domain.TargetAnySuitable, MaxCreditSpend: 1},
		Outcome: &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "SENTINEL_FAIL_DETAIL", Detail: "SENTINEL_HEALTH_DETAIL"},
	}
	attempts := []domain.CallAttempt{{ID: "call-1", Status: domain.AttemptFinished,
		Outcome: &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "SENTINEL_ATTEMPT_DETAIL"}}}
	segments := []domain.TranscriptSegment{{ID: "seg-1", RequestID: "request-1", CallID: "call-1", UserID: owner,
		Seq: 1, Speaker: domain.SpeakerAssistant, OriginalText: "SENTINEL_TRANSCRIPT_TEXT", TranslationState: domain.TranslationReady}}
	h := &fixture{
		store: store, now: now, admin: admin, agent: agent, owner: owner,
	}
	h.svc = &support.Service{
		Store: store, Users: users,
		Calls:       &fakeCalls{request: req, attempts: attempts},
		Transcript:  &fakeTranscript{segments: segments},
		MaxGrantTTL: time.Hour, Now: func() time.Time { return h.now },
	}
	return h
}

func (f *fixture) bootstrapAndStaff(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if err := f.svc.AddOperator(ctx, support.OperatorInput{ActorID: f.admin, TargetID: f.admin, Role: domain.SupportRolePrivacyAdmin, Actor: "admin-1", Reason: "synthetic bootstrap", Bootstrap: true}); err != nil {
		t.Fatalf("bootstrap admin: %v", err)
	}
	if err := f.svc.AddOperator(ctx, support.OperatorInput{ActorID: f.admin, TargetID: f.agent, Role: domain.SupportRoleSupportAgent, Actor: "admin-1", Reason: "synthetic staff add"}); err != nil {
		t.Fatalf("add agent: %v", err)
	}
}

func (f *fixture) grant(t *testing.T, actor, operator domain.UserID, subjectType, subjectID, scope string) domain.SupportGrant {
	t.Helper()
	grant, err := f.svc.CreateGrant(context.Background(), support.GrantInput{
		ActorID: actor, OperatorID: operator, SubjectType: subjectType, SubjectID: subjectID,
		Scope: scope, TicketRef: "ticket-1", Reason: "synthetic grant review", ExpiresAt: f.now.Add(30 * time.Minute),
	})
	if err != nil {
		t.Fatalf("CreateGrant: %v", err)
	}
	return grant
}

func TestSupportAuthorizationAuditAndProjection(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.bootstrapAndStaff(t)
	f.grant(t, f.admin, f.agent, domain.SupportSubjectCallRequest, "request-1", domain.SupportScopeMetadata)

	view, err := f.svc.CallRequestView(ctx, f.agent, "request-1")
	if err != nil {
		t.Fatalf("metadata view: %v", err)
	}
	if view.Status != domain.RequestCompleted || view.Outcome != "failed" || len(view.Attempts) != 1 || view.TranscriptSegments != 1 {
		t.Fatalf("view = %+v", view)
	}
	encoded, _ := json.Marshal(view)
	for _, forbidden := range []string{"SENTINEL", "Synthetic", "patient", "practice", "doctor", "transcript_text", "reason_for_call"} {
		if strings.Contains(string(encoded), forbidden) {
			t.Errorf("support metadata projection contains %q: %s", forbidden, encoded)
		}
	}
	if len(f.store.audit) == 0 {
		t.Fatal("allowed read was not audited")
	}
	last := f.store.audit[len(f.store.audit)-1]
	if last.Outcome != "allowed" || last.Action != "support.call_request.read" || last.ActorUserID != f.agent ||
		last.GrantID == "" || last.ActorRole != domain.SupportRoleSupportAgent {
		t.Fatalf("audit = %+v", last)
	}
	auditJSON, _ := json.Marshal(f.store.audit)
	if strings.Contains(string(auditJSON), "SENTINEL") {
		t.Fatalf("audit contains health content: %s", auditJSON)
	}

	// A metadata-only grant cannot read transcript text.
	if _, err := f.svc.CallRequestTranscript(ctx, f.agent, "request-1"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("metadata-only transcript err = %v, want denied", err)
	}
	if f.store.audit[len(f.store.audit)-1].Outcome != "denied" {
		t.Fatal("denied transcript attempt was not audited")
	}

	// A transcript-scoped grant returns owner-equivalent text and audits the explicit read.
	f.grant(t, f.admin, f.agent, domain.SupportSubjectCallRequest, "request-1", domain.SupportScopeTranscript)
	segments, err := f.svc.CallRequestTranscript(ctx, f.agent, "request-1")
	if err != nil {
		t.Fatalf("transcript view: %v", err)
	}
	if len(segments) != 1 || segments[0].OriginalText != "SENTINEL_TRANSCRIPT_TEXT" {
		t.Fatalf("segments = %+v", segments)
	}
	last = f.store.audit[len(f.store.audit)-1]
	if last.Action != "support.transcript.read" || last.Outcome != "allowed" {
		t.Fatalf("transcript audit = %+v", last)
	}

	// Wrong subject, revoked staff and a privacy admin without a transcript grant are denied.
	if _, err := f.svc.CallRequestView(ctx, f.agent, "request-other"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("wrong-subject err = %v", err)
	}
	admin2 := domain.UserID("admin-2")
	if err := f.svc.AddOperator(ctx, support.OperatorInput{ActorID: f.admin, TargetID: admin2,
		Role: domain.SupportRolePrivacyAdmin, Actor: "admin-1", Reason: "synthetic second admin"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CallRequestTranscript(ctx, admin2, "request-1"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("privacy admin without transcript grant err = %v", err)
	}
	if err := f.svc.RevokeOperator(ctx, f.admin, f.agent, "admin-1", "synthetic revocation"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CallRequestView(ctx, f.agent, "request-1"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("revoked staff err = %v", err)
	}
	// Non-staff authenticated subjects get the same safe denial and a denial audit row.
	if _, err := f.svc.CallRequestView(ctx, domain.UserID("owner-1"), "request-1"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-staff err = %v", err)
	}
	if len(f.store.audit) < 6 {
		t.Fatalf("expected allowed and denied audit rows, got %d", len(f.store.audit))
	}
}

func TestSupportDenialsGrantRulesAndAuditFailureFailClosed(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.bootstrapAndStaff(t)

	// Bootstrap is initial-only: it fails once any operator row exists, and it cannot be
	// used to create a non-admin or to bypass the privacy-admin requirement for revoke.
	admin2 := domain.UserID("admin-2")
	if err := f.svc.AddOperator(ctx, support.OperatorInput{ActorID: f.admin, TargetID: admin2,
		Role: domain.SupportRolePrivacyAdmin, Actor: "owner", Reason: "second bootstrap", Bootstrap: true}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("repeat bootstrap err = %v, want denied", err)
	}
	if err := f.svc.AddOperator(ctx, support.OperatorInput{ActorID: f.agent, TargetID: admin2,
		Role: domain.SupportRoleSupportAgent, Actor: "agent", Reason: "bootstrap agent", Bootstrap: true}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("bootstrap agent err = %v, want denied", err)
	}
	if err := f.svc.RevokeOperator(ctx, f.agent, f.admin, "agent-1", "agent revoke attempt"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-admin revoke err = %v, want denied", err)
	}

	// No self-grant and no TTL above the hard ceiling.
	if _, err := f.svc.CreateGrant(ctx, support.GrantInput{
		ActorID: f.admin, OperatorID: f.admin, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-1", Scope: domain.SupportScopeMetadata, TicketRef: "t", Reason: "r", ExpiresAt: f.now.Add(time.Minute),
	}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("self-grant err = %v", err)
	}
	if _, err := f.svc.CreateGrant(ctx, support.GrantInput{
		ActorID: f.admin, OperatorID: f.agent, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-1", Scope: domain.SupportScopeMetadata, TicketRef: "t", Reason: "r", ExpiresAt: f.now.Add(2 * time.Hour),
	}); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("over-ceiling grant err = %v", err)
	}
	// Non-privacy-admin actors cannot create grants.
	if _, err := f.svc.CreateGrant(ctx, support.GrantInput{
		ActorID: f.agent, OperatorID: f.admin, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-1", Scope: domain.SupportScopeMetadata, TicketRef: "t", Reason: "r", ExpiresAt: f.now.Add(time.Minute),
	}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("agent grant-create err = %v", err)
	}
	// Expired and revoked grants deny.
	grant := f.grant(t, f.admin, f.agent, domain.SupportSubjectCallRequest, "request-1", domain.SupportScopeMetadata)
	f.now = f.now.Add(time.Hour)
	if _, err := f.svc.CallRequestView(ctx, f.agent, "request-1"); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("expired grant err = %v", err)
	}
	f.now = f.grant(t, f.admin, f.agent, domain.SupportSubjectCallRequest, "request-1", domain.SupportScopeMetadata).ExpiresAt.Add(-time.Minute)
	if err := f.svc.RevokeGrant(ctx, f.admin, f.grantsByID(grant.ID).ID, "admin-1", "synthetic revoke"); err != nil && !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("revoke grant: %v", err)
	}
	// Auditing failure fails the read and returns no data.
	f.store.failAudit = true
	if view, err := f.svc.CallRequestView(ctx, f.agent, "request-1"); err == nil {
		t.Fatalf("audit failure returned data: %+v", view)
	}
	if _, err := f.svc.CallRequestTranscript(ctx, f.agent, "request-1"); err == nil {
		t.Fatal("audit failure returned transcript")
	}
	f.store.failAudit = false

	// Only privacy admins can read the audit list; the read itself is audited.
	if _, _, err := f.svc.Audit(ctx, f.agent, 50, ""); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("agent audit list err = %v", err)
	}
	before := len(f.store.audit)
	events, _, err := f.svc.Audit(ctx, f.admin, 50, "")
	if err != nil || len(events) == 0 {
		t.Fatalf("privacy admin audit list = %d, %v", len(events), err)
	}
	if len(f.store.audit) != before+1 {
		t.Fatal("audit list read was not itself audited")
	}
}

func TestSupportBootstrapIsNotAvailableAfterAdminRevocationAndHardCapAlwaysApplies(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if err := f.svc.AddOperator(ctx, support.OperatorInput{ActorID: f.admin, TargetID: f.admin,
		Role: domain.SupportRolePrivacyAdmin, Actor: "owner", Reason: "synthetic bootstrap", Bootstrap: true}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RevokeOperator(ctx, f.admin, f.admin, "admin-1", "synthetic self revoke"); err != nil {
		t.Fatal(err)
	}
	// Even though no active admin remains, an operator row exists so bootstrap is closed.
	if err := f.svc.AddOperator(ctx, support.OperatorInput{ActorID: domain.UserID("owner-1"), TargetID: domain.UserID("admin-2"),
		Role: domain.SupportRolePrivacyAdmin, Actor: "owner", Reason: "late bootstrap", Bootstrap: true}); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("bootstrap after operator rows err = %v, want denied", err)
	}
	// A misconfigured service ceiling above 24h is still capped by the hard ceiling.
	f2 := newFixture(t)
	f2.bootstrapAndStaff(t)
	f2.svc.MaxGrantTTL = 30 * time.Hour
	if _, err := f2.svc.CreateGrant(ctx, support.GrantInput{
		ActorID: f2.admin, OperatorID: f2.agent, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-1", Scope: domain.SupportScopeMetadata, TicketRef: "t", Reason: "r",
		ExpiresAt: f2.now.Add(25 * time.Hour),
	}); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("above hard TTL ceiling err = %v, want invalid input", err)
	}
	if _, err := f2.svc.CreateGrant(ctx, support.GrantInput{
		ActorID: f2.admin, OperatorID: f2.agent, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-1", Scope: domain.SupportScopeMetadata, TicketRef: "t", Reason: "r",
		ExpiresAt: f2.now.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("exactly-at-ceiling grant: %v", err)
	}
	// Disabled/zero configured ceiling fails closed.
	f2.svc.MaxGrantTTL = 0
	if _, err := f2.svc.CreateGrant(ctx, support.GrantInput{
		ActorID: f2.admin, OperatorID: f2.agent, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-1", Scope: domain.SupportScopeMetadata, TicketRef: "t", Reason: "r",
		ExpiresAt: f2.now.Add(time.Minute),
	}); !errors.Is(err, support.ErrUnavailable) {
		t.Fatalf("zero ceiling err = %v, want unavailable", err)
	}
}

func TestSupportAllowlistReadsAndAuditDenialsAreAudited(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	f.bootstrapAndStaff(t)
	before := len(f.store.audit)
	if _, err := f.svc.Me(ctx, f.agent); err != nil {
		t.Fatalf("Me: %v", err)
	}
	if _, err := f.svc.Grants(ctx, f.agent); err != nil {
		t.Fatalf("Grants: %v", err)
	}
	if len(f.store.audit) != before+2 {
		t.Fatalf("allowlist reads audited = %d, want 2", len(f.store.audit)-before)
	}
	for _, want := range []struct{ action, outcome string }{
		{"support.me.read", "allowed"}, {"support.grants.read", "allowed"},
	} {
		found := false
		for _, event := range f.store.audit[before:] {
			if event.Action == want.action && event.Outcome == want.outcome && event.ActorUserID == f.agent {
				found = true
			}
		}
		if !found {
			t.Errorf("missing audit %s/%s", want.action, want.outcome)
		}
	}
	nonStaff := domain.UserID("owner-1")
	if _, err := f.svc.Me(ctx, nonStaff); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-staff Me err = %v", err)
	}
	if _, err := f.svc.Grants(ctx, nonStaff); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-staff Grants err = %v", err)
	}
	if _, _, err := f.svc.Audit(ctx, nonStaff, 50, ""); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("non-staff Audit err = %v", err)
	}
	for _, want := range []string{"support.me.read", "support.grants.read", "support.audit.read"} {
		found := false
		for _, event := range f.store.audit[before+2:] {
			if event.Action == want && event.Outcome == "denied" && event.ActorUserID == nonStaff {
				found = true
			}
		}
		if !found {
			t.Errorf("missing denial audit %s", want)
		}
	}
	// Revoked staff denials are audited with the revoked reason.
	if err := f.svc.RevokeOperator(ctx, f.admin, f.agent, "admin-1", "synthetic revocation"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Me(ctx, f.agent); !errors.Is(err, support.ErrDenied) {
		t.Fatalf("revoked Me err = %v", err)
	}
	last := f.store.audit[len(f.store.audit)-1]
	if last.Action != "support.me.read" || last.ReasonCode != "operator_revoked" {
		t.Fatalf("revoked denial audit = %+v", last)
	}
	// Audit write failure fails the allowlist read closed.
	f.store.failAudit = true
	if me, err := f.svc.Me(ctx, f.agent); err == nil {
		t.Fatalf("audit failure returned Me: %+v", me)
	}
	if grants, err := f.svc.Grants(ctx, f.admin); err == nil {
		t.Fatalf("audit failure returned Grants: %+v", grants)
	}
}

func (f *fixture) grantsByID(id string) domain.SupportGrant {
	if g, ok := f.store.grants[id]; ok {
		return g
	}
	return domain.SupportGrant{ID: id}
}

func TestMetricsEmitSupportAccessAllowedAndDenied(t *testing.T) {
	f := newFixture(t)
	f.bootstrapAndStaff(t)
	registry := metrics.NewRegistry()
	f.svc.Metrics = registry
	ctx := context.Background()
	if _, err := f.svc.Me(ctx, f.agent); err != nil {
		t.Fatalf("Me agent: %v", err)
	}
	if _, err := f.svc.Me(ctx, domain.UserID("not-an-operator")); err == nil {
		t.Fatal("unknown actor Me succeeded")
	}
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		`insteadly_support_access_total{result="allowed"} 1`,
		`insteadly_support_access_total{result="denied"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
	for _, forbidden := range []string{"agent-1", "not-an-operator", "admin-1"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("metrics leaked %q", forbidden)
		}
	}
}
