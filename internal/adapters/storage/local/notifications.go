package local

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// notificationState is the local development/e2e equivalent of migration 0009. It is
// not a production system of record and stores no recipient address or message content.
type notificationState struct {
	Events          map[string]domain.NotificationEvent             `json:"events"`
	InApp           map[string]domain.InAppNotification             `json:"in_app"`
	Preferences     map[domain.UserID]domain.NotificationPreference `json:"preferences"`
	Outbox          map[string]domain.EmailOutboxItem               `json:"outbox"`
	Suppressions    map[string]domain.EmailSuppression              `json:"suppressions"`
	PendingFeedback map[string]domain.PendingEmailFeedback          `json:"pending_feedback"`
	Watermarks      map[string]ports.SourceWatermark                `json:"watermarks"`
	Dispatch        *localDispatchLease                             `json:"dispatch_lease,omitempty"`
}

type localDispatchLease struct {
	Owner string    `json:"owner"`
	Until time.Time `json:"until"`
}

func emptyNotificationState() *notificationState {
	return &notificationState{
		Events:          map[string]domain.NotificationEvent{},
		InApp:           map[string]domain.InAppNotification{},
		Preferences:     map[domain.UserID]domain.NotificationPreference{},
		Outbox:          map[string]domain.EmailOutboxItem{},
		Suppressions:    map[string]domain.EmailSuppression{},
		PendingFeedback: map[string]domain.PendingEmailFeedback{},
		Watermarks:      map[string]ports.SourceWatermark{},
	}
}

func (s *Store) notificationPath() string { return filepath.Join(s.dir, "notifications", "state.json") }

func (s *Store) loadNotificationState() (*notificationState, error) {
	data, err := os.ReadFile(s.notificationPath())
	if err != nil {
		if os.IsNotExist(err) {
			return emptyNotificationState(), nil
		}
		return nil, fmt.Errorf("local notifications: read state: %w", err)
	}
	state := emptyNotificationState()
	if len(data) > 0 {
		if err := json.Unmarshal(data, state); err != nil {
			return nil, fmt.Errorf("local notifications: decode state: %w", err)
		}
	}
	if state.Events == nil {
		state.Events = map[string]domain.NotificationEvent{}
	}
	if state.InApp == nil {
		state.InApp = map[string]domain.InAppNotification{}
	}
	if state.Preferences == nil {
		state.Preferences = map[domain.UserID]domain.NotificationPreference{}
	}
	if state.Outbox == nil {
		state.Outbox = map[string]domain.EmailOutboxItem{}
	}
	if state.Suppressions == nil {
		state.Suppressions = map[string]domain.EmailSuppression{}
	}
	if state.PendingFeedback == nil {
		state.PendingFeedback = map[string]domain.PendingEmailFeedback{}
	}
	if state.Watermarks == nil {
		state.Watermarks = map[string]ports.SourceWatermark{}
	}
	return state, nil
}

func (s *Store) saveNotificationState(state *notificationState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local notifications: encode state: %w", err)
	}
	return writeAtomic(s.notificationPath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// NotificationStore returns the local notification store (the Store itself).
func (s *Store) NotificationStore() ports.NotificationStore { return s }

// NotificationSource returns the read-only Stage 4 fact source (the Store itself).
func (s *Store) NotificationSource() ports.NotificationSource { return s }

var _ ports.NotificationStore = (*Store)(nil)
var _ ports.NotificationSource = (*Store)(nil)

func (s *Store) EnqueueNotification(ctx context.Context, event domain.NotificationEvent, channels ports.NotificationChannels) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return false, err
	}
	for _, existing := range state.Events {
		if existing.DedupeKey == event.DedupeKey {
			return false, nil
		}
	}
	if event.ID == "" {
		event.ID = domain.NewNotificationEventID()
	}
	state.Events[event.ID] = event
	if channels.InApp {
		item := domain.InAppNotification{
			ID: domain.NewInAppNotificationID(), EventID: event.ID, UserID: event.UserID,
			Kind: event.Kind, Outcome: event.Outcome, SubjectType: event.SubjectType,
			SubjectID: event.SubjectID, CreditExpiresAt: event.CreditExpiresAt, CreatedAt: event.CreatedAt,
		}
		state.InApp[item.ID] = item
	}
	if channels.Email {
		item := domain.EmailOutboxItem{
			ID: domain.NewEmailOutboxID(), EventID: event.ID, UserID: event.UserID,
			Kind: event.Kind, State: domain.EmailPending, NextAttemptAt: event.CreatedAt,
			CreatedAt: event.CreatedAt, UpdatedAt: event.CreatedAt,
		}
		state.Outbox[item.ID] = item
	}
	return true, s.saveNotificationState(state)
}

