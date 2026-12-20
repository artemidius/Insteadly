package local

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type localDeletionState struct {
	DataState       string                                `json:"data_state"`
	DataAttempts    int                                   `json:"data_attempts"`
	LastErrorClass  string                                `json:"last_error_class,omitempty"`
	PolicyVersion   string                                `json:"policy_version,omitempty"`
	DataCompletedAt *time.Time                            `json:"data_completed_at,omitempty"`
	LeaseOwner      string                                `json:"lease_owner,omitempty"`
	LeaseUntil      *time.Time                            `json:"lease_until,omitempty"`
	Steps           map[string]domain.AccountDeletionStep `json:"steps,omitempty"`
}

type localExport struct {
	Export domain.AccountDataExport `json:"export"`
	UserID domain.UserID            `json:"user_id"`
}

type localRetentionLease struct {
	Owner string    `json:"owner"`
	Until time.Time `json:"until"`
}

type dataPrivacyState struct {
	Holds        map[string]domain.RetentionHold      `json:"holds"`
	Runs         map[string]domain.RetentionRun       `json:"runs"`
	Exports      map[string]localExport               `json:"exports"`
	Restrictions map[string]domain.AccountRestriction `json:"restrictions"`
	Deletions    map[string]localDeletionState        `json:"deletions"`
	Lease        *localRetentionLease                 `json:"lease,omitempty"`
}

func emptyDataPrivacyState() *dataPrivacyState {
	return &dataPrivacyState{
		Holds:        map[string]domain.RetentionHold{},
		Runs:         map[string]domain.RetentionRun{},
		Exports:      map[string]localExport{},
		Restrictions: map[string]domain.AccountRestriction{},
		Deletions:    map[string]localDeletionState{},
	}
}

func (s *Store) dataPrivacyPath() string { return filepath.Join(s.dir, "dataprivacy", "state.json") }

func (s *Store) loadDataPrivacyState() (*dataPrivacyState, error) {
	data, err := os.ReadFile(s.dataPrivacyPath())
	if err != nil {
		if os.IsNotExist(err) {
			return emptyDataPrivacyState(), nil
		}
		return nil, fmt.Errorf("local dataprivacy: read state: %w", err)
	}
	state := emptyDataPrivacyState()
	if len(data) > 0 {
		if err := json.Unmarshal(data, state); err != nil {
			return nil, fmt.Errorf("local dataprivacy: decode state: %w", err)
		}
	}
	if state.Holds == nil {
		state.Holds = map[string]domain.RetentionHold{}
	}
	if state.Runs == nil {
		state.Runs = map[string]domain.RetentionRun{}
	}
	if state.Exports == nil {
		state.Exports = map[string]localExport{}
	}
	if state.Restrictions == nil {
		state.Restrictions = map[string]domain.AccountRestriction{}
	}
	if state.Deletions == nil {
		state.Deletions = map[string]localDeletionState{}
	}
	for key, del := range state.Deletions {
		if del.Steps == nil {
			del.Steps = map[string]domain.AccountDeletionStep{}
			state.Deletions[key] = del
		}
	}
	return state, nil
}

func (s *Store) saveDataPrivacyState(state *dataPrivacyState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local dataprivacy: encode state: %w", err)
	}
	return writeAtomic(s.dataPrivacyPath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// DataPrivacyStore returns the local 5B store (the Store itself).
func (s *Store) DataPrivacyStore() ports.DataPrivacyStore { return s }

var _ ports.DataPrivacyStore = (*Store)(nil)

func restrictionKey(userID domain.UserID, scope string) string {
	return string(userID) + "|" + scope
}

func cloneCounts(in map[string]int) map[string]int {
	if in == nil {
		return nil
	}
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// --- holds ---

func (s *Store) CreateRetentionHold(ctx context.Context, hold domain.RetentionHold) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if hold.ID == "" {
		hold.ID = domain.NewRetentionHoldID()
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	if _, exists := state.Holds[hold.ID]; exists {
		return ports.ErrConflict
	}
	state.Holds[hold.ID] = hold
	return s.saveDataPrivacyState(state)
}

func (s *Store) ListRetentionHolds(ctx context.Context, includeReleased bool) ([]domain.RetentionHold, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.RetentionHold, 0, len(state.Holds))
	for _, hold := range state.Holds {
		if !includeReleased && hold.ReleasedAt != nil {
			continue
		}
		out = append(out, hold)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].PlacedAt.Equal(out[j].PlacedAt) {
			return out[i].PlacedAt.After(out[j].PlacedAt)
		}
		return out[i].ID > out[j].ID
	})
	return out, nil
}

func (s *Store) ReleaseRetentionHold(ctx context.Context, id, releasedBy string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	hold, ok := state.Holds[id]
	if !ok {
		return ports.ErrNotFound
	}
	if hold.ReleasedAt == nil {
		t := at.UTC()
		hold.ReleasedAt = &t
		hold.ReleasedBy = releasedBy
		state.Holds[id] = hold
		return s.saveDataPrivacyState(state)
	}
	return nil
}

