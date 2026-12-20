package local

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type supportState struct {
	Operators map[domain.UserID]domain.SupportOperator `json:"operators"`
	Grants    map[string]domain.SupportGrant           `json:"grants"`
	Requests  map[string]domain.SupportRequest         `json:"requests"`
}

func emptySupportState() *supportState {
	return &supportState{
		Operators: map[domain.UserID]domain.SupportOperator{},
		Grants:    map[string]domain.SupportGrant{},
		Requests:  map[string]domain.SupportRequest{},
	}
}

func (s *Store) supportStatePath() string { return filepath.Join(s.dir, "support", "state.json") }
func (s *Store) supportAuditPath() string { return filepath.Join(s.dir, "support", "audit.jsonl") }
func (s *Store) supportRequestEventsPath() string {
	return filepath.Join(s.dir, "support", "request-events.jsonl")
}

func (s *Store) loadSupportState() (*supportState, error) {
	data, err := os.ReadFile(s.supportStatePath())
	if err != nil {
		if os.IsNotExist(err) {
			return emptySupportState(), nil
		}
		return nil, fmt.Errorf("local support: read state: %w", err)
	}
	state := emptySupportState()
	if len(data) > 0 {
		if err := json.Unmarshal(data, state); err != nil {
			return nil, fmt.Errorf("local support: decode state: %w", err)
		}
	}
	if state.Operators == nil {
		state.Operators = map[domain.UserID]domain.SupportOperator{}
	}
	if state.Grants == nil {
		state.Grants = map[string]domain.SupportGrant{}
	}
	if state.Requests == nil {
		state.Requests = map[string]domain.SupportRequest{}
	}
	return state, nil
}

func (s *Store) saveSupportState(state *supportState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return fmt.Errorf("local support: encode state: %w", err)
	}
	return writeAtomic(s.supportStatePath(), 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	})
}

// SupportStore returns the local support store (the Store itself).
func (s *Store) SupportStore() ports.SupportStore { return s }

var _ ports.SupportStore = (*Store)(nil)

func (s *Store) GetSupportOperator(ctx context.Context, userID domain.UserID) (domain.SupportOperator, error) {
	if err := ctx.Err(); err != nil {
		return domain.SupportOperator{}, err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return domain.SupportOperator{}, err
	}
	op, ok := state.Operators[userID]
	if !ok {
		return domain.SupportOperator{}, ports.ErrNotFound
	}
	return op, nil
}

func (s *Store) UpsertSupportOperator(ctx context.Context, operator domain.SupportOperator) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return err
	}
	state.Operators[operator.UserID] = operator
	return s.saveSupportState(state)
}

func (s *Store) ListSupportOperators(ctx context.Context) ([]domain.SupportOperator, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.SupportOperator, 0, len(state.Operators))
	for _, op := range state.Operators {
		out = append(out, op)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID < out[j].UserID })
	return out, nil
}

func (s *Store) CreateSupportGrant(ctx context.Context, grant domain.SupportGrant) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return err
	}
	if _, exists := state.Grants[grant.ID]; exists {
		return ports.ErrConflict
	}
	state.Grants[grant.ID] = grant
	return s.saveSupportState(state)
}

func (s *Store) GetSupportGrant(ctx context.Context, id string) (domain.SupportGrant, error) {
	if err := ctx.Err(); err != nil {
		return domain.SupportGrant{}, err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return domain.SupportGrant{}, err
	}
	grant, ok := state.Grants[id]
	if !ok {
		return domain.SupportGrant{}, ports.ErrNotFound
	}
	return grant, nil
}

func (s *Store) RevokeSupportGrant(ctx context.Context, id, revokedBy string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return err
	}
	grant, ok := state.Grants[id]
	if !ok {
		return ports.ErrNotFound
	}
	when := at
	grant.RevokedAt = &when
	grant.RevokedBy = revokedBy
	state.Grants[id] = grant
	return s.saveSupportState(state)
}

func sortSupportGrants(grants []domain.SupportGrant) {
	sort.Slice(grants, func(i, j int) bool {
		if !grants[i].CreatedAt.Equal(grants[j].CreatedAt) {
			return grants[i].CreatedAt.After(grants[j].CreatedAt)
		}
		return grants[i].ID > grants[j].ID
	})
}

