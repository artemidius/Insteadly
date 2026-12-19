package calls

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/runner"
)

// Start launches the scheduling loop. It is idempotent and a no-op after Close.
func (s *Service) Start(ctx context.Context) {
	if s == nil {
		return
	}
	s.prepare()
	s.schedMu.Lock()
	if s.started || s.closed {
		s.schedMu.Unlock()
		return
	}
	s.started = true
	loopCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	s.loopDone = make(chan struct{})
	s.schedMu.Unlock()
	go s.loop(loopCtx)
}

func (s *Service) loop(ctx context.Context) {
	defer close(s.loopDone)
	ticker := time.NewTicker(s.Config.Tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.RunOnce(ctx); err != nil && ctx.Err() == nil && !s.isClosed() {
				s.Log.Warn("calls: scan failed", "error", err)
			}
		}
	}
}

func (s *Service) isClosed() bool {
	s.schedMu.Lock()
	defer s.schedMu.Unlock()
	return s.closed
}

// Close cancels in-flight attempts with the trusted runner-shutdown cause, stops the
// scan loop and waits for owned workers. The runner's own Close remains the final fence.
func (s *Service) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.schedMu.Lock()
	if s.closed {
		s.schedMu.Unlock()
		return nil
	}
	s.closed = true
	cancel := s.cancel
	s.schedMu.Unlock()
	if s.Registry != nil {
		s.Registry.CancelAll(domain.ErrAbortRunnerShutdown)
	}
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Wait waits for the currently launched workers (tests use it after RunOnce).
func (s *Service) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// RunOnce performs one scan: recovery, kill-switch checks, due-request claiming and
// bounded concurrent scheduling. Tests drive it directly with an injected clock.
func (s *Service) RunOnce(ctx context.Context) error {
	if s == nil || s.isClosed() {
		return nil
	}
	s.prepare()
	if err := ctx.Err(); err != nil {
		return err
	}
	control, err := s.Store.ReadCallControl(ctx)
	if err != nil {
		// Absence/unreadable switch is fail-closed: no new dialing.
		control = domain.CallControl{}
	}
	now := s.now()
	s.signalCancelRequested(ctx)
	if err := s.recover(ctx, now, control); err != nil {
		return err
	}
	if control.CancelActive {
		if s.Registry != nil {
			s.Registry.CancelAll(domain.ErrAbortKillSwitch)
		}
		return nil
	}
	if !control.DialingEnabled {
		return nil
	}
	s.schedMu.Lock()
	free := s.Config.MaxConcurrent - s.inflight
	s.schedMu.Unlock()
	if free <= 0 {
		return nil
	}
	due, err := s.Store.ListDueRequests(ctx, now, free)
	if err != nil {
		return fmt.Errorf("calls: list due requests: %w", err)
	}
	for _, candidate := range due {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.isClosed() {
			return nil
		}
		claimed, err := s.Store.ClaimRequest(ctx, candidate.ID, s.WorkerID, now.Add(s.Config.Lease))
		if errors.Is(err, ports.ErrNotEligible) {
			continue
		}
		if err != nil {
			s.Log.Warn("calls: claim failed", "request_id", candidate.ID)
			continue
		}
		s.schedMu.Lock()
		if s.inflight >= s.Config.MaxConcurrent {
			s.schedMu.Unlock()
			_ = s.Store.ReleaseRequestLease(context.WithoutCancel(ctx), claimed.ID, s.WorkerID)
			return nil
		}
		s.inflight++
		s.wg.Add(1)
		s.schedMu.Unlock()
		go func(req domain.CallRequest) {
			defer func() {
				s.schedMu.Lock()
				s.inflight--
				s.schedMu.Unlock()
				s.wg.Done()
			}()
			defer func() {
				_ = s.Store.ReleaseRequestLease(context.WithoutCancel(ctx), req.ID, s.WorkerID)
			}()
			s.processRequest(ctx, req)
		}(claimed)
	}
	return nil
}

func (s *Service) processRequest(ctx context.Context, req domain.CallRequest) {
	switch req.Status {
	case domain.RequestConfirmed, domain.RequestNeedsCredits:
		s.prepareRequest(ctx, req)
	case domain.RequestScheduled:
		s.runScheduled(ctx, req)
	}
}