func (s *Store) ListActiveRetentionHoldsForUser(ctx context.Context, userID domain.UserID, now time.Time) ([]domain.RetentionHold, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.RetentionHold, 0)
	for _, hold := range state.Holds {
		if !hold.Active(now) {
			continue
		}
		if hold.UserID != string(userID) && hold.UserID != domain.DataClassWildcard {
			continue
		}
		out = append(out, hold)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// --- deletion state ---

func (s *Store) localDeletionRecord(userID domain.UserID) (domain.AccountDeletionRequest, bool, error) {
	users, err := s.readUsersLocked()
	if err != nil {
		return domain.AccountDeletionRequest{}, false, err
	}
	var found *localUser
	for _, record := range users {
		if record.ID == string(userID) {
			copy := record
			found = &copy
			break
		}
	}
	if found == nil {
		return domain.AccountDeletionRequest{}, false, nil
	}
	return deletionRequest(*found), true, nil
}

func (s *Store) GetAccountDeletionRequest(ctx context.Context, userID domain.UserID) (domain.AccountDeletionRequest, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.AccountDeletionRequest{}, false, err
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return domain.AccountDeletionRequest{}, false, err
	}
	s.authMu.RLock()
	req, found, err := s.localDeletionRecord(userID)
	s.authMu.RUnlock()
	if err != nil || !found {
		return domain.AccountDeletionRequest{}, false, err
	}
	if del, ok := state.Deletions[string(userID)]; ok {
		req.DataState = del.DataState
		req.DataAttempts = del.DataAttempts
		req.LastErrorClass = del.LastErrorClass
		req.PolicyVersion = del.PolicyVersion
		req.DataCompletedAt = del.DataCompletedAt
	}
	if req.DataState == "" {
		req.DataState = domain.DeletionDataPending
	}
	return req, true, nil
}

func (s *Store) ListDeletionRequestsAwaitingData(ctx context.Context, now time.Time, limit int) ([]domain.AccountDeletionRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 100
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return nil, err
	}
	s.authMu.RLock()
	users, err := s.readUsersLocked()
	if err != nil {
		s.authMu.RUnlock()
		return nil, err
	}
	requests := make([]domain.AccountDeletionRequest, 0)
	for _, record := range users {
		if record.IdentityDeletedAt == nil {
			continue
		}
		req := deletionRequest(record)
		del := state.Deletions[record.ID]
		req.DataState = del.DataState
		if req.DataState == "" {
			req.DataState = domain.DeletionDataPending
		}
		req.DataAttempts = del.DataAttempts
		req.LastErrorClass = del.LastErrorClass
		req.PolicyVersion = del.PolicyVersion
		req.DataCompletedAt = del.DataCompletedAt
		eligible := req.DataState == domain.DeletionDataPending || req.DataState == domain.DeletionDataBlocked
		if req.DataState == domain.DeletionDataRunning && del.LeaseUntil != nil && del.LeaseUntil.Before(now) {
			eligible = true
		}
		if eligible {
			requests = append(requests, req)
		}
	}
	s.authMu.RUnlock()
	sort.Slice(requests, func(i, j int) bool {
		if !requests[i].RequestedAt.Equal(requests[j].RequestedAt) {
			return requests[i].RequestedAt.Before(requests[j].RequestedAt)
		}
		return requests[i].UserID < requests[j].UserID
	})
	if len(requests) > limit {
		requests = requests[:limit]
	}
	return requests, nil
}

func (s *Store) ClaimDeletionRequest(ctx context.Context, userID domain.UserID, owner string, now, leaseUntil time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return false, err
	}
	s.authMu.RLock()
	req, found, err := s.localDeletionRecord(userID)
	s.authMu.RUnlock()
	if err != nil {
		return false, err
	}
	if !found || req.IdentityDeletedAt == nil {
		return false, nil
	}
	del := state.Deletions[string(userID)]
	eligible := del.DataState == "" || del.DataState == domain.DeletionDataPending || del.DataState == domain.DeletionDataBlocked
	if del.DataState == domain.DeletionDataRunning && del.LeaseUntil != nil && del.LeaseUntil.Before(now) {
		eligible = true
	}
	if !eligible {
		return false, nil
	}
	del.DataState = domain.DeletionDataRunning
	del.DataAttempts++
	del.LeaseOwner = owner
	until := leaseUntil.UTC()
	del.LeaseUntil = &until
	state.Deletions[string(userID)] = del
	if err := s.saveDataPrivacyState(state); err != nil {
		return false, err
	}
	return true, nil
}

func updateLocalDeletion(state *dataPrivacyState, userID domain.UserID, mutate func(*localDeletionState)) {
	del := state.Deletions[string(userID)]
	if del.Steps == nil {
		del.Steps = map[string]domain.AccountDeletionStep{}
	}
	mutate(&del)
	state.Deletions[string(userID)] = del
}

func (s *Store) UpdateDeletionState(ctx context.Context, userID domain.UserID, state, errorClass, policyVersion string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	st, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	updateLocalDeletion(st, userID, func(del *localDeletionState) {
		del.DataState = state
		del.LastErrorClass = errorClass
		del.PolicyVersion = policyVersion
		del.LeaseOwner = ""
		del.LeaseUntil = nil
	})
	return s.saveDataPrivacyState(st)
}

