package dataprivacy

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// ErrUnavailable means the reviewed policy/service is not configured.
var ErrUnavailable = errors.New("dataprivacy: unavailable")

const retentionLeaseTTL = 2 * time.Minute

// PrivacyAdminAuthorizer is the support allowlist gate (implemented by
// support.Service). Hold management requires an active privacy_admin actor and never
// trusts a self-asserted --actor.
type PrivacyAdminAuthorizer interface {
	AuthorizePrivacyAdmin(ctx context.Context, actorID domain.UserID) error
}

// Service owns the fail-closed retention, hold and account-deletion workflows. Every
// destructive operation is bounded, resumable and idempotent; no period is built in.
type Service struct {
	Store         ports.DataPrivacyStore
	Policy        Policy
	Gate          *ProductionGate
	Notifications ports.NotificationStore
	Calls         ports.AccountDeletionCalls
	Support       ports.SupportStore
	Authorizer    PrivacyAdminAuthorizer
	Now           func() time.Time
	Batch         int
	Log           *slog.Logger

	// Export dependencies (see export.go).
	Auth       ports.AuthStore
	Identity   ports.IdentityStore
	CardStore  ports.CallCardStore
	CallStore  ports.CallStore
	Transcript ports.TranscriptStore
	Credits    CreditExportSource
}

// CreditExportSource is the read-only credit projection used by the export.
type CreditExportSource interface {
	Purchases(ctx context.Context, userID domain.UserID) ([]domain.Purchase, error)
	WithCreditTx(ctx context.Context, userID domain.UserID, fn func(ports.CreditTx) error) error
	Balance(ctx context.Context, userID domain.UserID) (domain.CreditBalance, error)
}

