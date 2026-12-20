// Command insteadly-support is the operator-only Stage 5A support CLI. It manages the DB
// staff allowlist and just-in-time grants. It uses direct store/DB access, is not mounted
// in the HTTP app, requires explicit actor/reason, enforces no self-grant and the TTL
// ceiling, and never prints health/card/transcript content or secrets.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-support:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: insteadly-support <operator add|operator revoke|grant create|grant revoke|grant list|request list|request intake|request status|restrict|release|audit list> [flags]")
	}
	switch args[0] {
	case "operator":
		if len(args) < 2 {
			return errors.New("usage: insteadly-support operator <add|revoke> [flags]")
		}
		switch args[1] {
		case "add":
			return runOperatorAdd(args[2:], stdout, stderr)
		case "revoke":
			return runOperatorRevoke(args[2:], stdout, stderr)
		default:
			return fmt.Errorf("unknown operator subcommand %q", args[1])
		}
	case "grant":
		if len(args) < 2 {
			return errors.New("usage: insteadly-support grant <create|revoke|list> [flags]")
		}
		switch args[1] {
		case "create":
			return runGrantCreate(args[2:], stdout, stderr)
		case "revoke":
			return runGrantRevoke(args[2:], stdout, stderr)
		case "list":
			return runGrantList(args[2:], stdout, stderr)
		default:
			return fmt.Errorf("unknown grant subcommand %q", args[1])
		}
	case "request":
		if len(args) < 2 {
			return errors.New("usage: insteadly-support request <list|intake|status> [flags]")
		}
		switch args[1] {
		case "list":
			return runRequestList(args[2:], stdout, stderr)
		case "intake":
			return runRequestIntake(args[2:], stdout, stderr)
		case "status":
			return runRequestStatus(args[2:], stdout, stderr)
		default:
			return fmt.Errorf("unknown request subcommand %q", args[1])
		}
	case "restrict":
		return runRestrict(args[1:], stdout, stderr)
	case "release":
		return runRelease(args[1:], stdout, stderr)
	case "audit":
		if len(args) < 2 || args[1] != "list" {
			return errors.New("usage: insteadly-support audit list [flags]")
		}
		return runAuditList(args[2:], stdout, stderr)
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func openService() (*support.Service, io.Closer, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("configuration: %w", err)
	}
	if cfg.Support.MaxGrantTTL <= 0 || cfg.Support.MaxGrantTTL > support.HardMaxGrantTTL {
		return nil, nil, errors.New("support grant TTL ceiling must be positive and at most 24h")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var (
		store ports.SupportStore
		users ports.AuthStore
	)
	switch cfg.Storage.Provider {
	case "local":
		localStore, err := local.New(cfg.Storage.Local.Dir)
		if err != nil {
			return nil, nil, err
		}
		store, users = localStore, localStore
		return &support.Service{Store: store, Users: users, Restrictions: localStore, MaxGrantTTL: cfg.Support.MaxGrantTTL}, nopCloser{}, nil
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
		return &support.Service{Store: pg, Users: pg, Restrictions: pg, MaxGrantTTL: cfg.Support.MaxGrantTTL}, pg, nil
	default:
		return nil, nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func runOperatorAdd(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("operator add", stderr)
	user := fs.String("user", "", "target user id (required)")
	role := fs.String("role", "", "support_agent or privacy_admin (required)")
	actor := fs.String("actor", "", "authorized privacy-admin actor id (required unless -bootstrap)")
	reason := fs.String("reason", "", "audit reason (required)")
	bootstrap := fs.Bool("bootstrap", false, "allow only the first privacy admin when no operators exist")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	if err := svc.AddOperator(context.Background(), support.OperatorInput{
		ActorID: domain.UserID(strings.TrimSpace(*actor)), TargetID: domain.UserID(strings.TrimSpace(*user)),
		Role: strings.TrimSpace(*role), Actor: strings.TrimSpace(*actor), Reason: strings.TrimSpace(*reason),
		Bootstrap: *bootstrap,
	}); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "operator %s role=%s status=active\n", strings.TrimSpace(*user), strings.TrimSpace(*role))
	return nil
}

func runOperatorRevoke(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("operator revoke", stderr)
	user := fs.String("user", "", "target user id (required)")
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	if err := svc.RevokeOperator(context.Background(), domain.UserID(strings.TrimSpace(*actor)),
		domain.UserID(strings.TrimSpace(*user)), strings.TrimSpace(*actor), strings.TrimSpace(*reason)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "operator %s status=revoked\n", strings.TrimSpace(*user))
	return nil
}

func runGrantCreate(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("grant create", stderr)
	operator := fs.String("operator", "", "grantee staff user id (required, must differ from actor)")
	subjectType := fs.String("subject-type", "", "call_request, purchase or credit_lot (required)")
	subject := fs.String("subject", "", "subject id (required)")
	scope := fs.String("scope", "", "metadata, transcript or credits (required)")
	ticket := fs.String("ticket", "", "ticket reference (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	expires := fs.String("expires-at", "", "explicit expiry RFC3339 instant (required)")
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	expiry, err := time.Parse(time.RFC3339, strings.TrimSpace(*expires))
	if err != nil {
		return errors.New("-expires-at must be an RFC3339 instant")
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	grant, err := svc.CreateGrant(context.Background(), support.GrantInput{
		ActorID: domain.UserID(strings.TrimSpace(*actor)), OperatorID: domain.UserID(strings.TrimSpace(*operator)),
		SubjectType: strings.TrimSpace(*subjectType), SubjectID: strings.TrimSpace(*subject),
		Scope: strings.TrimSpace(*scope), TicketRef: strings.TrimSpace(*ticket), Reason: strings.TrimSpace(*reason),
		ExpiresAt: expiry.UTC(),
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "grant %s operator=%s subject_type=%s subject=%s scope=%s expires_at=%s\n",
		grant.ID, grant.OperatorUserID, grant.SubjectType, grant.SubjectID, grant.Scope, grant.ExpiresAt.Format(time.RFC3339))
	return nil
}

func runGrantRevoke(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("grant revoke", stderr)
	grantID := fs.String("grant", "", "grant id (required)")
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	if err := svc.RevokeGrant(context.Background(), domain.UserID(strings.TrimSpace(*actor)),
		strings.TrimSpace(*grantID), strings.TrimSpace(*actor), strings.TrimSpace(*reason)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "grant %s revoked\n", strings.TrimSpace(*grantID))
	return nil
}

func runGrantList(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("grant list", stderr)
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	grants, err := svc.ListGrants(context.Background(), domain.UserID(strings.TrimSpace(*actor)))
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, grant := range grants {
		status := "active"
		if grant.RevokedAt != nil {
			status = "revoked"
		} else if !grant.ExpiresAt.After(now) {
			status = "expired"
		}
		fmt.Fprintf(stdout, "grant=%s operator=%s subject_type=%s subject=%s scope=%s expires_at=%s status=%s\n",
			grant.ID, grant.OperatorUserID, grant.SubjectType, grant.SubjectID, grant.Scope,
			grant.ExpiresAt.Format(time.RFC3339), status)
	}
	return nil
}

func runRequestList(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("request list", stderr)
	actor := fs.String("actor", "", "active operator user id (required)")
	limit := fs.Int("limit", 50, "max rows (1..100)")
	cursor := fs.String("cursor", "", "optional pagination cursor")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	requests, next, err := svc.Queue(context.Background(), domain.UserID(strings.TrimSpace(*actor)), *limit, strings.TrimSpace(*cursor))
	if err != nil {
		return err
	}
	for _, request := range requests {
		fmt.Fprintf(stdout, "request=%s receipt=%s category=%s status=%s source=%s has_message=%t created_at=%s\n",
			request.ID, request.ReceiptReference, request.Category, request.Status, request.Source,
			request.HasMessage, request.CreatedAt.Format(time.RFC3339))
	}
	if next != "" {
		fmt.Fprintf(stdout, "next_cursor=%s\n", next)
	}
	return nil
}

func readSupportMessageFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 16<<10+1))
	if err != nil {
		return "", err
	}
	if len(data) > 16<<10 {
		return "", errors.New("message file is too large")
	}
	return string(data), nil
}

func runRequestIntake(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("request intake", stderr)
	user := fs.String("user", "", "owner user id (required)")
	category := fs.String("category", "", "account, call, credits, technical, privacy or other (required)")
	message := fs.String("message", "", "optional bounded message (prefer -message-file)")
	messageFile := fs.String("message-file", "", "optional file containing the message")
	source := fs.String("source", "", "request channel: email or post (required)")
	evidence := fs.String("evidence", "", "operator evidence reference (required)")
	idem := fs.String("idempotency-key", "", "unique idempotency key (required)")
	actor := fs.String("actor", "", "active operator user id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*message) != "" && strings.TrimSpace(*messageFile) != "" {
		return errors.New("-message and -message-file are mutually exclusive")
	}
	body := *message
	if strings.TrimSpace(*messageFile) != "" {
		loaded, err := readSupportMessageFile(strings.TrimSpace(*messageFile))
		if err != nil {
			return fmt.Errorf("message file: %w", err)
		}
		body = loaded
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	request, duplicate, err := svc.RecordOperatorRequest(context.Background(), support.OperatorRequestInput{
		ActorID: domain.UserID(strings.TrimSpace(*actor)), UserID: domain.UserID(strings.TrimSpace(*user)),
		Category: strings.TrimSpace(*category), Message: body, Source: strings.TrimSpace(*source),
		Evidence: strings.TrimSpace(*evidence), IdempotencyKey: strings.TrimSpace(*idem),
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "request=%s receipt=%s category=%s status=%s source=%s duplicate=%t\n",
		request.ID, request.ReceiptReference, request.Category, request.Status, request.Source, duplicate)
	return nil
}

func runRequestStatus(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("request status", stderr)
	requestID := fs.String("request", "", "support request id (required)")
	status := fs.String("status", "", "under_review, resolved or closed (required)")
	reasonCode := fs.String("reason-code", "", "safe reason code (required)")
	actor := fs.String("actor", "", "active operator user id (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	request, err := svc.UpdateRequestStatus(context.Background(), support.RequestStatusInput{
		ActorID: domain.UserID(strings.TrimSpace(*actor)), RequestID: strings.TrimSpace(*requestID),
		Status: strings.TrimSpace(*status), ReasonCode: strings.TrimSpace(*reasonCode),
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "request=%s status=%s reason_code=%s\n",
		request.ID, request.Status, request.LastReasonCode)
	return nil
}

func runRestrict(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("restrict", stderr)
	user := fs.String("user", "", "target user id (required)")
	scope := fs.String("scope", "", "calls or checkout (required)")
	reasonCode := fs.String("reason-code", "", "safe reason code (required)")
	ticket := fs.String("ticket", "", "ticket reference (required)")
	until := fs.String("until", "", "optional RFC3339 expiry")
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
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
	restriction, err := svc.Restrict(context.Background(), support.RestrictionInput{
		ActorID: domain.UserID(strings.TrimSpace(*actor)), TargetID: domain.UserID(strings.TrimSpace(*user)),
		Scope: strings.TrimSpace(*scope), ReasonCode: strings.TrimSpace(*reasonCode),
		TicketRef: strings.TrimSpace(*ticket), Actor: strings.TrimSpace(*actor),
		Reason: strings.TrimSpace(*reason), ExpiresAt: expires,
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "restriction user=%s scope=%s reason_code=%s status=active\n",
		restriction.UserID, restriction.Scope, restriction.ReasonCode)
	return nil
}

func runRelease(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("release", stderr)
	user := fs.String("user", "", "target user id (required)")
	scope := fs.String("scope", "", "calls or checkout (required)")
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	if err := svc.ReleaseRestriction(context.Background(), domain.UserID(strings.TrimSpace(*actor)),
		domain.UserID(strings.TrimSpace(*user)), strings.TrimSpace(*scope),
		strings.TrimSpace(*actor), strings.TrimSpace(*reason)); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "restriction user=%s scope=%s status=released\n",
		strings.TrimSpace(*user), strings.TrimSpace(*scope))
	return nil
}

func runAuditList(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("audit list", stderr)
	actor := fs.String("actor", "", "active privacy-admin actor id (required)")
	limit := fs.Int("limit", 50, "max rows")
	if err := fs.Parse(args); err != nil {
		return err
	}
	svc, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	events, _, err := svc.Audit(context.Background(), domain.UserID(strings.TrimSpace(*actor)), *limit, "")
	if err != nil {
		return err
	}
	for _, event := range events {
		fmt.Fprintf(stdout, "audit=%s occurred_at=%s actor_role=%s action=%s subject_type=%s subject=%s outcome=%s reason_code=%s\n",
			event.ID, event.OccurredAt.Format(time.RFC3339), event.ActorRole, event.Action,
			event.SubjectType, event.SubjectID, event.Outcome, event.ReasonCode)
	}
	return nil
}