func (s *Store) CompleteDeletionData(ctx context.Context, userID domain.UserID, policyVersion string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	st, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	t := at.UTC()
	updateLocalDeletion(st, userID, func(del *localDeletionState) {
		del.DataState = domain.DeletionDataCompleted
		del.LastErrorClass = ""
		del.PolicyVersion = policyVersion
		del.DataCompletedAt = &t
		del.LeaseOwner = ""
		del.LeaseUntil = nil
	})
	return s.saveDataPrivacyState(st)
}

func (s *Store) SaveDeletionStep(ctx context.Context, step domain.AccountDeletionStep) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	st, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	updateLocalDeletion(st, step.UserID, func(del *localDeletionState) {
		existing, ok := del.Steps[step.DataClass]
		if ok {
			if existing.RowsDeleted > step.RowsDeleted {
				step.RowsDeleted = existing.RowsDeleted
			}
			if existing.RowsRetained > step.RowsRetained {
				step.RowsRetained = existing.RowsRetained
			}
		}
		step.UpdatedAt = step.UpdatedAt.UTC()
		del.Steps[step.DataClass] = step
	})
	return s.saveDataPrivacyState(st)
}

func (s *Store) ListDeletionSteps(ctx context.Context, userID domain.UserID) ([]domain.AccountDeletionStep, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return nil, err
	}
	del := state.Deletions[string(userID)]
	out := make([]domain.AccountDeletionStep, 0, len(del.Steps))
	for _, step := range del.Steps {
		step.UserID = userID
		out = append(out, step)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DataClass < out[j].DataClass })
	return out, nil
}

// --- retention operations ---

func (s *Store) activeHoldsByClass(now time.Time) map[string]map[string]bool {
	holds := map[string]map[string]bool{}
	s.privacyMu.RLock()
	state, err := s.loadDataPrivacyState()
	s.privacyMu.RUnlock()
	if err != nil {
		return holds
	}
	for _, hold := range state.Holds {
		if !hold.Active(now) {
			continue
		}
		if holds[hold.DataClass] == nil {
			holds[hold.DataClass] = map[string]bool{}
		}
		holds[hold.DataClass][hold.UserID] = true
	}
	return holds
}

func heldForClass(holds map[string]map[string]bool, class string, userID domain.UserID) bool {
	uid := string(userID)
	if m := holds[class]; m != nil && (m[uid] || m[domain.DataClassWildcard]) {
		return true
	}
	if m := holds[domain.DataClassWildcard]; m != nil && (m[uid] || m[domain.DataClassWildcard]) {
		return true
	}
	return false
}

func wildcardHold(holds map[string]map[string]bool, class string) bool {
	return holds[class][domain.DataClassWildcard] || holds[domain.DataClassWildcard][domain.DataClassWildcard]
}

func cardHasRequest(state callCardState, cardID string) bool {
	for _, rec := range state.Requests {
		if string(rec.Request.CardID) == cardID {
			return true
		}
	}
	return false
}

func (s *Store) terminalRequestTime(req domain.CallRequest) time.Time {
	if req.CompletedAt != nil {
		return *req.CompletedAt
	}
	if req.CancelledAt != nil {
		return *req.CancelledAt
	}
	return req.UpdatedAt
}

func (s *Store) CountRetentionCandidates(ctx context.Context, class string, cutoff, now time.Time, userID domain.UserID) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if !domain.ValidDataClass(class) || class == domain.DataClassWildcard {
		return 0, ports.ErrInvalidInput
	}
	holds := s.activeHoldsByClass(now)
	filterUser := func(uid string) bool {
		if userID != "" && uid != string(userID) {
			return false
		}
		return !heldForClass(holds, class, domain.UserID(uid))
	}
	switch class {
	case domain.DataClassTranscript:
		s.callcardMu.RLock()
		state, err := s.readCallCardLocked()
		s.callcardMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, entry := range state.Transcript {
			if entry.RetentionExpiresAt == nil || entry.RetentionExpiresAt.After(cutoff) {
				continue
			}
			if filterUser(entry.UserID) {
				count++
			}
		}
		return count, nil
	case domain.DataClassCallHealth:
		s.callcardMu.RLock()
		state, err := s.readCallCardLocked()
		s.callcardMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, rec := range state.Requests {
			req := rec.Request
			if req.Status != domain.RequestCompleted && req.Status != domain.RequestCancelled {
				continue
			}
			if s.terminalRequestTime(req).After(cutoff) {
				continue
			}
			if !filterUser(rec.UserID) {
				continue
			}
			if requestTranscriptPresent(state, string(req.ID)) {
				continue
			}
			count++
		}
		for _, card := range state.Cards {
			if card.Card.CreatedAt.After(cutoff) || !filterUser(card.UserID) {
				continue
			}
			if cardHasRequest(state, string(card.Card.ID)) {
				continue
			}
			count++
		}
		return count, nil
	case domain.DataClassNotifications:
		s.notificationMu.RLock()
		state, err := s.loadNotificationState()
		s.notificationMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, event := range state.Events {
			if event.CreatedAt.After(cutoff) || !filterUser(string(event.UserID)) {
				continue
			}
			count++
		}
		for uid, pref := range state.Preferences {
			if pref.UpdatedAt.After(cutoff) || !filterUser(string(uid)) {
				continue
			}
			count++
		}
		return count, nil
	case domain.DataClassEmailSuppressions:
		s.notificationMu.RLock()
		state, err := s.loadNotificationState()
		s.notificationMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, suppression := range state.Suppressions {
			if suppression.CreatedAt.After(cutoff) {
				continue
			}
			count++
		}
		return count, nil
	case domain.DataClassLegalAcceptances:
		s.authMu.RLock()
		users, err := s.readUsersLocked()
		s.authMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, record := range users {
			if !filterUser(record.ID) {
				continue
			}
			for _, acc := range record.LegalAcceptances {
				if !acc.AcceptedAt.After(cutoff) {
					count++
				}
			}
		}
		return count, nil
	case domain.DataClassDataRights:
		s.privacyMu.RLock()
		state, err := s.loadDataPrivacyState()
		s.privacyMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, stored := range state.Exports {
			export := stored.Export
			if export.State != "completed" {
				continue
			}
			at := export.RequestedAt
			if export.CompletedAt != nil {
				at = *export.CompletedAt
			}
			if at.After(cutoff) || !filterUser(string(stored.UserID)) {
				continue
			}
			count++
		}
		return count, nil
	case domain.DataClassIdentitySession:
		s.authMu.RLock()
		defer s.authMu.RUnlock()
		count := 0
		for _, session := range s.sessions {
			if session.ExpiresAt.After(cutoff) || !filterUser(string(session.UserID)) {
				continue
			}
			count++
		}
		if userID == "" && !wildcardHold(holds, class) {
			for _, expires := range s.tokenUses {
				if !expires.After(cutoff) {
					count++
				}
			}
		}
		return count, nil
	default:
		return 0, nil
	}
}