func (s *Store) GetNotificationPreference(ctx context.Context, userID domain.UserID) (domain.NotificationPreference, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.NotificationPreference{}, false, err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return domain.NotificationPreference{}, false, err
	}
	pref, ok := state.Preferences[userID]
	return pref, ok, nil
}

func (s *Store) SaveNotificationPreference(ctx context.Context, pref domain.NotificationPreference) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	state.Preferences[pref.UserID] = pref
	return s.saveNotificationState(state)
}

func (s *Store) ListInAppNotifications(ctx context.Context, userID domain.UserID, limit int, cursor string) ([]domain.InAppNotification, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return nil, "", err
	}
	items := make([]domain.InAppNotification, 0)
	for _, item := range state.InApp {
		if item.UserID == userID {
			items = append(items, item)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if !items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].CreatedAt.After(items[j].CreatedAt)
		}
		return items[i].ID > items[j].ID
	})
	start := 0
	if cursor != "" {
		found := false
		for i := range items {
			if items[i].ID == cursor {
				start = i + 1
				found = true
				break
			}
		}
		if !found {
			start = len(items)
		}
	}
	if start >= len(items) {
		return []domain.InAppNotification{}, "", nil
	}
	end := start + limit
	next := ""
	if end < len(items) {
		next = items[end-1].ID
	} else {
		end = len(items)
	}
	return append([]domain.InAppNotification(nil), items[start:end]...), next, nil
}

// ListNotificationEventsForUser is the owner-scoped event read used by the data export.
func (s *Store) ListNotificationEventsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.NotificationEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 500
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.NotificationEvent, 0)
	for _, event := range state.Events {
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
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) MarkInAppNotificationRead(ctx context.Context, userID domain.UserID, id string, now time.Time) (domain.InAppNotification, error) {
	if err := ctx.Err(); err != nil {
		return domain.InAppNotification{}, err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return domain.InAppNotification{}, err
	}
	item, ok := state.InApp[id]
	if !ok || item.UserID != userID {
		return domain.InAppNotification{}, ports.ErrNotFound
	}
	if item.ReadAt == nil {
		at := now
		item.ReadAt = &at
		state.InApp[id] = item
		if err := s.saveNotificationState(state); err != nil {
			return domain.InAppNotification{}, err
		}
	}
	return item, nil
}

func (s *Store) ClaimEmailOutbox(ctx context.Context, now, leaseUntil time.Time, owner string, limit, maxAttempts int) ([]domain.EmailOutboxItem, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(state.Outbox))
	for id := range state.Outbox {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	claimed := make([]domain.EmailOutboxItem, 0, limit)
	dirty := false
	for _, id := range ids {
		if len(claimed) >= limit {
			break
		}
		item := state.Outbox[id]
		due := (item.State == domain.EmailPending || item.State == domain.EmailRetry) && !item.NextAttemptAt.After(now)
		expiredLease := item.State == domain.EmailSending && item.LeaseUntil != nil && !item.LeaseUntil.After(now)
		if !due && !expiredLease {
			continue
		}
		if item.Attempts >= maxAttempts {
			item.State = domain.EmailFailed
			item.LastErrorClass = "attempts_exhausted"
			item.LeaseOwner = ""
			item.LeaseUntil = nil
			item.UpdatedAt = now
			state.Outbox[id] = item
			dirty = true
			continue
		}
		item.Attempts++
		item.State = domain.EmailSending
		item.LeaseOwner = owner
		until := leaseUntil
		item.LeaseUntil = &until
		item.UpdatedAt = now
		state.Outbox[id] = item
		claimed = append(claimed, item)
		dirty = true
	}
	if dirty {
		if err := s.saveNotificationState(state); err != nil {
			return nil, err
		}
	}
	return claimed, nil
}

