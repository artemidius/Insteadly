// Command insteadly-retention is the Stage 5B operator-only retention CLI. It defaults
// to dry-run planning, requires explicit apply/actor/reason for mutations, honors
// legal holds and prints only safe counts/state (never content or secrets).
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
	"github.com/artemidius/insteadly/internal/publicsite"
)

// Test seams for the operator CLI. Production uses the real environment, public legal
// content and 7A gate; tests substitute synthetic final legal state and a local-store
// production config to exercise the approved retention gate path without a host.
var (
	loadRetentionConfig         = config.Load
	validateRetentionLegal      = func(site *publicsite.Site) error { return site.ValidateProductionLegal() }
	finalRetentionLegalDocument = func(site *publicsite.Site, locale, id string) publicsite.LegalDocumentStatus {
		return site.FinalLegalDocument(locale, id)
	}
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-retention:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: insteadly-retention <plan|run|hold add|hold list|hold release|deletion status> [flags]")
	}
	switch args[0] {
	case "plan":
		return runPlan(args[1:], stdout, stderr)
	case "run":
		return runRun(args[1:], stdout, stderr)
	case "hold":
		if len(args) < 2 {
			return errors.New("usage: insteadly-retention hold <add|list|release> [flags]")
		}
		switch args[1] {
		case "add":
			return runHoldAdd(args[2:], stdout, stderr)
		case "list":
			return runHoldList(args[2:], stdout, stderr)
		case "release":
			return runHoldRelease(args[2:], stdout, stderr)
		default:
			return fmt.Errorf("unknown hold subcommand %q", args[1])
		}
	case "deletion":
		if len(args) < 2 || args[1] != "status" {
			return errors.New("usage: insteadly-retention deletion status --user <id>")
		}
		return runDeletionStatus(args[2:], stdout, stderr)
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func openService() (*dataprivacy.Service, io.Closer, error) {
	cfg, err := loadRetentionConfig()
	if err != nil {
		return nil, nil, fmt.Errorf("configuration: %w", err)
	}
	if strings.TrimSpace(cfg.Retention.PolicyFile) == "" {
		return nil, nil, errors.New("retention policy file is required (INSTEADLY_RETENTION_POLICY_FILE)")
	}
	policy, err := dataprivacy.LoadPolicy(cfg.Retention.PolicyFile)
	if err != nil {
		return nil, nil, err
	}
	var gate *dataprivacy.ProductionGate
	if cfg.Environment == "production" {
		if strings.TrimSpace(cfg.Retention.ApprovalFile) == "" {
			return nil, nil, errors.New("retention approval file is required in production (INSTEADLY_RETENTION_APPROVAL_FILE)")
		}
		catalogue, err := catalogueembedded.New()
		if err != nil {
			return nil, nil, fmt.Errorf("retention legal gate: %w", err)
		}
		site, err := publicsite.New(cfg.PublicSite, catalogue)
		if err != nil {
			return nil, nil, fmt.Errorf("retention legal gate: %w", err)
		}
		if err := validateRetentionLegal(site); err != nil {
			return nil, nil, fmt.Errorf("retention legal gate: %w", err)
		}
		approval, err := dataprivacy.LoadApproval(cfg.Retention.ApprovalFile)
		if err != nil {
			return nil, nil, err
		}
		locale := site.DefaultLocaleCode()
		terms := finalRetentionLegalDocument(site, locale, "terms")
		privacy := finalRetentionLegalDocument(site, locale, "privacy")
		gate, err = dataprivacy.NewProductionGate(policy, approval, dataprivacy.LegalStatus{
			TermsVersion: terms.Version, PrivacyVersion: privacy.Version,
			TermsFinal: terms.Final, PrivacyFinal: privacy.Final,
		})
		if err != nil {
			return nil, nil, err
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	switch cfg.Storage.Provider {
	case "local":
		store, err := local.New(cfg.Storage.Local.Dir)
		if err != nil {
			return nil, nil, err
		}
		return &dataprivacy.Service{
			Store: store, Policy: policy, Gate: gate, Support: store,
			Authorizer: &support.Service{Store: store, Users: store}, Batch: cfg.Retention.Batch,
		}, nopCloser{}, nil
	case "postgres":
		pg, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return nil, nil, err
		}
		if cfg.Environment == "production" {
			if err := pg.VerifyProductionReady(ctx); err != nil {
				_ = pg.Close()
				return nil, nil, err
			}
		} else if err := pg.Migrate(ctx); err != nil {
			_ = pg.Close()
			return nil, nil, err
		}
		return &dataprivacy.Service{
			Store: pg, Policy: policy, Gate: gate, Support: pg,
			Authorizer: &support.Service{Store: pg, Users: pg}, Batch: cfg.Retention.Batch,
		}, pg, nil
	default:
		return nil, nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func runPlan(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("plan", stderr)
	user := fs.String("user", "", "optional user id scope")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	plan, err := svc.Plan(context.Background(), domain.UserID(strings.TrimSpace(*user)))
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "dry_run=true policy_version=%s\n", plan.PolicyVersion)
	for _, class := range plan.Classes {
		fmt.Fprintf(stdout, "class=%s action=%s candidates=%d held=%t\n",
			class.Class, class.Action, class.Candidates, class.Held)
	}
	return nil
}

func runRun(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("run", stderr)
	apply := fs.Bool("apply", false, "explicitly apply the retention plan")
	actor := fs.String("actor", "", "operator actor id (required with --apply)")
	reason := fs.String("reason", "", "operator reason (required with --apply)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !*apply {
		return errors.New("run is destructive; pass --apply with --actor and --reason")
	}
	if strings.TrimSpace(*actor) == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("--actor and --reason are required with --apply")
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	result, err := svc.RunRetention(context.Background(), strings.TrimSpace(*actor), strings.TrimSpace(*reason))
	if err != nil {
		return err
	}
	if !result.Claimed {
		fmt.Fprintln(stdout, "claimed=false state=another_worker_holds_lease")
		return nil
	}
	fmt.Fprintf(stdout, "claimed=true run_id=%s\n", result.RunID)
	keys := make([]string, 0, len(result.Counts))
	for class := range result.Counts {
		keys = append(keys, class)
	}
	sort.Strings(keys)
	for _, class := range keys {
		fmt.Fprintf(stdout, "class=%s deleted=%d\n", class, result.Counts[class])
	}
	return nil
}

func runHoldAdd(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("hold add", stderr)
	user := fs.String("user", "", "user id or * (required)")
	class := fs.String("class", "", "data class or * (required)")
	reasonCode := fs.String("reason-code", "", "safe reason code (required)")
	ticket := fs.String("ticket", "", "ticket reference (required)")
	until := fs.String("until", "", "optional RFC3339 expiry")
	actor := fs.String("actor", "", "operator actor id (required)")
	reason := fs.String("reason", "", "operator reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*actor) == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("--actor and --reason are required")
	}
	var expires *time.Time
	if strings.TrimSpace(*until) != "" {
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(*until))
		if err != nil {
			return errors.New("-until must be an RFC3339 instant")
		}
		expires = &t
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	hold, err := svc.AddHold(context.Background(), dataprivacy.HoldInput{
		UserID: strings.TrimSpace(*user), DataClass: strings.TrimSpace(*class),
		ReasonCode: strings.TrimSpace(*reasonCode), TicketRef: strings.TrimSpace(*ticket),
		Actor: strings.TrimSpace(*actor), ExpiresAt: expires,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "hold=%s user=%s class=%s reason_code=%s status=active\n",
		hold.ID, hold.UserID, hold.DataClass, hold.ReasonCode)
	return nil
}

func runHoldList(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("hold list", stderr)
	all := fs.Bool("all", false, "include released holds")
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	holds, err := svc.ListHolds(context.Background(), strings.TrimSpace(*actor), *all)
	if err != nil {
		return err
	}
	for _, hold := range holds {
		status := "active"
		if hold.ReleasedAt != nil {
			status = "released"
		} else if hold.ExpiresAt != nil && !hold.ExpiresAt.After(time.Now().UTC()) {
			status = "expired"
		}
		fmt.Fprintf(stdout, "hold=%s user=%s class=%s reason_code=%s ticket=%s status=%s\n",
			hold.ID, hold.UserID, hold.DataClass, hold.ReasonCode, hold.TicketRef, status)
	}
	return nil
}

func runHoldRelease(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("hold release", stderr)
	id := fs.String("id", "", "hold id (required)")
	actor := fs.String("actor", "", "operator actor id (required)")
	reason := fs.String("reason", "", "operator reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	if err := svc.ReleaseHold(context.Background(), strings.TrimSpace(*id),
		strings.TrimSpace(*actor), strings.TrimSpace(*reason)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "hold=%s status=released\n", strings.TrimSpace(*id))
	return nil
}

func runDeletionStatus(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("deletion status", stderr)
	user := fs.String("user", "", "user id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*user) == "" {
		return errors.New("--user is required")
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	req, steps, err := svc.DeletionStatus(context.Background(), domain.UserID(strings.TrimSpace(*user)))
	if err != nil {
		return err
	}
	identity := "pending"
	if req.IdentityDeletedAt != nil {
		identity = "completed"
	}
	fmt.Fprintf(stdout, "user=%s identity_deleted=%s data_state=%s data_completed=%t policy_version=%s attempts=%d\n",
		req.UserID, identity, req.DataState, req.DataCompletedAt != nil, req.PolicyVersion, req.DataAttempts)
	for _, step := range steps {
		fmt.Fprintf(stdout, "step=%s state=%s rows_deleted=%d rows_retained=%d error_class=%s\n",
			step.DataClass, step.State, step.RowsDeleted, step.RowsRetained, step.ErrorClass)
	}
	return nil
}

var _ = ports.ErrNotFound