func requestTranscriptPresent(state callCardState, requestID string) bool {
	for _, entry := range state.Transcript {
		if string(entry.Segment.RequestID) == requestID {
			return true
		}
	}
	return false
}

func (s *Store) DeleteRetentionBatch(ctx context.Context, class string, cutoff, now time.Time, userID domain.UserID, limit int) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if !domain.ValidDataClass(class) || class == domain.DataClassWildcard {
		return 0, ports.ErrInvalidInput
	}
	if limit <= 0 {
		limit = 100
	}
	holds := s.activeHoldsByClass(now)
	filterUser := func(uid string) bool {
		if userID != "" && uid != string(userID) {
			return false
		}
		return !heldForClass(holds, class, domain.UserID(uid))
	}
	switch class {
	case domain.DataClassTranscript:
		s.callcardMu.Lock()
		defer s.callcardMu.Unlock()
		state, err := s.readCallCardLocked()
		if err != nil {
			return 0, err
		}
		deleted := 0
		for id, entry := range state.Transcript {
			if deleted >= limit {
				break
			}
			if entry.RetentionExpiresAt == nil || entry.RetentionExpiresAt.After(cutoff) || !filterUser(entry.UserID) {
				continue
			}
			delete(state.Transcript, id)
			deleted++
		}
		if deleted > 0 {
			if err := s.writeCallCardLocked(state); err != nil {
				return 0, err
			}
		}
		return deleted, nil
	case domain.DataClassCallHealth:
		return s.deleteCallHealthBatch(ctx, cutoff, now, userID, limit, holds)
	case domain.DataClassNotifications:
		s.notificationMu.Lock()
		defer s.notificationMu.Unlock()
		state, err := s.loadNotificationState()
		if err != nil {
			return 0, err
		}
		deleted := 0
		for id, event := range state.Events {
			if deleted >= limit {
				break
			}
			if event.CreatedAt.After(cutoff) || !filterUser(string(event.UserID)) {
				continue
			}
			for oid, item := range state.Outbox {
				if item.EventID == id {
					delete(state.Outbox, oid)
				}
			}
			for iid, item := range state.InApp {
				if item.EventID == id {
					delete(state.InApp, iid)
				}
			}
			delete(state.Events, id)
			deleted++
		}
		for uid, pref := range state.Preferences {
			if deleted >= limit {
				break
			}
			if pref.UpdatedAt.After(cutoff) || !filterUser(string(uid)) {
				continue
			}
			delete(state.Preferences, uid)
			deleted++
		}
		if deleted > 0 {
			if err := s.saveNotificationState(state); err != nil {
				return 0, err
			}
		}
		return deleted, nil
	case domain.DataClassEmailSuppressions:
		if holds[class][domain.DataClassWildcard] || holds[domain.DataClassWildcard][domain.DataClassWildcard] {
			return 0, nil
		}
		s.notificationMu.Lock()
		defer s.notificationMu.Unlock()
		state, err := s.loadNotificationState()
		if err != nil {
			return 0, err
		}
		deleted := 0
		for hash, suppression := range state.Suppressions {
			if deleted >= limit {
				break
			}
			if suppression.CreatedAt.After(cutoff) {
				continue
			}
			delete(state.Suppressions, hash)
			deleted++
		}
		if deleted > 0 {
			if err := s.saveNotificationState(state); err != nil {
				return 0, err
			}
		}
		return deleted, nil
	case domain.DataClassIdentitySession:
		s.authMu.Lock()
		defer s.authMu.Unlock()
		deleted := 0
		for hash, session := range s.sessions {
			if deleted >= limit {
				break
			}
			if session.ExpiresAt.After(cutoff) || !filterUser(string(session.UserID)) {
				continue
			}
			delete(s.sessions, hash)
			deleted++
		}
		if deleted < limit && userID == "" && !wildcardHold(holds, class) {
			for hash, expires := range s.tokenUses {
				if deleted >= limit {
					break
				}
				if expires.After(cutoff) {
					continue
				}
				delete(s.tokenUses, hash)
				deleted++
			}
		}
		return deleted, nil
	case domain.DataClassLegalAcceptances:
		s.authMu.Lock()
		defer s.authMu.Unlock()
		users, err := s.readUsersLocked()
		if err != nil {
			return 0, err
		}
		deleted := 0
		for key, record := range users {
			if deleted >= limit {
				break
			}
			if !filterUser(record.ID) {
				continue
			}
			kept := record.LegalAcceptances[:0]
			for _, acc := range record.LegalAcceptances {
				if deleted < limit && !acc.AcceptedAt.After(cutoff) {
					deleted++
					continue
				}
				kept = append(kept, acc)
			}
			record.LegalAcceptances = kept
			users[key] = record
		}
		if deleted > 0 {
			if err := s.writeUsersLocked(users); err != nil {
				return 0, err
			}
		}
		return deleted, nil
	case domain.DataClassDataRights:
		s.privacyMu.Lock()
		defer s.privacyMu.Unlock()
		state, err := s.loadDataPrivacyState()
		if err != nil {
			return 0, err
		}
		deleted := 0
		for id, stored := range state.Exports {
			if deleted >= limit {
				break
			}
			export := stored.Export
			if export.State != "completed" {
				continue
			}
			at := export.RequestedAt
			if export.CompletedAt != nil {
				at = *export.CompletedAt
			}
			if at.After(cutoff) || !filterUser(string(stored.UserID)) {
				continue
			}
			delete(state.Exports, id)
			deleted++
		}
		if deleted > 0 {
			if err := s.saveDataPrivacyState(state); err != nil {
				return 0, err
			}
		}
		return deleted, nil
	default:
		return 0, nil
	}
}