func (s *Store) updateOutbox(ctx context.Context, id, owner string, fn func(*domain.EmailOutboxItem)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	item, ok := state.Outbox[id]
	if !ok {
		return ports.ErrNotFound
	}
	if item.State != domain.EmailSending || (owner != "" && item.LeaseOwner != owner) {
		return ports.ErrConflict
	}
	fn(&item)
	item.LeaseOwner = ""
	item.LeaseUntil = nil
	state.Outbox[id] = item
	return s.saveNotificationState(state)
}

func (s *Store) MarkEmailSent(ctx context.Context, id, owner, providerMessageID, recipientHash string, now time.Time) error {
	return s.updateOutbox(ctx, id, owner, func(item *domain.EmailOutboxItem) {
		item.State = domain.EmailSent
		item.ProviderMessageID = providerMessageID
		item.RecipientHash = recipientHash
		item.LastErrorClass = ""
		item.UpdatedAt = now
		sent := now
		item.SentAt = &sent
	})
}

func (s *Store) MarkEmailRetry(ctx context.Context, id, owner, errorClass string, now, retryAt time.Time) error {
	return s.updateOutbox(ctx, id, owner, func(item *domain.EmailOutboxItem) {
		item.State = domain.EmailRetry
		item.LastErrorClass = errorClass
		item.NextAttemptAt = retryAt
		item.UpdatedAt = now
	})
}

func (s *Store) MarkEmailFailed(ctx context.Context, id, owner, errorClass string, now time.Time) error {
	return s.updateOutbox(ctx, id, owner, func(item *domain.EmailOutboxItem) {
		item.State = domain.EmailFailed
		item.LastErrorClass = errorClass
		item.UpdatedAt = now
	})
}

func (s *Store) MarkEmailSuppressed(ctx context.Context, id, owner, reason string, now time.Time) error {
	return s.updateOutbox(ctx, id, owner, func(item *domain.EmailOutboxItem) {
		item.State = domain.EmailSuppressed
		item.LastErrorClass = reason
		item.UpdatedAt = now
	})
}

func (s *Store) MarkEmailCancelled(ctx context.Context, id, owner string, now time.Time) error {
	return s.updateOutbox(ctx, id, owner, func(item *domain.EmailOutboxItem) {
		item.State = domain.EmailCancelled
		item.UpdatedAt = now
	})
}

func (s *Store) CancelPendingEmailsForUser(ctx context.Context, userID domain.UserID, now time.Time) (int, error) {
	return s.CancelPendingEmailsForUserKinds(ctx, userID, nil, now)
}

func (s *Store) CancelPendingEmailsForUserKinds(ctx context.Context, userID domain.UserID, kinds []domain.NotificationKind, now time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	allowed := map[domain.NotificationKind]bool{}
	for _, k := range kinds {
		allowed[k] = true
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return 0, err
	}
	count := 0
	for id, item := range state.Outbox {
		if item.UserID != userID {
			continue
		}
		if item.State != domain.EmailPending && item.State != domain.EmailRetry {
			continue
		}
		if len(allowed) > 0 && !allowed[item.Kind] {
			continue
		}
		item.State = domain.EmailCancelled
		item.UpdatedAt = now
		state.Outbox[id] = item
		count++
	}
	if count > 0 {
		if err := s.saveNotificationState(state); err != nil {
			return 0, err
		}
	}
	return count, nil
}