func (s *Service) prepareRequest(ctx context.Context, req domain.CallRequest) {
	if s.isClosed() || ctx.Err() != nil {
		return
	}
	now := s.now()
	if req.CancelRequestedAt != nil {
		return
	}
	card, err := s.Cards.GetCallCard(ctx, req.UserID, req.CardID)
	if err != nil {
		s.Log.Warn("calls: request card unavailable", "request_id", req.ID)
		return
	}
	profile, failure, transient := s.dialingGate(ctx, req, card)
	if failure != "" {
		if transient {
			next := now.Add(s.Config.CreditRetry)
			if updated, err := s.Store.DeferRequest(ctx, req.UserID, req.ID, next, failure, now); err == nil {
				s.publish(updated)
			}
			return
		}
		s.completeWithoutAttempt(ctx, req, failure)
		return
	}
	marketTimezone, err := s.marketTimezone(ctx, req.MarketID)
	if err != nil {
		s.completeWithoutAttempt(ctx, req, "market_unavailable")
		return
	}
	// Resolve any-suitable candidates once at scheduling; specific is revalidated.
	candidates, err := s.Store.ListCandidates(ctx, req.UserID, req.ID)
	if err != nil {
		s.Log.Warn("calls: candidates unavailable", "request_id", req.ID)
		return
	}
	if len(candidates) == 0 {
		if req.Target.Mode == domain.TargetAnySuitable {
			practices, rerr := s.Resolver.ResolveCallCandidates(ctx, req.Target, req.MarketID, req.CallLanguage,
				req.ExcludedPracticeIDs, s.Config.MaxCandidates)
			if rerr != nil {
				s.completeWithoutAttempt(ctx, req, "no_candidate")
				return
			}
			candidates, err = s.Store.SaveCandidates(ctx, req.UserID, req.ID, practices)
			if err != nil {
				return
			}
			if len(candidates) == 0 {
				s.completeWithoutAttempt(ctx, req, "no_candidate")
				return
			}
		} else {
			s.completeWithoutAttempt(ctx, req, "no_candidate")
			return
		}
	}
	selected, practice, ok := s.selectCandidate(ctx, req, candidates, profile)
	if !ok {
		s.completeWithoutAttempt(ctx, req, "no_candidate")
		return
	}
	brief := callBrief(card, req, practice, profile, marketTimezone)
	next, ok := now, true
	if !s.Config.IgnoreCallWindows {
		next, ok = NextAllowed(now, practice, brief, s.Config.WindowHorizonDays)
	}
	if !ok {
		s.completeWithoutAttempt(ctx, req, "no_call_window")
		return
	}
	// Max spend is a hard product cap counted from consumed credits, not reservations.
	// Check it before creating another preparing attempt so a spent request completes
	// with a safe terminal reason instead of looping in needs_credits.
	if req.Target.MaxCreditSpend > 0 && s.Credits != nil {
		_, consumed, err := s.Credits.RequestCreditUsage(ctx, req.UserID, req.ID)
		if err != nil {
			return
		}
		if consumed >= req.Target.MaxCreditSpend {
			s.completeWithoutAttempt(ctx, req, "spend_limit")
			return
		}
	}
	if blocked, err := s.limitBlocked(ctx, req, practice.ID, "", now); err != nil {
		s.Log.Warn("calls: limit check failed", "request_id", req.ID)
		return
	} else if blocked != "" {
		nextRetry := now.Add(s.Config.CreditRetry)
		if updated, derr := s.Store.DeferRequest(ctx, req.UserID, req.ID, nextRetry, blocked, now); derr == nil {
			s.publish(updated)
		}
		return
	}
	attempts, err := s.Store.ListAttemptsByRequest(ctx, req.UserID, req.ID)
	if err != nil {
		s.Log.Warn("calls: attempt list failed", "request_id", req.ID)
		return
	}
	nextNumber := 1
	for _, a := range attempts {
		if a.AttemptNumber >= nextNumber {
			nextNumber = a.AttemptNumber + 1
		}
	}
	attempt := domain.CallAttempt{
		ID: domain.NewCallID(), RequestID: req.ID, UserID: req.UserID,
		CandidateID: selected.ID, PracticeID: practice.ID, AttemptNumber: nextNumber,
		Status: domain.AttemptPreparing, DialPractice: practice, ScheduledFor: next,
		LanguagePack: profile.PromptPack, STTLanguage: profile.STTLanguage,
		TTSVoice: profile.TTSVoice, MarketTimezone: marketTimezone,
	}
	attempt, err = s.Store.CreateAttempt(ctx, attempt)
	if err != nil {
		s.Log.Warn("calls: attempt create failed", "request_id", req.ID, "error", err)
		return
	}
	// Reserve before making the attempt runnable. No call may start without this.
	reservation, err := s.Credits.Reserve(ctx, credits.ReserveInput{
		UserID: req.UserID, RequestID: req.ID, CallID: &attempt.ID,
		Actor: "calls", Reason: "scheduled call attempt", IdempotencyKey: "call-reserve:" + string(attempt.ID),
	})
	if err != nil {
		blocked := "reservation_failed"
		if errors.Is(err, ports.ErrInsufficientCredits) {
			blocked = "insufficient_credits"
		} else if errors.Is(err, ports.ErrConflict) {
			blocked = "reservation_conflict"
		}
		nextRetry := now.Add(s.Config.CreditRetry)
		_, _ = s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
			AttemptID: attempt.ID, RequestID: req.ID, UserID: req.UserID,
			CandidateID: selected.ID, CandidateStatus: domain.CandidateSelected,
			RequestStatus: domain.RequestNeedsCredits, NextAttemptAt: &nextRetry,
			BlockedReason: blocked, Now: now,
		})
		if updated, derr := s.Store.GetCallRequest(ctx, req.UserID, req.ID); derr == nil {
			s.publish(updated)
		}
		return
	}
	_ = reservation
	updated, err := s.Store.ScheduleAttempt(ctx, req.UserID, req.ID, attempt.ID, reservation.ID, next, now)
	if err != nil {
		s.Log.Warn("calls: attempt schedule failed", "request_id", req.ID, "attempt_id", attempt.ID, "error", err)
		return
	}
	_ = s.Store.UpdateCandidateStatus(ctx, req.UserID, req.ID, selected.ID, domain.CandidateActive)
	s.publish(updated)
}