func (s *Store) deleteCallHealthBatch(ctx context.Context, cutoff, now time.Time, userID domain.UserID, limit int, holds map[string]map[string]bool) (int, error) {
	s.callcardMu.Lock()
	state, err := s.readCallCardLocked()
	if err != nil {
		s.callcardMu.Unlock()
		return 0, err
	}
	deletedRequests := map[string]string{}
	deletedCount := 0
	// Requests first: only terminal requests old enough, with no remaining transcripts.
	matched := 0
	for id, rec := range state.Requests {
		if matched >= limit {
			break
		}
		req := rec.Request
		if req.Status != domain.RequestCompleted && req.Status != domain.RequestCancelled {
			continue
		}
		if s.terminalRequestTime(req).After(cutoff) {
			continue
		}
		if userID != "" && rec.UserID != string(userID) {
			continue
		}
		if heldForClass(holds, domain.DataClassCallHealth, domain.UserID(rec.UserID)) {
			continue
		}
		if requestTranscriptPresent(state, id) {
			continue
		}
		// No active attempt may be removed.
		active := false
		for _, a := range state.Attempts {
			if string(a.RequestID) == id && (a.Status == domain.AttemptPreparing || a.Status == domain.AttemptScheduled ||
				a.Status == domain.AttemptDialing || a.Status == domain.AttemptRinging || a.Status == domain.AttemptInCall) {
				active = true
				break
			}
		}
		if active {
			continue
		}
		deletedRequests[id] = rec.UserID
		matched++
	}
	requestIDs := make(map[string]bool, len(deletedRequests))
	for id := range deletedRequests {
		requestIDs[id] = true
	}
	for id, appt := range state.Appointments {
		if requestIDs[string(appt.RequestID)] {
			delete(state.Appointments, id)
			deletedCount++
		}
	}
	for id, attempt := range state.Attempts {
		if requestIDs[string(attempt.RequestID)] {
			delete(state.Attempts, id)
			deletedCount++
		}
	}
	for id, rec := range state.Requests {
		if !requestIDs[id] {
			continue
		}
		// Appointment candidate references are removed with the appointment above.
		delete(state.Requests, id)
		deletedCount++
		deletedCount += len(rec.Request.Candidates) + len(rec.Request.Consents)
		if card, ok := state.Cards[string(rec.Request.CardID)]; ok && card.UserID == rec.UserID {
			delete(state.Cards, string(rec.Request.CardID))
			deletedCount++
		}
	}
	standalone := 0
	for id, card := range state.Cards {
		if standalone >= limit {
			break
		}
		if card.Card.CreatedAt.After(cutoff) {
			continue
		}
		if userID != "" && card.UserID != string(userID) {
			continue
		}
		if heldForClass(holds, domain.DataClassCallHealth, domain.UserID(card.UserID)) {
			continue
		}
		if cardHasRequest(state, id) {
			continue
		}
		delete(state.Cards, id)
		standalone++
		deletedCount++
	}
	if deletedCount > 0 {
		if err := s.writeCallCardLocked(state); err != nil {
			s.callcardMu.Unlock()
			return 0, err
		}
	}
	s.callcardMu.Unlock()
	if len(requestIDs) > 0 {
		if err := s.detachCreditRequestRefs(requestIDs); err != nil {
			return 0, err
		}
	}
	return deletedCount, nil
}