func (s *Store) FindEmailByProviderMessageID(ctx context.Context, providerMessageID string) (domain.EmailOutboxItem, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.EmailOutboxItem{}, false, err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return domain.EmailOutboxItem{}, false, err
	}
	for _, item := range state.Outbox {
		if item.ProviderMessageID != "" && item.ProviderMessageID == providerMessageID {
			return item, true, nil
		}
	}
	return domain.EmailOutboxItem{}, false, nil
}

func (s *Store) RecordEmailSuppression(ctx context.Context, suppression domain.EmailSuppression) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	state.Suppressions[suppression.RecipientHash] = suppression
	return s.saveNotificationState(state)
}

func (s *Store) FindEmailSuppression(ctx context.Context, recipientHash string) (domain.EmailSuppression, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.EmailSuppression{}, false, err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return domain.EmailSuppression{}, false, err
	}
	sup, ok := state.Suppressions[recipientHash]
	return sup, ok, nil
}

func (s *Store) SuppressPendingEmailsByHash(ctx context.Context, recipientHash, reason string, now time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return 0, err
	}
	count := 0
	for id, item := range state.Outbox {
		if item.State != domain.EmailPending && item.State != domain.EmailRetry {
			continue
		}
		if item.RecipientHash == "" || item.RecipientHash != recipientHash {
			continue
		}
		item.State = domain.EmailSuppressed
		item.LastErrorClass = "recipient_suppressed"
		item.UpdatedAt = now
		state.Outbox[id] = item
		count++
	}
	if count > 0 {
		if err := s.saveNotificationState(state); err != nil {
			return 0, err
		}
	}
	return count, nil
}

func (s *Store) GetSourceWatermark(ctx context.Context, source string) (ports.SourceWatermark, bool, error) {
	if err := ctx.Err(); err != nil {
		return ports.SourceWatermark{}, false, err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return ports.SourceWatermark{}, false, err
	}
	wm, ok := state.Watermarks[source]
	return wm, ok, nil
}

func (s *Store) InitSourceWatermark(ctx context.Context, source string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	if _, ok := state.Watermarks[source]; ok {
		return nil
	}
	state.Watermarks[source] = ports.SourceWatermark{Source: source, At: at.UTC(), UpdatedAt: at.UTC()}
	return s.saveNotificationState(state)
}

func (s *Store) SetSourceWatermark(ctx context.Context, source string, at time.Time, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	state.Watermarks[source] = ports.SourceWatermark{Source: source, At: at.UTC(), ID: id, UpdatedAt: s.now()}
	return s.saveNotificationState(state)
}

func (s *Store) ClaimNotificationDispatchLease(ctx context.Context, owner string, now, until time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return false, err
	}
	if state.Dispatch != nil && state.Dispatch.Until.After(now) && state.Dispatch.Owner != owner {
		return false, nil
	}
	state.Dispatch = &localDispatchLease{Owner: owner, Until: until}
	return true, s.saveNotificationState(state)
}

func (s *Store) ReleaseNotificationDispatchLease(ctx context.Context, owner string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	if state.Dispatch != nil && state.Dispatch.Owner == owner {
		state.Dispatch = nil
		return s.saveNotificationState(state)
	}
	return nil
}

func (s *Store) EmailOutboxOldest(ctx context.Context) (map[domain.EmailOutboxState]time.Time, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return nil, err
	}
	out := map[domain.EmailOutboxState]time.Time{}
	for _, item := range state.Outbox {
		current, ok := out[item.State]
		if !ok || item.CreatedAt.Before(current) {
			out[item.State] = item.CreatedAt
		}
	}
	return out, nil
}

func (s *Store) EmailOutboxCounts(ctx context.Context) (map[domain.EmailOutboxState]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return nil, err
	}
	out := map[domain.EmailOutboxState]int{}
	for _, item := range state.Outbox {
		out[item.State]++
	}
	return out, nil
}

// --- read-only source facts ------------------------------------------------------

func (s *Store) ListCompletedCallOutcomeFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CallOutcomeFact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.callcardMu.RLock()
	state, err := s.readCallCardLocked()
	s.callcardMu.RUnlock()
	if err != nil {
		return nil, err
	}
	facts := make([]domain.CallOutcomeFact, 0)
	for id, rec := range state.Requests {
		req := rec.Request
		if req.Status != domain.RequestCompleted || req.CompletedAt == nil || req.Outcome == nil {
			continue
		}
		occurred := req.CompletedAt.UTC()
		if occurred.After(until) {
			continue
		}
		if occurred.Before(afterAt) || (occurred.Equal(afterAt) && id <= afterID) {
			continue
		}
		var outcome domain.NotificationOutcome
		switch req.Outcome.Kind {
		case domain.OutcomeBooked:
			outcome = domain.NotifyOutcomeBooked
		case domain.OutcomeCallbackNeeded:
			outcome = domain.NotifyOutcomeCallbackNeeded
		case domain.OutcomeFailed:
			outcome = domain.NotifyOutcomeFailed
		case domain.OutcomeAborted:
			outcome = domain.NotifyOutcomeAborted
		default:
			continue
		}
		facts = append(facts, domain.CallOutcomeFact{
			RequestID: id, UserID: domain.UserID(rec.UserID), CompletedAt: occurred,
			Outcome: outcome, AbortSource: string(req.Outcome.AbortSource),
		})
	}
	sort.Slice(facts, func(i, j int) bool {
		if !facts[i].CompletedAt.Equal(facts[j].CompletedAt) {
			return facts[i].CompletedAt.Before(facts[j].CompletedAt)
		}
		return facts[i].RequestID < facts[j].RequestID
	})
	if limit > 0 && len(facts) > limit {
		facts = facts[:limit]
	}
	return facts, nil
}

func (s *Store) ListCreditExpiryFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.CreditExpiryFact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.RLock()
	state, err := s.loadCreditState()
	s.creditsMu.RUnlock()
	if err != nil {
		return nil, err
	}
	facts := make([]domain.CreditExpiryFact, 0)
	for id, entry := range state.Ledger {
		if entry.Kind != domain.CreditExpire {
			continue
		}
		lot, ok := state.Lots[entry.LotID]
		if !ok {
			continue
		}
		occurred := entry.CreatedAt.UTC()
		if occurred.After(until) {
			continue
		}
		if occurred.Before(afterAt) || (occurred.Equal(afterAt) && string(id) <= afterID) {
			continue
		}
		facts = append(facts, domain.CreditExpiryFact{
			LedgerEntryID: string(id), LotID: string(entry.LotID), UserID: entry.UserID,
			ExpiresAt: lot.ExpiresAt, Credits: entry.Credits, OccurredAt: occurred,
		})
	}
	sort.Slice(facts, func(i, j int) bool {
		if !facts[i].OccurredAt.Equal(facts[j].OccurredAt) {
			return facts[i].OccurredAt.Before(facts[j].OccurredAt)
		}
		return facts[i].LedgerEntryID < facts[j].LedgerEntryID
	})
	if limit > 0 && len(facts) > limit {
		facts = facts[:limit]
	}
	return facts, nil
}