func (s *Service) selectCandidate(ctx context.Context, req domain.CallRequest, candidates []domain.CallRequestCandidate, profile Profile) (domain.CallRequestCandidate, domain.Practice, bool) {
	for _, c := range candidates {
		if c.Status == domain.CandidateExhausted || c.Status == domain.CandidateBooked ||
			c.Status == domain.CandidateCallback || c.Status == domain.CandidateSkipped {
			continue
		}
		if c.PracticeSnapshot.MarketID != req.MarketID {
			if req.Target.Mode == domain.TargetAnySuitable {
				_ = s.Store.UpdateCandidateStatus(ctx, req.UserID, req.ID, c.ID, domain.CandidateSkipped)
				continue
			}
			return domain.CallRequestCandidate{}, domain.Practice{}, false
		}
		p, err := s.Resolver.ResolveCallPractice(ctx, req.MarketID, c.PracticeID, req.CallLanguage)
		if err != nil {
			if req.Target.Mode == domain.TargetAnySuitable {
				_ = s.Store.UpdateCandidateStatus(ctx, req.UserID, req.ID, c.ID, domain.CandidateSkipped)
				continue
			}
			return domain.CallRequestCandidate{}, domain.Practice{}, false
		}
		if !practiceSupportsLanguage(p, req.CallLanguage) || profile.CallLanguage == "" {
			if req.Target.Mode == domain.TargetAnySuitable {
				_ = s.Store.UpdateCandidateStatus(ctx, req.UserID, req.ID, c.ID, domain.CandidateSkipped)
				continue
			}
			return domain.CallRequestCandidate{}, domain.Practice{}, false
		}
		return c, p, true
	}
	return domain.CallRequestCandidate{}, domain.Practice{}, false
}

// dialingGate checks the server-side hard gates and the durable switch. A transient
// result means "retry later, never dial"; a non-transient failure is terminal.
func (s *Service) dialingGate(ctx context.Context, req domain.CallRequest, card domain.CallCard) (Profile, string, bool) {
	if s.Restrictions != nil {
		active, found, err := s.Restrictions.FindActiveAccountRestriction(ctx, req.UserID, "calls", s.now())
		if err != nil {
			return Profile{}, "restriction_check_failed", true
		}
		if found && active.Active(s.now()) {
			return Profile{}, "account_restricted", true
		}
	}
	if s.Users == nil || s.Cards == nil || s.Consent == nil || s.Catalogue == nil || s.Resolver == nil {
		return Profile{}, "call_service_unavailable", false
	}
	user, err := s.Users.GetUser(ctx, req.UserID)
	if err != nil || strings.TrimSpace(user.PhoneNumber) == "" ||
		!auth.PhoneVerifiedForCall(user, s.AllowTestPhone) {
		return Profile{}, "phone_verification_required", false
	}
	if !consentCurrent(ctx, s.Consent, req, card.Locale) {
		return Profile{}, "consent_required", false
	}
	profile, ok := s.profile(req.CallLanguage)
	if !ok || strings.TrimSpace(profile.PromptPack) == "" {
		return Profile{}, "call_language_unsupported", false
	}
	snapshot, err := s.Catalogue.Snapshot(ctx)
	if err != nil || snapshot.Validate() != nil {
		return Profile{}, "market_unavailable", false
	}
	var market *domain.Market
	for i := range snapshot.Markets {
		if snapshot.Markets[i].ID == req.MarketID {
			market = &snapshot.Markets[i]
			break
		}
	}
	if market == nil || !market.Enabled || !market.Gates.All() {
		return Profile{}, "market_unavailable", false
	}
	if !stringsContainsFold(market.CallLanguages, req.CallLanguage) {
		return Profile{}, "call_language_unsupported", false
	}
	control, err := s.Store.ReadCallControl(ctx)
	if err != nil || !control.DialingEnabled {
		return Profile{}, "dialing_disabled", true
	}
	if control.CancelActive {
		return Profile{}, "dialing_disabled", true
	}
	return profile, "", false
}

