package calls

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

type activeRestrictionReader struct {
	found bool
	err   error
}

func (r activeRestrictionReader) FindActiveAccountRestriction(_ context.Context, _ domain.UserID, _ string, _ time.Time) (domain.AccountRestriction, bool, error) {
	if r.err != nil {
		return domain.AccountRestriction{}, false, r.err
	}
	return domain.AccountRestriction{Scope: "calls", ReasonCode: "abuse"}, r.found, nil
}

func TestDialingGateHonorsAuditedCallRestriction(t *testing.T) {
	svc := &Service{Restrictions: activeRestrictionReader{found: true}}
	_, failure, transient := svc.dialingGate(context.Background(), domain.CallRequest{UserID: "user-1"}, domain.CallCard{})
	if failure != "account_restricted" || !transient {
		t.Fatalf("failure=%q transient=%v", failure, transient)
	}
	svc.Restrictions = activeRestrictionReader{found: false, err: errors.New("store down")}
	_, failure, transient = svc.dialingGate(context.Background(), domain.CallRequest{UserID: "user-1"}, domain.CallCard{})
	if failure != "restriction_check_failed" || !transient {
		t.Fatalf("failure=%q transient=%v", failure, transient)
	}
}
