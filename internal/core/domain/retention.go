package domain

import "time"

// Data classes for the Stage 5B retention/deletion contract. The values are stable
// identifiers, not legal periods. "*" is only a hold wildcard.
const (
	DataClassTranscript        = "transcript"
	DataClassCallHealth        = "call_health"
	DataClassNotifications     = "notifications"
	DataClassEmailSuppressions = "email_suppressions"
	DataClassLegalAcceptances  = "legal_acceptances"
	DataClassDataRights        = "data_rights_records"
	DataClassSupportRequests   = "support_request"
	DataClassSupportAudit      = "support_audit"
	DataClassFinancial         = "financial_records"
	// DataClassIdentitySession is operational expiry-based cleanup (sessions and
	// identity-token uses). It has no policy period; expired rows are removed when the
	// reviewed retention job runs. Account deletion already revokes sessions in Stage 2.
	DataClassIdentitySession = "identity_session"
	DataClassWildcard        = "*"
)

// DataClasses is the fixed class order used for validation and processing.
var DataClasses = []string{
	DataClassTranscript, DataClassCallHealth, DataClassNotifications,
	DataClassEmailSuppressions, DataClassLegalAcceptances, DataClassDataRights,
	DataClassSupportRequests, DataClassSupportAudit, DataClassFinancial, DataClassIdentitySession,
}

// ValidDataClass reports whether class is a known class or the hold wildcard.
func ValidDataClass(class string) bool {
	if class == DataClassWildcard {
		return true
	}
	for _, c := range DataClasses {
		if c == class {
			return true
		}
	}
	return false
}

// Account deletion data lifecycle states. The Stage 2 identity deletion remains the
// entry point; these states only describe the later data-deletion job.
const (
	DeletionDataPending   = "pending"
	DeletionDataRunning   = "running"
	DeletionDataBlocked   = "blocked"
	DeletionDataCompleted = "completed"
)

// Account deletion step states.
const (
	DeletionStepPending  = "pending"
	DeletionStepRunning  = "running"
	DeletionStepDone     = "done"
	DeletionStepBlocked  = "blocked"
	DeletionStepRetained = "retained"
	DeletionStepFailed   = "failed"
)

// Retention hold lifecycle and run states.
const (
	RetentionRunRunning   = "running"
	RetentionRunCompleted = "completed"
	RetentionRunFailed    = "failed"
)

// RetentionHold blocks retention or account deletion for a user/data class. The user
// value may be "*" for an all-user hold.
type RetentionHold struct {
	ID         string     `json:"id"`
	UserID     string     `json:"user_id"`
	DataClass  string     `json:"data_class"`
	ReasonCode string     `json:"reason_code"`
	TicketRef  string     `json:"ticket_ref"`
	Actor      string     `json:"actor"`
	PlacedAt   time.Time  `json:"placed_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
	ReleasedBy string     `json:"released_by,omitempty"`
}

// Active reports whether the hold is unreleased and unexpired at now.
func (h RetentionHold) Active(now time.Time) bool {
	if h.ReleasedAt != nil {
		return false
	}
	return h.ExpiresAt == nil || h.ExpiresAt.After(now)
}

// AccountDeletionStep is the content-free proof row for one data class.
type AccountDeletionStep struct {
	UserID       UserID    `json:"-"`
	DataClass    string    `json:"data_class"`
	State        string    `json:"state"`
	RowsDeleted  int       `json:"rows_deleted"`
	RowsRetained int       `json:"rows_retained"`
	ErrorClass   string    `json:"error_class,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// RetentionRun records one bounded scheduled/manual retention pass. Counts are
// per-class row counts; no content is stored.
type RetentionRun struct {
	ID            string         `json:"id"`
	PolicyVersion string         `json:"policy_version"`
	StartedAt     time.Time      `json:"started_at"`
	CompletedAt   *time.Time     `json:"completed_at,omitempty"`
	DryRun        bool           `json:"dry_run"`
	State         string         `json:"state"`
	Counts        map[string]int `json:"counts,omitempty"`
	ErrorClass    string         `json:"error_class,omitempty"`
	Actor         string         `json:"actor"`
	Reason        string         `json:"reason,omitempty"`
}

// AccountDataExport is the content-free synchronous export audit row.
type AccountDataExport struct {
	ID            string         `json:"id"`
	UserID        UserID         `json:"-"`
	FormatVersion string         `json:"format_version"`
	RequestedAt   time.Time      `json:"requested_at"`
	CompletedAt   *time.Time     `json:"completed_at,omitempty"`
	ByteSize      int64          `json:"byte_size"`
	State         string         `json:"state"`
	ErrorClass    string         `json:"error_class,omitempty"`
	Counts        map[string]int `json:"counts,omitempty"`
}

// AccountRestriction is an audited, reversible per-user abuse containment rule.
type AccountRestriction struct {
	UserID     UserID     `json:"-"`
	Scope      string     `json:"scope"`
	ReasonCode string     `json:"reason_code"`
	TicketRef  string     `json:"ticket_ref"`
	Actor      string     `json:"actor"`
	CreatedAt  time.Time  `json:"created_at"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
	ReleasedBy string     `json:"released_by,omitempty"`
}

// Active reports whether the restriction applies at now.
func (r AccountRestriction) Active(now time.Time) bool {
	if r.ReleasedAt != nil {
		return false
	}
	return r.ExpiresAt == nil || r.ExpiresAt.After(now)
}

// NewRetentionHoldID returns a fresh opaque hold identifier.
func NewRetentionHoldID() string { return newID() }

// NewRetentionRunID returns a fresh opaque run identifier.
func NewRetentionRunID() string { return newID() }

// NewAccountDataExportID returns a fresh opaque export audit identifier.
func NewAccountDataExportID() string { return newID() }