func stringsContainsFold(values []string, want string) bool {
	want = strings.ToLower(strings.TrimSpace(want))
	for _, value := range values {
		if strings.ToLower(strings.TrimSpace(value)) == want {
			return true
		}
	}
	return false
}

func practiceSupportsLanguage(p domain.Practice, callLanguage string) bool {
	if stringsContainsFold(p.SupportedCallLanguages, callLanguage) {
		return true
	}
	return stringsContainsFold(p.Languages, callLanguage)
}

func consentCurrent(ctx context.Context, source ports.CallConsentSource, req domain.CallRequest, locale string) bool {
	docs, err := source.RequiredCallConsentDocuments(ctx, locale)
	if err != nil || len(docs) == 0 {
		return false
	}
	accepted := make(map[string]string, len(req.Consents))
	authorized := false
	for _, c := range req.Consents {
		accepted[c.DocumentID] = c.Version
		if c.DocumentID == domain.AuthorizationConsentDocumentID && strings.TrimSpace(c.Version) != "" {
			authorized = true
		}
	}
	if !authorized {
		return false
	}
	for _, doc := range docs {
		if accepted[doc.ID] != doc.Version {
			return false
		}
	}
	return true
}

// marketTimezone reads the selected market's IANA timezone from the server catalogue.
// It is deliberately separate from the practice's opening-hours timezone.
func (s *Service) marketTimezone(ctx context.Context, marketID string) (string, error) {
	snapshot, err := s.Catalogue.Snapshot(ctx)
	if err != nil || snapshot.Validate() != nil {
		return "", errors.New("calls: market catalogue unavailable")
	}
	for _, market := range snapshot.Markets {
		if market.ID == marketID && strings.TrimSpace(market.Timezone) != "" {
			return market.Timezone, nil
		}
	}
	return "", errors.New("calls: market timezone unavailable")
}

func callBrief(card domain.CallCard, req domain.CallRequest, practice domain.Practice, profile Profile, marketTimezone string) *domain.CallBrief {
	tz := practice.OpeningHours.Timezone
	if tz == "" {
		tz = "Europe/Vienna"
	}
	if marketTimezone == "" {
		marketTimezone = tz
	}
	return &domain.CallBrief{
		CallLanguage: req.CallLanguage, LanguagePack: profile.PromptPack,
		STTLanguage: profile.STTLanguage, TTSVoice: profile.TTSVoice,
		PracticeTimezone: tz, MarketTimezone: marketTimezone,
		PreferredDays:        append([]string(nil), card.Preferences.PreferredDays...),
		PreferredTimeWindows: append([]domain.TimeWindow(nil), card.Preferences.PreferredTimeWindows...),
		Exclusions:           card.Preferences.Exclusions, Notes: card.Preferences.Notes,
		Requester: card.Requester,
	}
}

func (s *Service) completeWithoutAttempt(ctx context.Context, req domain.CallRequest, reason string) {
	outcome := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: reason, Detail: safeFailureDetail(reason)}
	if updated, err := s.Store.CompleteRequest(ctx, req.UserID, req.ID, outcome, s.now()); err == nil {
		s.publish(updated)
	}
}

func safeFailureDetail(reason string) string {
	switch reason {
	case "no_candidate":
		return "no suitable visible practice was available"
	case "no_call_window":
		return "no allowed call window was available"
	case "phone_verification_required":
		return "phone verification is required"
	case "consent_required":
		return "current call consent is required"
	case "call_language_unsupported":
		return "the call language is not supported"
	case "market_unavailable":
		return "the market is unavailable"
	default:
		return "the call request could not be scheduled"
	}
}

// limitBlocked returns a safe transient reason when a configured cap blocks dialing.
func (s *Service) limitBlocked(ctx context.Context, req domain.CallRequest, practiceID domain.PracticeID, excludeAttempt domain.CallID, now time.Time) (string, error) {
	active, err := s.Store.ListActiveAttempts(ctx)
	if err != nil {
		return "", err
	}
	byUser, byUserPractice, byPractice := 0, 0, 0
	for _, a := range active {
		if a.ID == excludeAttempt || a.RequestID == req.ID && excludeAttempt == "" {
			continue
		}
		if a.UserID == req.UserID {
			byUser++
		}
		if a.PracticeID == practiceID {
			byPractice++
			if a.UserID == req.UserID {
				byUserPractice++
			}
		}
	}
	if byUser >= s.Config.MaxActivePerUser || byPractice >= s.Config.MaxActivePerPractice || byUserPractice >= 1 {
		return "active_call_limit", nil
	}
	attempts, err := s.Store.ListAttemptsForLimits(ctx, now.Add(-24*time.Hour))
	if err != nil {
		return "", err
	}
	u, up, p := 0, 0, 0
	for _, a := range attempts {
		if a.ID == excludeAttempt {
			continue
		}
		if a.UserID == req.UserID {
			u++
		}
		if a.PracticeID == practiceID {
			p++
			if a.UserID == req.UserID {
				up++
			}
		}
	}
	if u >= s.Config.MaxAttemptsPerUser24h || p >= s.Config.MaxAttemptsPerPractice24h ||
		up >= s.Config.MaxAttemptsPerUserPractice24h {
		return "contact_limit", nil
	}
	return "", nil
}