// detachCreditRequestRefs mirrors the Postgres ON DELETE SET NULL financial-link
// behavior in the local dev store. Financial rows and credit semantics are unchanged.
func (s *Store) detachCreditRequestRefs(requestIDs map[string]bool) error {
	s.creditsMu.Lock()
	defer s.creditsMu.Unlock()
	state, err := s.loadCreditState()
	if err != nil {
		return err
	}
	changed := false
	for id, res := range state.Reservations {
		if requestIDs[string(res.RequestID)] {
			res.RequestID = ""
			state.Reservations[id] = res
			changed = true
		}
	}
	for id, entry := range state.Ledger {
		if entry.RequestID != nil && requestIDs[string(*entry.RequestID)] {
			entry.RequestID = nil
			state.Ledger[id] = entry
			changed = true
		}
	}
	if !changed {
		return nil
	}
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local credits: encode: %w", err)
	}
	return writeAtomic(s.creditPath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// --- per-user deletion/count ---

func (s *Store) CountUserClass(ctx context.Context, userID domain.UserID, class string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	switch class {
	case domain.DataClassTranscript:
		s.callcardMu.RLock()
		state, err := s.readCallCardLocked()
		s.callcardMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, entry := range state.Transcript {
			if entry.UserID == string(userID) {
				count++
			}
		}
		return count, nil
	case domain.DataClassCallHealth:
		s.callcardMu.RLock()
		state, err := s.readCallCardLocked()
		s.callcardMu.RUnlock()
		if err != nil {
			return 0, err
		}
		requestIDs := map[string]bool{}
		count := 0
		for id, rec := range state.Requests {
			if rec.UserID == string(userID) {
				requestIDs[id] = true
				count += 1 + len(rec.Request.Candidates) + len(rec.Request.Consents)
			}
		}
		for _, attempt := range state.Attempts {
			if attempt.UserID == userID || requestIDs[string(attempt.RequestID)] {
				count++
			}
		}
		for _, appt := range state.Appointments {
			if appt.UserID == userID || requestIDs[string(appt.RequestID)] {
				count++
			}
		}
		for _, card := range state.Cards {
			if card.UserID == string(userID) {
				count++
			}
		}
		return count, nil
	case domain.DataClassNotifications:
		s.notificationMu.RLock()
		state, err := s.loadNotificationState()
		s.notificationMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, event := range state.Events {
			if event.UserID == userID {
				count++
			}
		}
		for _, item := range state.InApp {
			if item.UserID == userID {
				count++
			}
		}
		for _, item := range state.Outbox {
			if item.UserID == userID {
				count++
			}
		}
		if _, ok := state.Preferences[userID]; ok {
			count++
		}
		return count, nil
	case domain.DataClassLegalAcceptances:
		s.authMu.RLock()
		users, err := s.readUsersLocked()
		s.authMu.RUnlock()
		if err != nil {
			return 0, err
		}
		for _, record := range users {
			if record.ID == string(userID) {
				return len(record.LegalAcceptances), nil
			}
		}
		return 0, nil
	case domain.DataClassDataRights:
		s.privacyMu.RLock()
		state, err := s.loadDataPrivacyState()
		s.privacyMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, stored := range state.Exports {
			if stored.UserID == userID {
				count++
			}
		}
		return count, nil
	case domain.DataClassSupportRequests:
		s.supportMu.RLock()
		state, err := s.loadSupportState()
		s.supportMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, request := range state.Requests {
			if request.UserID == userID {
				count++
			}
		}
		return count, nil
	case domain.DataClassFinancial:
		s.creditsMu.RLock()
		state, err := s.loadCreditState()
		s.creditsMu.RUnlock()
		if err != nil {
			return 0, err
		}
		count := 0
		for _, p := range state.Purchases {
			if p.UserID == userID {
				count++
			}
		}
		for _, lot := range state.Lots {
			if lot.UserID == userID {
				count++
			}
		}
		for _, res := range state.Reservations {
			if res.UserID == userID {
				count++
			}
		}
		for _, entry := range state.Ledger {
			if entry.UserID == userID {
				count++
			}
		}
		return count, nil
	case domain.DataClassIdentitySession:
		s.authMu.RLock()
		defer s.authMu.RUnlock()
		count := 0
		for _, session := range s.sessions {
			if session.UserID == userID {
				count++
			}
		}
		return count, nil
	default:
		return 0, nil
	}
}

func (s *Store) DeleteUserClass(ctx context.Context, userID domain.UserID, class string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	switch class {
	case domain.DataClassTranscript:
		return s.deleteUserTranscripts(userID)
	case domain.DataClassCallHealth:
		return s.deleteUserCallHealth(userID)
	case domain.DataClassNotifications:
		return s.deleteUserNotifications(userID)
	case domain.DataClassLegalAcceptances:
		return s.deleteUserLegalAcceptances(userID)
	case domain.DataClassDataRights:
		return s.deleteUserExports(userID)
	case domain.DataClassSupportRequests:
		return s.deleteUserSupportRequests(userID)
	case domain.DataClassIdentitySession:
		s.authMu.Lock()
		defer s.authMu.Unlock()
		deleted := 0
		for hash, session := range s.sessions {
			if session.UserID == userID {
				delete(s.sessions, hash)
				deleted++
			}
		}
		return deleted, nil
	default:
		return 0, nil
	}
}

func (s *Store) deleteUserSupportRequests(userID domain.UserID) (int, error) {
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return 0, err
	}
	deleted := 0
	for id, request := range state.Requests {
		if request.UserID == userID {
			delete(state.Requests, id)
			deleted++
		}
	}
	if deleted > 0 {
		if err := s.saveSupportState(state); err != nil {
			return 0, err
		}
	}
	return deleted, nil
}