func (s *Service) now() time.Time {
	if s != nil && s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) log() *slog.Logger {
	if s != nil && s.Log != nil {
		return s.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func (s *Service) batch() int {
	if s != nil && s.Batch > 0 {
		return s.Batch
	}
	return 100
}

// gateOpen reports whether the configured production approval still matches the
// loaded policy. A nil gate is the explicit development/test composition; production
// composition always supplies one and refuses startup without it.
func (s *Service) gateOpen() bool {
	if s == nil {
		return false
	}
	if s.Gate == nil {
		return true
	}
	return s.Gate.Valid() && s.Gate.PolicyVersion == s.Policy.Version
}

// ClassPlan is one class in a dry-run plan.
type ClassPlan struct {
	Class      string `json:"class"`
	Candidates int    `json:"candidates"`
	Action     string `json:"action"`
	Held       bool   `json:"held"`
}

// PlanResult is read-only: no mutation, no run row.
type PlanResult struct {
	PolicyVersion string      `json:"policy_version"`
	Classes       []ClassPlan `json:"classes"`
}

// RunResult reports one applied retention pass.
type RunResult struct {
	RunID   string         `json:"run_id"`
	Claimed bool           `json:"claimed"`
	Counts  map[string]int `json:"counts"`
}

// cutoffFor returns the policy clock cut-off for a class. Retained classes return zero.
func (s *Service) cutoffFor(class string, now time.Time) time.Time {
	switch class {
	case domain.DataClassTranscript:
		return now
	case domain.DataClassCallHealth:
		return now.Add(-s.Policy.Retention.CallHealth)
	case domain.DataClassNotifications:
		return now.Add(-s.Policy.Retention.Notifications)
	case domain.DataClassEmailSuppressions:
		return now.Add(-s.Policy.Retention.EmailSuppressions)
	case domain.DataClassLegalAcceptances:
		return now.Add(-s.Policy.Retention.LegalAcceptances)
	case domain.DataClassDataRights:
		return now.Add(-s.Policy.Retention.DataRightsRecords)
	case domain.DataClassIdentitySession:
		return now
	default:
		return time.Time{}
	}
}

// policyDeleteClass is the scheduled retention delete set driven by the reviewed policy.
func policyDeleteClass(class string) bool {
	switch class {
	case domain.DataClassTranscript, domain.DataClassCallHealth, domain.DataClassNotifications,
		domain.DataClassEmailSuppressions, domain.DataClassLegalAcceptances, domain.DataClassDataRights:
		return true
	}
	return false
}

// scheduledDeleteClass adds the operational expiry-based identity/session cleanup.
func scheduledDeleteClass(class string) bool {
	return policyDeleteClass(class) || class == domain.DataClassIdentitySession
}

// accountDeletionDeleteClass is the account-deletion delete set. email_suppressions are
// deliberately retained on account deletion (keyed hashes only; scheduled retention still
// applies their reviewed period); identity/session rows are already revoked by Stage 2.
// Support requests follow the explicit reviewed support_request.retain choice; support
// audit/events are always retained.
func (s *Service) accountDeletionDeleteClass(class string) bool {
	switch class {
	case domain.DataClassTranscript, domain.DataClassCallHealth, domain.DataClassNotifications,
		domain.DataClassLegalAcceptances, domain.DataClassDataRights:
		return true
	case domain.DataClassSupportRequests:
		return !s.Policy.Retention.SupportRequestsRetain
	}
	return false
}

// Plan returns per-class candidate counts without mutating anything.
func (s *Service) Plan(ctx context.Context, userID domain.UserID) (PlanResult, error) {
	if s == nil || s.Store == nil || s.Policy.Version == "" || !s.gateOpen() {
		return PlanResult{}, ErrUnavailable
	}
	now := s.now()
	var holds []domain.RetentionHold
	if userID != "" {
		var err error
		holds, err = s.Store.ListActiveRetentionHoldsForUser(ctx, userID, now)
		if err != nil {
			return PlanResult{}, err
		}
	}
	held := func(class string) bool {
		for _, h := range holds {
			if h.DataClass == class || h.DataClass == domain.DataClassWildcard {
				return true
			}
		}
		return false
	}
	result := PlanResult{PolicyVersion: s.Policy.Version, Classes: make([]ClassPlan, 0, len(domain.DataClasses))}
	for _, class := range domain.DataClasses {
		cp := ClassPlan{Class: class, Action: "retain", Held: held(class)}
		if scheduledDeleteClass(class) {
			cp.Action = "delete"
			count, err := s.Store.CountRetentionCandidates(ctx, class, s.cutoffFor(class, now), now, userID)
			if err != nil {
				return PlanResult{}, err
			}
			cp.Candidates = count
		}
		result.Classes = append(result.Classes, cp)
	}
	return result, nil
}

// RunRetention claims the durable lease, records a run and applies bounded retention
// batches in dependency order. Retained classes and held users are never mutated.
func (s *Service) RunRetention(ctx context.Context, actor, reason string) (RunResult, error) {
	if s == nil || s.Store == nil || s.Policy.Version == "" || !s.gateOpen() {
		return RunResult{}, ErrUnavailable
	}
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return RunResult{}, ports.ErrInvalidInput
	}
	now := s.now()
	runID := domain.NewRetentionRunID()
	owner := "retention-" + runID
	claimed, err := s.Store.ClaimRetentionLease(ctx, owner, now, now.Add(retentionLeaseTTL))
	if err != nil {
		return RunResult{}, err
	}
	if !claimed {
		return RunResult{Claimed: false, Counts: map[string]int{}}, nil
	}
	defer func() { _ = s.Store.ReleaseRetentionLease(ctx, owner) }()
	run := domain.RetentionRun{
		ID: runID, PolicyVersion: s.Policy.Version, StartedAt: now, State: domain.RetentionRunRunning,
		DryRun: false, Actor: strings.TrimSpace(actor), Reason: strings.TrimSpace(reason),
	}
	if err := s.Store.CreateRetentionRun(ctx, run); err != nil {
		return RunResult{}, err
	}
	counts := map[string]int{}
	for _, class := range domain.DataClasses {
		if !scheduledDeleteClass(class) {
			continue
		}
		cutoff := s.cutoffFor(class, now)
		total := 0
		for batch := 0; batch < 10000; batch++ {
			deleted, err := s.Store.DeleteRetentionBatch(ctx, class, cutoff, now, "", s.batch())
			if err != nil {
				_ = s.Store.FinishRetentionRun(ctx, runID, domain.RetentionRunFailed, "class_failed", counts, s.now())
				s.audit(ctx, "retention.run", "", "", "failed", "class_failed", run.Actor, nil)
				return RunResult{RunID: runID, Claimed: true, Counts: counts}, fmt.Errorf("retention %s: %w", class, err)
			}
			total += deleted
			if deleted < s.batch() {
				break
			}
		}
		counts[class] = total
	}
	if err := s.Store.FinishRetentionRun(ctx, runID, domain.RetentionRunCompleted, "", counts, s.now()); err != nil {
		return RunResult{RunID: runID, Claimed: true, Counts: counts}, err
	}
	s.audit(ctx, "retention.run", "", "", "completed", "operator_request", run.Actor, map[string]any{"rows": sumCounts(counts)})
	return RunResult{RunID: runID, Claimed: true, Counts: counts}, nil
}

func sumCounts(counts map[string]int) int {
	n := 0
	for _, v := range counts {
		n += v
	}
	return n
}

// --- holds ---

var safeCodePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,63}$`)

// HoldInput is the operator hold request.
type HoldInput struct {
	UserID     string
	DataClass  string
	ReasonCode string
	TicketRef  string
	Actor      string
	ExpiresAt  *time.Time
}

// AddHold validates and persists a hold. It never deletes data and is audited.
func (s *Service) AddHold(ctx context.Context, in HoldInput) (domain.RetentionHold, error) {
	if s == nil || s.Store == nil {
		return domain.RetentionHold{}, ErrUnavailable
	}
	if s.Authorizer == nil {
		return domain.RetentionHold{}, ErrUnavailable
	}
	if strings.TrimSpace(in.Actor) == "" {
		return domain.RetentionHold{}, ports.ErrInvalidInput
	}
	if err := s.Authorizer.AuthorizePrivacyAdmin(ctx, domain.UserID(strings.TrimSpace(in.Actor))); err != nil {
		return domain.RetentionHold{}, err
	}
	if strings.TrimSpace(in.UserID) == "" || !domain.ValidDataClass(in.DataClass) ||
		!safeCodePattern.MatchString(in.ReasonCode) || strings.TrimSpace(in.TicketRef) == "" {
		return domain.RetentionHold{}, ports.ErrInvalidInput
	}
	// Self-held/self-approved holds are refused: the actor must differ from the target
	// user (the wildcard "*" is not a user).
	if in.UserID == strings.TrimSpace(in.Actor) {
		return domain.RetentionHold{}, ports.ErrInvalidInput
	}
	now := s.now()
	if in.ExpiresAt != nil && !in.ExpiresAt.After(now) {
		return domain.RetentionHold{}, ports.ErrInvalidInput
	}
	hold := domain.RetentionHold{
		ID: domain.NewRetentionHoldID(), UserID: strings.TrimSpace(in.UserID), DataClass: in.DataClass,
		ReasonCode: in.ReasonCode, TicketRef: strings.TrimSpace(in.TicketRef), Actor: strings.TrimSpace(in.Actor),
		PlacedAt: now, ExpiresAt: in.ExpiresAt,
	}
	if err := s.Store.CreateRetentionHold(ctx, hold); err != nil {
		return domain.RetentionHold{}, err
	}
	if err := s.appendAudit(ctx, "retention.hold_add", "retention_hold", hold.ID, "allowed", hold.ReasonCode, hold.Actor, nil); err != nil {
		return domain.RetentionHold{}, err
	}
	return hold, nil
}

// ListHolds lists holds (active by default). It is privacy-admin-only.
func (s *Service) ListHolds(ctx context.Context, actor string, includeReleased bool) ([]domain.RetentionHold, error) {
	if s == nil || s.Store == nil || s.Authorizer == nil {
		return nil, ErrUnavailable
	}
	if strings.TrimSpace(actor) == "" {
		return nil, ports.ErrInvalidInput
	}
	if err := s.Authorizer.AuthorizePrivacyAdmin(ctx, domain.UserID(strings.TrimSpace(actor))); err != nil {
		return nil, err
	}
	return s.Store.ListRetentionHolds(ctx, includeReleased)
}

// ReleaseHold releases a hold and writes an audit row.
func (s *Service) ReleaseHold(ctx context.Context, id, actor, reason string) error {
	if s == nil || s.Store == nil || s.Authorizer == nil {
		return ErrUnavailable
	}
	if strings.TrimSpace(id) == "" || strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return ports.ErrInvalidInput
	}
	if err := s.Authorizer.AuthorizePrivacyAdmin(ctx, domain.UserID(strings.TrimSpace(actor))); err != nil {
		return err
	}
	holds, err := s.Store.ListRetentionHolds(ctx, true)
	if err != nil {
		return err
	}
	var target *domain.RetentionHold
	for i := range holds {
		if holds[i].ID == strings.TrimSpace(id) {
			target = &holds[i]
			break
		}
	}
	if target == nil {
		return ports.ErrNotFound
	}
	if target.UserID == strings.TrimSpace(actor) {
		return ports.ErrInvalidInput
	}
	if err := s.Store.ReleaseRetentionHold(ctx, id, strings.TrimSpace(actor), s.now()); err != nil {
		return err
	}
	return s.appendAudit(ctx, "retention.hold_release", "retention_hold", id, "allowed", "operator_request", strings.TrimSpace(actor), nil)
}

// DeletionStatus reports the safe state/steps for a user's deletion request.
func (s *Service) DeletionStatus(ctx context.Context, userID domain.UserID) (domain.AccountDeletionRequest, []domain.AccountDeletionStep, error) {
	if s == nil || s.Store == nil {
		return domain.AccountDeletionRequest{}, nil, ErrUnavailable
	}
	req, found, err := s.Store.GetAccountDeletionRequest(ctx, userID)
	if err != nil {
		return domain.AccountDeletionRequest{}, nil, err
	}
	if !found {
		return domain.AccountDeletionRequest{}, nil, ports.ErrNotFound
	}
	steps, err := s.Store.ListDeletionSteps(ctx, userID)
	if err != nil {
		return domain.AccountDeletionRequest{}, nil, err
	}
	return req, steps, nil
}

// --- account deletion job ---

// ProcessDeletions claims eligible Stage 2 deletion requests and advances their data
// deletion. It never calls the identity provider and never cancels a request.
func (s *Service) ProcessDeletions(ctx context.Context, limit int) (int, error) {
	if s == nil || s.Store == nil || s.Policy.Version == "" || !s.gateOpen() {
		return 0, ErrUnavailable
	}
	if limit <= 0 {
		limit = s.batch()
	}
	now := s.now()
	requests, err := s.Store.ListDeletionRequestsAwaitingData(ctx, now, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	var firstErr error
	for _, req := range requests {
		owner := "deletion-" + string(req.UserID)
		claimed, err := s.Store.ClaimDeletionRequest(ctx, req.UserID, owner, now, now.Add(retentionLeaseTTL))
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if !claimed {
			continue
		}
		processed++
		if err := s.processDeletion(ctx, req.UserID, now); err != nil {
			if firstErr == nil {
				firstErr = err
			}
			_ = s.Store.UpdateDeletionState(ctx, req.UserID, domain.DeletionDataBlocked, "processing_failed", s.Policy.Version, now)
		}
	}
	return processed, firstErr
}

func (s *Service) processDeletion(ctx context.Context, userID domain.UserID, now time.Time) error {
	// Cancel active calls through the existing owner-cancel semantics and wait for no
	// active attempt. No data is deleted under a live call.
	if s.Calls != nil {
		if _, err := s.Calls.CancelForDeletion(ctx, userID); err != nil {
			_ = s.Store.UpdateDeletionState(ctx, userID, domain.DeletionDataBlocked, "call_cancel_failed", s.Policy.Version, now)
			return err
		}
		active, err := s.Calls.ActiveAttempts(ctx, userID)
		if err != nil {
			_ = s.Store.UpdateDeletionState(ctx, userID, domain.DeletionDataBlocked, "call_check_failed", s.Policy.Version, now)
			return err
		}
		if active > 0 {
			_ = s.Store.UpdateDeletionState(ctx, userID, domain.DeletionDataBlocked, "active_calls", s.Policy.Version, now)
			return nil
		}
	}
	holds, err := s.Store.ListActiveRetentionHoldsForUser(ctx, userID, now)
	if err != nil {
		return err
	}
	held := func(class string) bool {
		for _, h := range holds {
			if h.DataClass == class || h.DataClass == domain.DataClassWildcard {
				return true
			}
		}
		return false
	}
	blocked := false
	lastError := ""
	transcriptBlocked := false
	for _, class := range domain.DataClasses {
		// Retained classes never block completion and are only proof-counted. Email
		// suppressions are retained on account deletion (keyed hashes only); identity/
		// session rows are already revoked by Stage 2. No hold blocks retained classes.
		if !s.accountDeletionDeleteClass(class) {
			retained := 0
			switch class {
			case domain.DataClassSupportRequests, domain.DataClassFinancial, domain.DataClassIdentitySession:
				if n, err := s.Store.CountUserClass(ctx, userID, class); err == nil {
					retained = n
				}
			case domain.DataClassSupportAudit:
				if s.Support != nil {
					if events, err := s.Support.ListOperatorAuditForUser(ctx, userID, 100000); err == nil {
						retained = len(events)
					}
					if events, err := s.Support.ListSupportRequestEventsForUser(ctx, userID, 100000); err == nil {
						retained += len(events)
					}
				}
			}
			_ = s.Store.SaveDeletionStep(ctx, domain.AccountDeletionStep{
				UserID: userID, DataClass: class, State: domain.DeletionStepRetained,
				RowsRetained: retained, UpdatedAt: now,
			})
			continue
		}
		if held(class) {
			_ = s.Store.SaveDeletionStep(ctx, domain.AccountDeletionStep{
				UserID: userID, DataClass: class, State: domain.DeletionStepBlocked,
				ErrorClass: "legal_hold", UpdatedAt: now,
			})
			blocked = true
			if lastError == "" {
				lastError = "legal_hold"
			}
			if class == domain.DataClassTranscript {
				transcriptBlocked = true
			}
			continue
		}
		if class == domain.DataClassCallHealth && transcriptBlocked {
			_ = s.Store.SaveDeletionStep(ctx, domain.AccountDeletionStep{
				UserID: userID, DataClass: class, State: domain.DeletionStepBlocked,
				ErrorClass: "dependency_transcript", UpdatedAt: now,
			})
			blocked = true
			if lastError == "" {
				lastError = "dependency_transcript"
			}
			continue
		}
		if class == domain.DataClassLegalAcceptances && s.Policy.Retention.LegalAcceptancesOnDeletion == "retain" {
			retained := 0
			if n, err := s.Store.CountUserClass(ctx, userID, class); err == nil {
				retained = n
			}
			_ = s.Store.SaveDeletionStep(ctx, domain.AccountDeletionStep{
				UserID: userID, DataClass: class, State: domain.DeletionStepRetained,
				RowsRetained: retained, UpdatedAt: now,
			})
			continue
		}
		if class == domain.DataClassNotifications && s.Notifications != nil {
			if _, err := s.Notifications.CancelPendingEmailsForUser(ctx, userID, now); err != nil {
				_ = s.Store.SaveDeletionStep(ctx, domain.AccountDeletionStep{
					UserID: userID, DataClass: class, State: domain.DeletionStepFailed,
					ErrorClass: "email_cancel_failed", UpdatedAt: now,
				})
				blocked = true
				if lastError == "" {
					lastError = "email_cancel_failed"
				}
				continue
			}
		}
		deleted, err := s.Store.DeleteUserClass(ctx, userID, class)
		if err != nil {
			_ = s.Store.SaveDeletionStep(ctx, domain.AccountDeletionStep{
				UserID: userID, DataClass: class, State: domain.DeletionStepFailed,
				ErrorClass: "class_delete_failed", UpdatedAt: now,
			})
			blocked = true
			if lastError == "" {
				lastError = "class_delete_failed"
			}
			continue
		}
		_ = s.Store.SaveDeletionStep(ctx, domain.AccountDeletionStep{
			UserID: userID, DataClass: class, State: domain.DeletionStepDone,
			RowsDeleted: deleted, UpdatedAt: now,
		})
	}
	if blocked {
		_ = s.Store.UpdateDeletionState(ctx, userID, domain.DeletionDataBlocked, lastError, s.Policy.Version, now)
		return nil
	}
	if err := s.Store.CompleteDeletionData(ctx, userID, s.Policy.Version, now); err != nil {
		return err
	}
	s.audit(ctx, "account.deletion_data", "user", string(userID), "completed", "policy_applied", "system", nil)
	return nil
}

func (s *Service) audit(ctx context.Context, action, subjectType, subjectID, outcome, reasonCode, actor string, metadata map[string]any) {
	if err := s.appendAudit(ctx, action, subjectType, subjectID, outcome, reasonCode, actor, metadata); err != nil {
		s.log().Warn("dataprivacy: audit append failed", "action", action)
	}
}

func (s *Service) appendAudit(ctx context.Context, action, subjectType, subjectID, outcome, reasonCode, actor string, metadata map[string]any) error {
	if s == nil || s.Support == nil {
		return nil
	}
	event := domain.OperatorAuditEvent{
		ID: domain.NewOperatorAuditID(), OccurredAt: s.now(), ActorKind: "operator",
		ActorUserID: domain.UserID(actor), Action: action, SubjectType: subjectType, SubjectID: subjectID,
		Outcome: outcome, ReasonCode: reasonCode, Metadata: safeAuditMetadata(metadata),
	}
	return s.Support.AppendOperatorAudit(ctx, event)
}

// safeAuditMetadata keeps the append-only audit content-free: fixed count keys only.
func safeAuditMetadata(in map[string]any) map[string]any {
	if len(in) == 0 {
		return nil
	}
	out := map[string]any{}
	for _, key := range []string{"rows", "rows_deleted", "rows_retained"} {
		if v, ok := in[key]; ok {
			switch t := v.(type) {
			case int:
				out[key] = t
			case int64:
				out[key] = t
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

var _ = errors.Is