func (s *Service) runScheduled(ctx context.Context, req domain.CallRequest) {
	if s.isClosed() || ctx.Err() != nil {
		return
	}
	now := s.now()
	control, err := s.Store.ReadCallControl(ctx)
	if err != nil || !control.DialingEnabled || control.CancelActive {
		return
	}
	req, err = s.Store.GetCallRequest(ctx, req.UserID, req.ID)
	if err != nil || req.Status != domain.RequestScheduled || req.CancelRequestedAt != nil {
		return
	}
	card, err := s.Cards.GetCallCard(ctx, req.UserID, req.CardID)
	if err != nil {
		s.Log.Warn("calls: request card unavailable", "request_id", req.ID)
		return
	}
	profile, failure, transient := s.dialingGate(ctx, req, card)
	if failure != "" {
		if transient {
			if updated, derr := s.Store.DeferRequest(ctx, req.UserID, req.ID, now.Add(s.Config.CreditRetry), failure, now); derr == nil {
				s.publish(updated)
			}
			return
		}
		s.cancelPreDialAttempt(ctx, req, failure)
		return
	}
	attempts, err := s.Store.ListAttemptsByRequest(ctx, req.UserID, req.ID)
	if err != nil {
		return
	}
	var active *domain.CallAttempt
	for i := range attempts {
		a := attempts[i]
		if a.Status == domain.AttemptScheduled && a.CreditReservationID != nil {
			active = &a
			break
		}
	}
	if active == nil {
		return
	}
	practice, err := s.Resolver.ResolveCallPractice(ctx, req.MarketID, active.PracticeID, req.CallLanguage)
	if err != nil || !practiceSupportsLanguage(practice, req.CallLanguage) {
		s.cancelPreDialAttempt(ctx, req, "candidate_unavailable")
		return
	}
	persistedProfile := profile
	if active.LanguagePack != "" {
		persistedProfile = Profile{CallLanguage: req.CallLanguage, PromptPack: active.LanguagePack,
			STTLanguage: active.STTLanguage, TTSVoice: active.TTSVoice}
	}
	marketTimezone := active.MarketTimezone
	if marketTimezone == "" {
		if tz, tzErr := s.marketTimezone(ctx, req.MarketID); tzErr == nil {
			marketTimezone = tz
		}
	}
	brief := callBrief(card, req, practice, persistedProfile, marketTimezone)
	// Recheck the allowed window immediately before dialing; a reservation is held.
	// The demo composition explicitly skips this check so mock calls run any day/time.
	if !s.Config.IgnoreCallWindows && !AllowedNow(now, practice, brief) {
		next, ok := NextAllowed(now, practice, brief, s.Config.WindowHorizonDays)
		if !ok {
			s.cancelPreDialAttempt(ctx, req, "no_call_window")
			return
		}
		if updated, derr := s.Store.DeferRequest(ctx, req.UserID, req.ID, next, "outside_call_window", now); derr == nil {
			s.publish(updated)
		}
		return
	}
	if blocked, err := s.limitBlocked(ctx, req, practice.ID, active.ID, now); err != nil {
		return
	} else if blocked != "" {
		if updated, derr := s.Store.DeferRequest(ctx, req.UserID, req.ID, now.Add(s.Config.CreditRetry), blocked, now); derr == nil {
			s.publish(updated)
		}
		return
	}
	// Register the trusted cancel function before the request becomes calling. The
	// owner-cancel endpoint may then signal this exact run even before the engine reaches
	// dialing; the caller-side cause is still classified by the runner.
	runCtx, cancel := context.WithCancelCause(ctx)
	unregister := s.Registry.Register(active.ID, cancel)
	defer unregister()
	defer cancel(nil)

	// Final race fence: MarkCalling atomically rechecks the scheduled state, cancellation
	// and the committed reservation under the store lock.
	updated, err := s.Store.MarkCalling(ctx, req.UserID, req.ID, now)
	if err != nil {
		return
	}
	s.publish(updated)
	if s.Runner == nil {
		return
	}
	// Recheck the durable cancel flag after MarkCalling and before invoking the engine.
	latest, err := s.Store.GetCallRequest(ctx, req.UserID, req.ID)
	if err != nil {
		return
	}
	if latest.CancelRequestedAt != nil || runCtx.Err() != nil {
		source := domain.AbortConsumer
		if latest.CancelRequestedAt == nil {
			source = domain.AbortSourceFromCause(context.Cause(runCtx))
		}
		s.cancelCallingBeforeRunner(ctx, latest, *active, source)
		return
	}
	if latest.Status != domain.RequestCalling {
		return
	}
	renewDone := make(chan struct{})
	go func() {
		defer close(renewDone)
		s.renewLease(runCtx, req.ID)
	}()
	// One last cancellation fence immediately before the runner. A cancel that lands
	// after this is an in-flight consumer abort and is handled by the registered cause.
	if latest.CancelRequestedAt != nil || runCtx.Err() != nil {
		cancel(domain.ErrAbortConsumer)
		<-renewDone
		source := domain.AbortConsumer
		if latest.CancelRequestedAt == nil {
			source = domain.AbortSourceFromCause(context.Cause(runCtx))
		}
		s.cancelCallingBeforeRunner(ctx, latest, *active, source)
		return
	}
	_, runErr := s.Runner.Run(runCtx, domain.OrderID(active.ID))
	cancel(nil)
	<-renewDone
	// Re-read durable attempt evidence after the engine has persisted its outcome.
	attempt, err := s.Store.GetAttempt(ctx, active.ID)
	if err != nil {
		return
	}
	attempt.RunnerError = runnerOperationalError(runErr)
	if attempt.Status != domain.AttemptFinished {
		// The engine failed to persist a terminal state. If it may have connected, mark it
		// as an abandoned connected attempt and finalize terminally; never auto-retry an
		// uncertain dial. Only a provably not-connected failure may follow retry policy.
		outcome := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "attempt_abandoned", Detail: "the call attempt did not finish cleanly"}
		if attempt.Status == domain.AttemptDialing || attempt.Status == domain.AttemptRinging || attempt.Status == domain.AttemptInCall {
			now := s.now()
			attempt.Status = domain.AttemptFinished
			attempt.Outcome = &outcome
			attempt.FinishedAt = &now
			attempt.RunnerError = true
		}
	}
	if _, err := s.Store.UpdateAttempt(ctx, active.ID, func(a *domain.CallAttempt) error {
		a.RunnerError = attempt.RunnerError
		if attempt.Outcome != nil && a.Outcome == nil {
			out := *attempt.Outcome
			a.Outcome = &out
		}
		if attempt.Status == domain.AttemptFinished && a.Status != domain.AttemptFinished {
			a.Status = domain.AttemptFinished
		}
		return nil
	}); err != nil {
		return
	}
	if err := s.finalizeAttempt(ctx, attempt); err != nil {
		s.Log.Warn("calls: finalization deferred", "request_id", req.ID, "attempt_id", attempt.ID)
	}
}