func (s *Store) ListSupportGrantsForOperator(ctx context.Context, operatorID domain.UserID) ([]domain.SupportGrant, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.SupportGrant, 0)
	for _, grant := range state.Grants {
		if grant.OperatorUserID == operatorID {
			out = append(out, grant)
		}
	}
	sortSupportGrants(out)
	return out, nil
}

func (s *Store) ListSupportGrants(ctx context.Context) ([]domain.SupportGrant, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.SupportGrant, 0, len(state.Grants))
	for _, grant := range state.Grants {
		out = append(out, grant)
	}
	sortSupportGrants(out)
	return out, nil
}

func (s *Store) FindActiveSupportGrant(ctx context.Context, operatorID domain.UserID, subjectType, subjectID string, scopes []string, now time.Time) (domain.SupportGrant, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.SupportGrant{}, false, err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return domain.SupportGrant{}, false, err
	}
	var best *domain.SupportGrant
	for _, grant := range state.Grants {
		if grant.OperatorUserID != operatorID || grant.SubjectType != subjectType || grant.SubjectID != subjectID {
			continue
		}
		if grant.RevokedAt != nil || !grant.ExpiresAt.After(now) {
			continue
		}
		allowed := false
		for _, scope := range scopes {
			if grant.Scope == scope {
				allowed = true
				break
			}
		}
		if !allowed {
			continue
		}
		if best == nil || grant.ExpiresAt.After(best.ExpiresAt) {
			g := grant
			best = &g
		}
	}
	if best == nil {
		return domain.SupportGrant{}, false, nil
	}
	return *best, true, nil
}

func (s *Store) ResolveSupportSubjectOwner(ctx context.Context, subjectType, subjectID string) (domain.UserID, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	switch subjectType {
	case domain.SupportSubjectCallRequest:
		s.callcardMu.RLock()
		state, err := s.readCallCardLocked()
		s.callcardMu.RUnlock()
		if err != nil {
			return "", err
		}
		rec, ok := state.Requests[subjectID]
		if !ok {
			return "", ports.ErrNotFound
		}
		return domain.UserID(rec.UserID), nil
	case domain.SupportSubjectPurchase:
		s.creditsMu.RLock()
		state, err := s.loadCreditState()
		s.creditsMu.RUnlock()
		if err != nil {
			return "", err
		}
		purchase, ok := state.Purchases[domain.PurchaseID(subjectID)]
		if !ok {
			return "", ports.ErrNotFound
		}
		return purchase.UserID, nil
	case domain.SupportSubjectCreditLot:
		s.creditsMu.RLock()
		state, err := s.loadCreditState()
		s.creditsMu.RUnlock()
		if err != nil {
			return "", err
		}
		lot, ok := state.Lots[domain.CreditLotID(subjectID)]
		if !ok {
			return "", ports.ErrNotFound
		}
		return lot.UserID, nil
	case domain.SupportSubjectSupportRequest:
		s.supportMu.RLock()
		defer s.supportMu.RUnlock()
		state, err := s.loadSupportState()
		if err != nil {
			return "", err
		}
		if req, ok := state.Requests[subjectID]; ok {
			return req.UserID, nil
		}
		// The request row may have been deleted after approval; the retained append-only
		// event history keeps the durable request_id -> user_id owner mapping for audit.
		events, err := s.readSupportRequestEventsLocked()
		if err != nil {
			return "", err
		}
		for _, event := range events {
			if event.RequestID == subjectID {
				return event.UserID, nil
			}
		}
		return "", ports.ErrNotFound
	default:
		return "", ports.ErrNotFound
	}
}

func (s *Store) appendSupportRequestEventLocked(event domain.SupportRequestEvent) error {
	if event.ID == "" {
		return fmt.Errorf("local support: request event id is required")
	}
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("local support: encode request event: %w", err)
	}
	f, err := os.OpenFile(s.supportRequestEventsPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("local support: open request event: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("local support: append request event: %w", err)
	}
	return f.Sync()
}

func supportFileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func rollbackSupportAppend(path string, size int64) {
	if size <= 0 {
		_ = os.Remove(path)
		return
	}
	_ = os.Truncate(path, size)
}

// CreateSupportRequestWithAudit writes the new request/event (or returns the existing
// idempotent request) and the operator audit row before committing the state. A failed
// audit append leaves no request or event committed; duplicate retries still audit.
func (s *Store) CreateSupportRequestWithAudit(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) (domain.SupportRequest, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.SupportRequest{}, false, err
	}
	if request.ID == "" || request.UserID == "" || request.IdempotencyKey == "" || event.ID == "" || audit.ID == "" {
		return domain.SupportRequest{}, false, fmt.Errorf("local support: request id, user, idempotency key, event id and audit id are required")
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return domain.SupportRequest{}, false, err
	}
	saved := request
	duplicate := false
	for _, existing := range state.Requests {
		if existing.UserID == request.UserID && existing.IdempotencyKey == request.IdempotencyKey {
			saved = existing
			duplicate = true
			break
		}
	}
	if !duplicate {
		if _, exists := state.Requests[request.ID]; exists {
			return domain.SupportRequest{}, false, ports.ErrConflict
		}
		for _, existing := range state.Requests {
			if existing.ReceiptReference == request.ReceiptReference {
				return domain.SupportRequest{}, false, ports.ErrConflict
			}
		}
		state.Requests[request.ID] = request
	}
	audit.SubjectID = saved.ID
	auditSize := supportFileSize(s.supportAuditPath())
	eventSize := supportFileSize(s.supportRequestEventsPath())
	if !duplicate {
		if err := s.appendSupportRequestEventLocked(event); err != nil {
			return domain.SupportRequest{}, false, err
		}
	}
	if err := s.appendOperatorAuditLocked(audit); err != nil {
		if !duplicate {
			rollbackSupportAppend(s.supportRequestEventsPath(), eventSize)
		}
		return domain.SupportRequest{}, false, err
	}
	if !duplicate {
		if err := s.saveSupportState(state); err != nil {
			rollbackSupportAppend(s.supportAuditPath(), auditSize)
			rollbackSupportAppend(s.supportRequestEventsPath(), eventSize)
			return domain.SupportRequest{}, false, err
		}
	}
	return saved, duplicate, nil
}

func (s *Store) CreateSupportRequest(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent) (domain.SupportRequest, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.SupportRequest{}, false, err
	}
	if request.ID == "" || request.UserID == "" || request.IdempotencyKey == "" || event.ID == "" {
		return domain.SupportRequest{}, false, fmt.Errorf("local support: request id, user, idempotency key and event id are required")
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return domain.SupportRequest{}, false, err
	}
	for _, existing := range state.Requests {
		if existing.UserID == request.UserID && existing.IdempotencyKey == request.IdempotencyKey {
			return existing, true, nil
		}
	}
	if _, exists := state.Requests[request.ID]; exists {
		return domain.SupportRequest{}, false, ports.ErrConflict
	}
	for _, existing := range state.Requests {
		if existing.ReceiptReference == request.ReceiptReference {
			return domain.SupportRequest{}, false, ports.ErrConflict
		}
	}
	state.Requests[request.ID] = request
	if err := s.saveSupportState(state); err != nil {
		return domain.SupportRequest{}, false, err
	}
	if err := s.appendSupportRequestEventLocked(event); err != nil {
		delete(state.Requests, request.ID)
		_ = s.saveSupportState(state)
		return domain.SupportRequest{}, false, err
	}
	return request, false, nil
}