func (s *Store) ListCreditReminderFacts(ctx context.Context, now time.Time, lead time.Duration, limit int) ([]domain.CreditReminderFact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.RLock()
	state, err := s.loadCreditState()
	s.creditsMu.RUnlock()
	if err != nil {
		return nil, err
	}
	entriesByLot := map[domain.CreditLotID][]domain.CreditLedgerEntry{}
	for _, e := range state.Ledger {
		entriesByLot[e.LotID] = append(entriesByLot[e.LotID], e)
	}
	facts := make([]domain.CreditReminderFact, 0)
	for _, lot := range state.Lots {
		if !lot.ExpiresAt.After(now) || lot.ExpiresAt.After(now.Add(lead)) {
			continue
		}
		if lot.PurchaseID != nil {
			if p, ok := state.Purchases[*lot.PurchaseID]; ok &&
				(p.Status == domain.PurchaseRefunded || p.Status == domain.PurchaseChargebackLost) {
				continue
			}
		}
		available := localRawAvailable(entriesByLot[lot.ID])
		if available <= 0 {
			continue
		}
		facts = append(facts, domain.CreditReminderFact{
			LotID: string(lot.ID), UserID: lot.UserID, ExpiresAt: lot.ExpiresAt, Available: available,
		})
	}
	sort.Slice(facts, func(i, j int) bool {
		if !facts[i].ExpiresAt.Equal(facts[j].ExpiresAt) {
			return facts[i].ExpiresAt.Before(facts[j].ExpiresAt)
		}
		return facts[i].LotID < facts[j].LotID
	})
	if limit > 0 && len(facts) > limit {
		facts = facts[:limit]
	}
	return facts, nil
}

func localRawAvailable(entries []domain.CreditLedgerEntry) int {
	available := 0
	for _, e := range entries {
		switch e.Kind {
		case domain.CreditGrant, domain.CreditRelease, domain.CreditAdjustment:
			available += e.Credits
		case domain.CreditReserve, domain.CreditExpire, domain.CreditRefund:
			available -= e.Credits
		}
	}
	if available < 0 {
		return 0
	}
	return available
}

func (s *Store) ListWithdrawalReceivedFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.RLock()
	state, err := s.loadCreditState()
	s.creditsMu.RUnlock()
	if err != nil {
		return nil, err
	}
	facts := make([]domain.WithdrawalNotificationFact, 0)
	for _, req := range state.Withdrawals {
		occurred := req.CreatedAt.UTC()
		if occurred.After(until) || occurred.Before(afterAt) || (occurred.Equal(afterAt) && string(req.ID) <= afterID) {
			continue
		}
		facts = append(facts, domain.WithdrawalNotificationFact{
			RequestID: string(req.ID), UserID: req.UserID, OccurredAt: occurred, Status: req.Status,
		})
	}
	sort.Slice(facts, func(i, j int) bool {
		if !facts[i].OccurredAt.Equal(facts[j].OccurredAt) {
			return facts[i].OccurredAt.Before(facts[j].OccurredAt)
		}
		return facts[i].RequestID < facts[j].RequestID
	})
	if limit > 0 && len(facts) > limit {
		facts = facts[:limit]
	}
	return facts, nil
}

func (s *Store) ListWithdrawalStatusFacts(ctx context.Context, afterAt time.Time, afterID string, until time.Time, limit int) ([]domain.WithdrawalNotificationFact, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.creditsMu.RLock()
	state, err := s.loadCreditState()
	s.creditsMu.RUnlock()
	if err != nil {
		return nil, err
	}
	facts := make([]domain.WithdrawalNotificationFact, 0)
	for _, req := range state.Withdrawals {
		if !req.Status.Terminal() || req.ClosedAt == nil {
			continue
		}
		occurred := req.ClosedAt.UTC()
		if occurred.After(until) || occurred.Before(afterAt) || (occurred.Equal(afterAt) && string(req.ID) <= afterID) {
			continue
		}
		facts = append(facts, domain.WithdrawalNotificationFact{
			RequestID: string(req.ID), UserID: req.UserID, OccurredAt: occurred, Status: req.Status,
		})
	}
	sort.Slice(facts, func(i, j int) bool {
		if !facts[i].OccurredAt.Equal(facts[j].OccurredAt) {
			return facts[i].OccurredAt.Before(facts[j].OccurredAt)
		}
		return facts[i].RequestID < facts[j].RequestID
	})
	if limit > 0 && len(facts) > limit {
		facts = facts[:limit]
	}
	return facts, nil
}