func runnerOperationalError(err error) bool {
	if err == nil || errors.Is(err, runner.ErrClosed) {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	return true
}

// signalCancelRequested reads the durable owner-cancel flag each tick and signals a
// local active attempt. This covers a cancel operation that raced with worker startup
// or was issued by another process sharing the durable store.
func (s *Service) signalCancelRequested(ctx context.Context) {
	if s.Registry == nil {
		return
	}
	attempts, err := s.Store.ListActiveAttempts(ctx)
	if err != nil {
		return
	}
	for _, attempt := range attempts {
		req, err := s.Store.GetCallRequest(ctx, attempt.UserID, attempt.RequestID)
		if err != nil {
			continue
		}
		if req.CancelRequestedAt != nil {
			s.Registry.Cancel(attempt.ID, domain.ErrAbortConsumer)
		}
	}
}

// cancelCallingBeforeRunner resolves an owner cancel that won after MarkCalling but
// before the engine could start. No call connected, so the reservation is released and
// the request terminates completed/aborted with source consumer.
func (s *Service) cancelCallingBeforeRunner(ctx context.Context, req domain.CallRequest, attempt domain.CallAttempt, source domain.AbortSource) {
	now := s.now()
	if attempt.CreditReservationID != nil && s.Credits != nil {
		_, _ = s.Credits.Release(ctx, credits.ReleaseInput{
			UserID: req.UserID, ReservationID: *attempt.CreditReservationID,
			Actor: "calls", Reason: "owner cancelled before dial",
			IdempotencyKey: "call-release:" + string(attempt.ID),
		})
	}
	outcome := domain.Outcome{Kind: domain.OutcomeAborted, Detail: "the call was aborted", AbortSource: source}
	if updated, err := s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
		AttemptID: attempt.ID, RequestID: req.ID, UserID: req.UserID,
		CandidateID: attempt.CandidateID, CandidateStatus: domain.CandidateExhausted,
		RequestStatus: domain.RequestCompleted, RequestOutcome: &outcome, Now: now,
	}); err == nil {
		s.publish(updated)
	}
}