func (s *Store) deleteUserTranscripts(userID domain.UserID) (int, error) {
	s.callcardMu.Lock()
	defer s.callcardMu.Unlock()
	state, err := s.readCallCardLocked()
	if err != nil {
		return 0, err
	}
	deleted := 0
	for id, entry := range state.Transcript {
		if entry.UserID == string(userID) {
			delete(state.Transcript, id)
			deleted++
		}
	}
	if deleted > 0 {
		if err := s.writeCallCardLocked(state); err != nil {
			return 0, err
		}
	}
	return deleted, nil
}

func (s *Store) deleteUserCallHealth(userID domain.UserID) (int, error) {
	s.callcardMu.Lock()
	state, err := s.readCallCardLocked()
	if err != nil {
		s.callcardMu.Unlock()
		return 0, err
	}
	requestIDs := map[string]bool{}
	deleted := 0
	for id, rec := range state.Requests {
		if rec.UserID == string(userID) {
			requestIDs[id] = true
			deleted += 1 + len(rec.Request.Candidates) + len(rec.Request.Consents)
			delete(state.Requests, id)
		}
	}
	for id, appt := range state.Appointments {
		if appt.UserID == userID || requestIDs[string(appt.RequestID)] {
			delete(state.Appointments, id)
			deleted++
		}
	}
	for id, attempt := range state.Attempts {
		if attempt.UserID == userID || requestIDs[string(attempt.RequestID)] {
			delete(state.Attempts, id)
			deleted++
		}
	}
	for id, card := range state.Cards {
		if card.UserID == string(userID) {
			delete(state.Cards, id)
			deleted++
		}
	}
	if deleted > 0 {
		if err := s.writeCallCardLocked(state); err != nil {
			s.callcardMu.Unlock()
			return 0, err
		}
	}
	s.callcardMu.Unlock()
	if len(requestIDs) > 0 {
		if err := s.detachCreditRequestRefs(requestIDs); err != nil {
			return 0, err
		}
	}
	return deleted, nil
}

func (s *Store) deleteUserNotifications(userID domain.UserID) (int, error) {
	s.notificationMu.Lock()
	defer s.notificationMu.Unlock()
	state, err := s.loadNotificationState()
	if err != nil {
		return 0, err
	}
	deleted := 0
	eventIDs := map[string]bool{}
	for id, item := range state.Outbox {
		if item.UserID == userID {
			delete(state.Outbox, id)
			deleted++
		}
	}
	for id, item := range state.InApp {
		if item.UserID == userID {
			delete(state.InApp, id)
			deleted++
		}
	}
	for id, event := range state.Events {
		if event.UserID == userID {
			eventIDs[id] = true
			delete(state.Events, id)
			deleted++
		}
	}
	// Remove any children that referenced the user's events even if their own user
	// field was inconsistent.
	for id, item := range state.Outbox {
		if eventIDs[item.EventID] {
			delete(state.Outbox, id)
			deleted++
		}
	}
	for id, item := range state.InApp {
		if eventIDs[item.EventID] {
			delete(state.InApp, id)
			deleted++
		}
	}
	if _, ok := state.Preferences[userID]; ok {
		delete(state.Preferences, userID)
		deleted++
	}
	if deleted > 0 {
		if err := s.saveNotificationState(state); err != nil {
			return 0, err
		}
	}
	return deleted, nil
}

func (s *Store) deleteUserLegalAcceptances(userID domain.UserID) (int, error) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return 0, err
	}
	for key, record := range users {
		if record.ID != string(userID) {
			continue
		}
		deleted := len(record.LegalAcceptances)
		record.LegalAcceptances = nil
		users[key] = record
		if deleted > 0 {
			if err := s.writeUsersLocked(users); err != nil {
				return 0, err
			}
		}
		return deleted, nil
	}
	return 0, nil
}

func (s *Store) deleteUserExports(userID domain.UserID) (int, error) {
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return 0, err
	}
	deleted := 0
	for id, stored := range state.Exports {
		if stored.UserID == userID {
			delete(state.Exports, id)
			deleted++
		}
	}
	if deleted > 0 {
		if err := s.saveDataPrivacyState(state); err != nil {
			return 0, err
		}
	}
	return deleted, nil
}

// --- runs and lease ---

func (s *Store) CreateRetentionRun(ctx context.Context, run domain.RetentionRun) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if run.ID == "" {
		run.ID = domain.NewRetentionRunID()
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	if _, exists := state.Runs[run.ID]; exists {
		return ports.ErrConflict
	}
	state.Runs[run.ID] = run
	return s.saveDataPrivacyState(state)
}