func (s *Store) SyncSourceEnablement(ctx context.Context, marker, source string, enabled bool, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	now = now.UTC()
	markerState, markerOK := state.Watermarks[marker]
	_, sourceOK := state.Watermarks[source]
	changed := false
	if enabled {
		switch {
		case !markerOK && sourceOK:
			// Upgrade/adoption path: an existing source cursor predates enablement
			// markers. Treat it as already enabled and never reset it.
			state.Watermarks[marker] = ports.SourceWatermark{Source: marker, At: now, ID: "enabled", UpdatedAt: now}
			changed = true
		case !markerOK:
			state.Watermarks[source] = ports.SourceWatermark{Source: source, At: now, ID: "", UpdatedAt: now}
			state.Watermarks[marker] = ports.SourceWatermark{Source: marker, At: now, ID: "enabled", UpdatedAt: now}
			changed = true
		case markerState.ID != "enabled":
			// Re-enablement after a disabled period starts a fresh window.
			state.Watermarks[source] = ports.SourceWatermark{Source: source, At: now, ID: "", UpdatedAt: now}
			state.Watermarks[marker] = ports.SourceWatermark{Source: marker, At: now, ID: "enabled", UpdatedAt: now}
			changed = true
		case !sourceOK:
			state.Watermarks[source] = ports.SourceWatermark{Source: source, At: now, ID: "", UpdatedAt: now}
			markerState.UpdatedAt = now
			state.Watermarks[marker] = markerState
			changed = true
		}
	} else if !markerOK {
		// Remember a disabled trigger even without a source row, so a later
		// re-enablement is known to start a fresh window.
		state.Watermarks[marker] = ports.SourceWatermark{Source: marker, At: now, ID: "disabled", UpdatedAt: now}
		changed = true
	} else if markerState.ID == "enabled" {
		markerState.ID = "disabled"
		markerState.UpdatedAt = now
		state.Watermarks[marker] = markerState
		changed = true
	}
	if !changed {
		return nil
	}
	return s.saveNotificationState(state)
}

func (s *Store) SuppressPendingEmailsForUser(ctx context.Context, userID domain.UserID, reason string, now time.Time) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return 0, err
	}
	count := 0
	for id, item := range state.Outbox {
		if item.UserID != userID || (item.State != domain.EmailPending && item.State != domain.EmailRetry) {
			continue
		}
		item.State = domain.EmailSuppressed
		item.LastErrorClass = reason
		item.UpdatedAt = now
		state.Outbox[id] = item
		count++
	}
	if count == 0 {
		return 0, nil
	}
	return count, s.saveNotificationState(state)
}

func (s *Store) RecordPendingEmailFeedback(ctx context.Context, providerMessageID, kind string, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	if _, exists := state.PendingFeedback[providerMessageID]; !exists {
		state.PendingFeedback[providerMessageID] = domain.PendingEmailFeedback{
			ProviderMessageID: providerMessageID, Kind: kind, CreatedAt: now.UTC(),
		}
		return s.saveNotificationState(state)
	}
	return nil
}

func (s *Store) GetPendingEmailFeedback(ctx context.Context, providerMessageID string) (domain.PendingEmailFeedback, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.PendingEmailFeedback{}, false, err
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return domain.PendingEmailFeedback{}, false, err
	}
	item, ok := state.PendingFeedback[providerMessageID]
	return item, ok, nil
}

func (s *Store) ListPendingEmailFeedback(ctx context.Context, afterProviderMessageID string, limit int) ([]domain.PendingEmailFeedback, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	s.notificationMu.RLock()
	defer s.notificationMu.RUnlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.PendingEmailFeedback, 0, len(state.PendingFeedback))
	for id, item := range state.PendingFeedback {
		if id > afterProviderMessageID {
			out = append(out, item)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ProviderMessageID < out[j].ProviderMessageID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) DeletePendingEmailFeedback(ctx context.Context, providerMessageID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return err
	}
	if _, exists := state.PendingFeedback[providerMessageID]; !exists {
		return nil
	}
	delete(state.PendingFeedback, providerMessageID)
	return s.saveNotificationState(state)
}