func (s *Service) renewLease(ctx context.Context, id domain.CallRequestID) {
	interval := s.Config.Lease / 3
	if interval <= 0 {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Store.RenewRequestLease(ctx, id, s.WorkerID, s.now().Add(s.Config.Lease)); err != nil {
				return
			}
		}
	}
}

func (s *Service) cancelPreDialAttempt(ctx context.Context, req domain.CallRequest, reason string) {
	attempts, err := s.Store.ListAttemptsByRequest(ctx, req.UserID, req.ID)
	if err != nil {
		return
	}
	now := s.now()
	failOutcome := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: reason, Detail: safeFailureDetail(reason)}
	for _, attempt := range attempts {
		if attempt.Status != domain.AttemptPreparing && attempt.Status != domain.AttemptScheduled {
			continue
		}
		if attempt.CreditReservationID != nil {
			_, _ = s.Credits.Release(ctx, credits.ReleaseInput{
				UserID: req.UserID, ReservationID: *attempt.CreditReservationID,
				Actor: "calls", Reason: "attempt cancelled before dial (" + reason + ")",
				IdempotencyKey: "call-release:" + string(attempt.ID),
			})
		}
		if updated, err := s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
			AttemptID: attempt.ID, RequestID: req.ID, UserID: req.UserID,
			CandidateID: attempt.CandidateID, CandidateStatus: domain.CandidateExhausted,
			RequestStatus: domain.RequestCompleted, RequestOutcome: &failOutcome, Now: now,
		}); err == nil {
			s.publish(updated)
		}
		return
	}
}

// recover finalizes pending attempts and resolves lease-expired active attempts without
// ever auto-retrying an uncertain connected attempt.
func (s *Service) recover(ctx context.Context, now time.Time, control domain.CallControl) error {
	pending, err := s.Store.ListPendingFinalizationAttempts(ctx)
	if err != nil {
		return err
	}
	for _, attempt := range pending {
		s.recoverAttempt(ctx, attempt, now, control)
	}
	return nil
}

// recoverCancelledAttempt finalizes a durable owner-cancel that survived a crash or a
// worker-state race. It never requeues and never starts another dial.
func (s *Service) recoverCancelledAttempt(ctx context.Context, attempt domain.CallAttempt, now time.Time) {
	outcome := domain.Outcome{Kind: domain.OutcomeAborted, Detail: "the call was aborted", AbortSource: domain.AbortConsumer}
	updated, err := s.Store.UpdateAttempt(ctx, attempt.ID, func(a *domain.CallAttempt) error {
		a.Outcome = &outcome
		if a.Status == domain.AttemptDialing || a.Status == domain.AttemptRinging || a.Status == domain.AttemptInCall {
			a.Status = domain.AttemptFinished
			a.FinishedAt = &now
		}
		return nil
	})
	if err != nil {
		return
	}
	if err := s.finalizeAttempt(ctx, updated); err != nil {
		s.Log.Warn("calls: cancelled-attempt recovery finalization deferred", "request_id", attempt.RequestID, "attempt_id", attempt.ID)
	}
}