func (s *Store) ListSupportRequestsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.SupportRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100000 {
		limit = 100
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return nil, err
	}
	out := make([]domain.SupportRequest, 0)
	for _, request := range state.Requests {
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
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func supportRequestMetadata(request domain.SupportRequest) domain.SupportRequestMetadata {
	return domain.SupportRequestMetadata{
		ID: request.ID, UserID: request.UserID, ReceiptReference: request.ReceiptReference,
		Category: request.Category, Status: request.Status, Source: request.Source,
		HasMessage: request.Message != "", CreatedAt: request.CreatedAt,
		UpdatedAt: request.UpdatedAt, ClosedAt: request.ClosedAt,
		LastReasonCode: request.LastReasonCode,
	}
}

func (s *Store) ListSupportRequestMetadata(ctx context.Context, limit int, cursor string) ([]domain.SupportRequestMetadata, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return nil, "", err
	}
	requests := make([]domain.SupportRequest, 0, len(state.Requests))
	for _, request := range state.Requests {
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
		cursorTime, cursorID, ok := parseAuditCursor(cursor)
		if !ok {
			return nil, "", ports.ErrInvalidInput
		}
		for i, request := range requests {
			if request.CreatedAt.Before(cursorTime) || (request.CreatedAt.Equal(cursorTime) && request.ID < cursorID) {
				start = i
				break
			}
			start = i + 1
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
		out = append(out, supportRequestMetadata(request))
	}
	return out, next, nil
}

func (s *Store) GetSupportRequestMetadata(ctx context.Context, id string) (domain.SupportRequestMetadata, error) {
	if err := ctx.Err(); err != nil {
		return domain.SupportRequestMetadata{}, err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return domain.SupportRequestMetadata{}, err
	}
	request, ok := state.Requests[id]
	if !ok {
		return domain.SupportRequestMetadata{}, ports.ErrNotFound
	}
	return supportRequestMetadata(request), nil
}

func (s *Store) GetSupportRequestMessage(ctx context.Context, id string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	state, err := s.loadSupportState()
	if err != nil {
		return "", err
	}
	request, ok := state.Requests[id]
	if !ok {
		return "", ports.ErrNotFound
	}
	return request.Message, nil
}

func (s *Store) TransitionSupportRequest(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == "" || toStatus == "" || reasonCode == "" || event.ID == "" {
		return fmt.Errorf("local support: request transition input is required")
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return err
	}
	request, ok := state.Requests[id]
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
	previous := request
	request.Status = toStatus
	request.UpdatedAt = at
	request.ClosedAt = closedAt
	request.LastActor = actor
	request.LastReasonCode = reasonCode
	state.Requests[id] = request
	if err := s.saveSupportState(state); err != nil {
		return err
	}
	if err := s.appendSupportRequestEventLocked(event); err != nil {
		state.Requests[id] = previous
		_ = s.saveSupportState(state)
		return err
	}
	return nil
}

// TransitionSupportRequestWithAudit applies the status change, event and operator audit
// before committing state. A failed audit append leaves the prior status in place so an
// idempotent retry can succeed.
func (s *Store) TransitionSupportRequestWithAudit(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == "" || toStatus == "" || reasonCode == "" || event.ID == "" || audit.ID == "" {
		return fmt.Errorf("local support: request transition input is required")
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	state, err := s.loadSupportState()
	if err != nil {
		return err
	}
	request, ok := state.Requests[id]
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
	audit.SubjectID = id
	previous := request
	request.Status = toStatus
	request.UpdatedAt = at
	request.ClosedAt = closedAt
	request.LastActor = actor
	request.LastReasonCode = reasonCode
	state.Requests[id] = request
	auditSize := supportFileSize(s.supportAuditPath())
	eventSize := supportFileSize(s.supportRequestEventsPath())
	if err := s.appendSupportRequestEventLocked(event); err != nil {
		return err
	}
	if err := s.appendOperatorAuditLocked(audit); err != nil {
		rollbackSupportAppend(s.supportRequestEventsPath(), eventSize)
		return err
	}
	if err := s.saveSupportState(state); err != nil {
		rollbackSupportAppend(s.supportAuditPath(), auditSize)
		rollbackSupportAppend(s.supportRequestEventsPath(), eventSize)
		state.Requests[id] = previous
		return err
	}
	return nil
}

func (s *Store) readSupportRequestEventsLocked() ([]domain.SupportRequestEvent, error) {
	f, err := os.Open(s.supportRequestEventsPath())
	if err != nil {
		if os.IsNotExist(err) {
			return []domain.SupportRequestEvent{}, nil
		}
		return nil, fmt.Errorf("local support: open request events: %w", err)
	}
	defer func() { _ = f.Close() }()
	events := make([]domain.SupportRequestEvent, 0)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event domain.SupportRequestEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return nil, fmt.Errorf("local support: decode request event: %w", err)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return events, nil
}

func (s *Store) ListSupportRequestEventsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.SupportRequestEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	events, err := s.readSupportRequestEventsLocked()
	if err != nil {
		return nil, err
	}
	out := make([]domain.SupportRequestEvent, 0)
	for _, event := range events {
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

// appendOperatorAuditLocked appends the audit line while the caller holds supportMu.
func (s *Store) appendOperatorAuditLocked(event domain.OperatorAuditEvent) error {
	if event.ID == "" {
		return fmt.Errorf("local support: audit id is required")
	}
	data, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("local support: encode audit: %w", err)
	}
	f, err := os.OpenFile(s.supportAuditPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("local support: open audit: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("local support: append audit: %w", err)
	}
	return f.Sync()
}

// AppendOperatorAudit appends exactly one JSON line to an append-only file. The local
// store exposes no update/delete operation for audit rows.
// ListOperatorAuditForUser returns append-only audit rows whose subject is owned by
// the user. Used by the owner data export; no content is added or removed here.
func (s *Store) ListOperatorAuditForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.OperatorAuditEvent, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	events, _, err := s.ListOperatorAudit(ctx, 100000, "")
	if err != nil {
		return nil, err
	}
	out := make([]domain.OperatorAuditEvent, 0)
	for _, event := range events {
		if event.SubjectType == "" || event.SubjectID == "" {
			continue
		}
		owner, err := s.ResolveSupportSubjectOwner(ctx, event.SubjectType, event.SubjectID)
		if err != nil {
			continue
		}
		if owner != userID {
			continue
		}
		out = append(out, event)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

func (s *Store) AppendOperatorAudit(ctx context.Context, event domain.OperatorAuditEvent) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.supportMu.Lock()
	defer s.supportMu.Unlock()
	return s.appendOperatorAuditLocked(event)
}

func (s *Store) ListOperatorAudit(ctx context.Context, limit int, cursor string) ([]domain.OperatorAuditEvent, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", err
	}
	if limit <= 0 {
		limit = 50
	}
	s.supportMu.RLock()
	defer s.supportMu.RUnlock()
	f, err := os.Open(s.supportAuditPath())
	if err != nil {
		if os.IsNotExist(err) {
			return []domain.OperatorAuditEvent{}, "", nil
		}
		return nil, "", fmt.Errorf("local support: open audit: %w", err)
	}
	defer func() { _ = f.Close() }()
	events := make([]domain.OperatorAuditEvent, 0)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event domain.OperatorAuditEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return nil, "", fmt.Errorf("local support: decode audit: %w", err)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		return nil, "", err
	}
	sort.Slice(events, func(i, j int) bool {
		if !events[i].OccurredAt.Equal(events[j].OccurredAt) {
			return events[i].OccurredAt.After(events[j].OccurredAt)
		}
		return events[i].ID > events[j].ID
	})
	start := 0
	if cursor != "" {
		cursorTime, cursorID, ok := parseAuditCursor(cursor)
		if !ok {
			return nil, "", ports.ErrInvalidInput
		}
		for i, event := range events {
			if event.OccurredAt.Before(cursorTime) || (event.OccurredAt.Equal(cursorTime) && event.ID < cursorID) {
				start = i
				break
			}
			start = i + 1
		}
	}
	if start >= len(events) {
		return []domain.OperatorAuditEvent{}, "", nil
	}
	end := start + limit
	next := ""
	if end < len(events) {
		last := events[end-1]
		next = fmt.Sprintf("%d:%s", last.OccurredAt.UnixNano(), last.ID)
	} else {
		end = len(events)
	}
	return append([]domain.OperatorAuditEvent(nil), events[start:end]...), next, nil
}

func parseAuditCursor(cursor string) (time.Time, string, bool) {
	i := strings.Index(cursor, ":")
	if i <= 0 {
		return time.Time{}, "", false
	}
	nanos, err := strconv.ParseInt(cursor[:i], 10, 64)
	if err != nil {
		return time.Time{}, "", false
	}
	return time.Unix(0, nanos).UTC(), cursor[i+1:], true
}