func (s *Store) FinishRetentionRun(ctx context.Context, id, stateName, errorClass string, counts map[string]int, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	run, ok := state.Runs[id]
	if !ok {
		return ports.ErrNotFound
	}
	t := at.UTC()
	run.State = stateName
	run.ErrorClass = errorClass
	run.Counts = cloneCounts(counts)
	run.CompletedAt = &t
	state.Runs[id] = run
	return s.saveDataPrivacyState(state)
}

func (s *Store) ListRetentionRuns(ctx context.Context, limit int) ([]domain.RetentionRun, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.RetentionRun, 0, len(state.Runs))
	for _, run := range state.Runs {
		out = append(out, run)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.After(out[j].StartedAt)
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) ClaimRetentionLease(ctx context.Context, owner string, now, until time.Time) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return false, err
	}
	if state.Lease != nil && state.Lease.Until.After(now) && state.Lease.Owner != owner {
		return false, nil
	}
	state.Lease = &localRetentionLease{Owner: owner, Until: until.UTC()}
	if err := s.saveDataPrivacyState(state); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) ReleaseRetentionLease(ctx context.Context, owner string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	if state.Lease != nil && state.Lease.Owner == owner {
		state.Lease = nil
		return s.saveDataPrivacyState(state)
	}
	return nil
}

// --- export audit ---

func (s *Store) CreateAccountDataExport(ctx context.Context, export domain.AccountDataExport) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if export.ID == "" {
		export.ID = domain.NewAccountDataExportID()
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	if _, exists := state.Exports[export.ID]; exists {
		return ports.ErrConflict
	}
	state.Exports[export.ID] = localExport{Export: export, UserID: export.UserID}
	return s.saveDataPrivacyState(state)
}

func (s *Store) CompleteAccountDataExport(ctx context.Context, id, stateName, errorClass string, byteSize int64, counts map[string]int, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	stored, ok := state.Exports[id]
	if !ok {
		return ports.ErrNotFound
	}
	export := stored.Export
	t := at.UTC()
	export.State = stateName
	export.ErrorClass = errorClass
	export.ByteSize = byteSize
	export.Counts = cloneCounts(counts)
	export.CompletedAt = &t
	state.Exports[id] = localExport{Export: export, UserID: stored.UserID}
	return s.saveDataPrivacyState(state)
}

func (s *Store) ListAccountDataExports(ctx context.Context, userID domain.UserID, limit int) ([]domain.AccountDataExport, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.AccountDataExport, 0)
	for _, stored := range state.Exports {
		if userID != "" && stored.UserID != userID {
			continue
		}
		export := stored.Export
		export.UserID = stored.UserID
		out = append(out, export)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].RequestedAt.Equal(out[j].RequestedAt) {
			return out[i].RequestedAt.After(out[j].RequestedAt)
		}
		return out[i].ID > out[j].ID
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// --- restrictions ---

func (s *Store) FindActiveAccountRestriction(ctx context.Context, userID domain.UserID, scope string, now time.Time) (domain.AccountRestriction, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.AccountRestriction{}, false, err
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return domain.AccountRestriction{}, false, err
	}
	restriction, ok := state.Restrictions[restrictionKey(userID, scope)]
	if !ok || !restriction.Active(now) {
		return domain.AccountRestriction{}, false, nil
	}
	restriction.UserID = userID
	return restriction, true, nil
}

func (s *Store) UpsertAccountRestriction(ctx context.Context, restriction domain.AccountRestriction) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	restriction.ReleasedAt = nil
	restriction.ReleasedBy = ""
	state.Restrictions[restrictionKey(restriction.UserID, restriction.Scope)] = restriction
	return s.saveDataPrivacyState(state)
}

func (s *Store) ReleaseAccountRestriction(ctx context.Context, userID domain.UserID, scope, releasedBy string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.privacyMu.Lock()
	defer s.privacyMu.Unlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return err
	}
	key := restrictionKey(userID, scope)
	restriction, ok := state.Restrictions[key]
	if !ok {
		return ports.ErrNotFound
	}
	if restriction.ReleasedAt == nil {
		t := at.UTC()
		restriction.ReleasedAt = &t
		restriction.ReleasedBy = releasedBy
		state.Restrictions[key] = restriction
		return s.saveDataPrivacyState(state)
	}
	return nil
}

func (s *Store) ListAccountRestrictions(ctx context.Context) ([]domain.AccountRestriction, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.privacyMu.RLock()
	defer s.privacyMu.RUnlock()
	state, err := s.loadDataPrivacyState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.AccountRestriction, 0, len(state.Restrictions))
	for key, restriction := range state.Restrictions {
		if uid, _, ok := strings.Cut(key, "|"); ok {
			restriction.UserID = domain.UserID(uid)
		}
		out = append(out, restriction)
	}
	sort.Slice(out, func(i, j int) bool {
		if string(out[i].UserID) != string(out[j].UserID) {
			return string(out[i].UserID) < string(out[j].UserID)
		}
		return out[i].Scope < out[j].Scope
	})
	return out, nil
}