func (s *Service) recoverAttempt(ctx context.Context, attempt domain.CallAttempt, now time.Time, control domain.CallControl) {
	req, err := s.Store.GetCallRequest(ctx, attempt.UserID, attempt.RequestID)
	if err != nil {
		return
	}
	if attempt.FinalizationState == "crediting" {
		if err := s.finalizeAttempt(ctx, attempt); err != nil {
			s.Log.Warn("calls: crediting finalization deferred", "request_id", attempt.RequestID, "attempt_id", attempt.ID)
		}
		return
	}
	// A durable owner cancel wins for every non-terminal attempt state. Never requeue or
	// redial; the connected-call credit rule is applied by finalizeAttempt.
	if req.CancelRequestedAt != nil && attempt.Status != domain.AttemptFinished {
		s.recoverCancelledAttempt(ctx, attempt, now)
		return
	}
	switch attempt.Status {
	case domain.AttemptFinished:
		if err := s.finalizeAttempt(ctx, attempt); err != nil {
			s.Log.Warn("calls: finished-attempt finalization deferred", "request_id", attempt.RequestID, "attempt_id", attempt.ID)
		}
		return
	case domain.AttemptCancelled:
		// A pre-dial owner cancel can commit before the service releases its reservation.
		if attempt.CreditReservationID != nil && s.Credits != nil {
			_, _ = s.Credits.Release(ctx, credits.ReleaseInput{
				UserID: attempt.UserID, ReservationID: *attempt.CreditReservationID,
				Actor: "calls", Reason: "pre-dial cancelled attempt release",
				IdempotencyKey: "call-release:" + string(attempt.ID),
			})
		}
		_, _ = s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
			AttemptID: attempt.ID, RequestID: attempt.RequestID, UserID: attempt.UserID,
			Now: now,
		})
		return
	case domain.AttemptPreparing:
		if req.LeaseUntil != nil && req.LeaseUntil.After(now) {
			return
		}
		if attempt.CreditReservationID != nil && s.Credits != nil {
			_, _ = s.Credits.Release(ctx, credits.ReleaseInput{
				UserID: attempt.UserID, ReservationID: *attempt.CreditReservationID,
				Actor: "calls", Reason: "abandoned pre-dial attempt release",
				IdempotencyKey: "call-release:" + string(attempt.ID),
			})
		}
		if req.Status == domain.RequestCancelled {
			_, _ = s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
				AttemptID: attempt.ID, RequestID: attempt.RequestID, UserID: attempt.UserID, Now: now,
			})
			return
		}
		next := now
		if updated, derr := s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
			AttemptID: attempt.ID, RequestID: attempt.RequestID, UserID: attempt.UserID,
			CandidateID: attempt.CandidateID, CandidateStatus: domain.CandidateActive,
			RequestStatus: domain.RequestNeedsCredits, NextAttemptAt: &next,
			BlockedReason: "retry_scheduled", Now: now,
		}); derr == nil {
			s.publish(updated)
		}
		return
	case domain.AttemptScheduled:
		if req.Status == domain.RequestCancelled {
			if attempt.CreditReservationID != nil && s.Credits != nil {
				_, _ = s.Credits.Release(ctx, credits.ReleaseInput{
					UserID: attempt.UserID, ReservationID: *attempt.CreditReservationID,
					Actor: "calls", Reason: "pre-dial cancelled attempt release",
					IdempotencyKey: "call-release:" + string(attempt.ID),
				})
			}
			_, _ = s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
				AttemptID: attempt.ID, RequestID: attempt.RequestID, UserID: attempt.UserID, Now: now,
			})
			return
		}
		// A scheduled attempt waiting for its window (or for the scheduler to claim it)
		// is intentionally durable. Only a request that was already moved to calling but
		// never dialed needs recovery after its worker lease expired.
		if req.Status != domain.RequestCalling {
			return
		}
		if req.LeaseUntil != nil && req.LeaseUntil.After(now) {
			return
		}
		if attempt.CreditReservationID != nil && s.Credits != nil {
			_, _ = s.Credits.Release(ctx, credits.ReleaseInput{
				UserID: attempt.UserID, ReservationID: *attempt.CreditReservationID,
				Actor: "calls", Reason: "pre-dial calling attempt released",
				IdempotencyKey: "call-release:" + string(attempt.ID),
			})
		}
		next := now
		if updated, derr := s.Store.FinalizeAttempt(ctx, domain.AttemptFinalization{
			AttemptID: attempt.ID, RequestID: attempt.RequestID, UserID: attempt.UserID,
			CandidateID: attempt.CandidateID, CandidateStatus: domain.CandidateActive,
			RequestStatus: domain.RequestNeedsCredits, NextAttemptAt: &next,
			BlockedReason: "retry_scheduled", Now: now,
		}); derr == nil {
			s.publish(updated)
		}
		return
	case domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall:
		if req.LeaseUntil != nil && req.LeaseUntil.After(now) {
			return
		}
		var outcome domain.Outcome
		runnerError := false
		switch {
		case control.CancelActive:
			outcome = domain.Outcome{Kind: domain.OutcomeAborted, Detail: "the call was aborted", AbortSource: domain.AbortKillSwitch}
		case req.CancelRequestedAt != nil:
			outcome = domain.Outcome{Kind: domain.OutcomeAborted, Detail: "the call was aborted", AbortSource: domain.AbortConsumer}
		default:
			outcome = domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "attempt_abandoned", Detail: "the attempt was abandoned after lease expiry"}
			runnerError = true
		}
		finished := now
		attempt.Status = domain.AttemptFinished
		attempt.Outcome = &outcome
		attempt.RunnerError = runnerError
		attempt.FinishedAt = &finished
		if _, err := s.Store.UpdateAttempt(ctx, attempt.ID, func(a *domain.CallAttempt) error {
			a.Status = domain.AttemptFinished
			a.Outcome = &outcome
			a.RunnerError = runnerError
			a.FinishedAt = &finished
			return nil
		}); err != nil {
			return
		}
		if err := s.finalizeAttempt(ctx, attempt); err != nil {
			s.Log.Warn("calls: recovery finalization deferred", "request_id", req.ID, "attempt_id", attempt.ID)
		}
	}
}
