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
		return errors.New("usage: insteadly-support <operator add|operator revoke|grant create|grant revoke|grant list> [flags]")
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
		return &support.Service{Store: store, Users: users, MaxGrantTTL: cfg.Support.MaxGrantTTL}, nopCloser{}, nil
	case "postgres":
		pg, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return nil, nil, err
		}
		if err := pg.Migrate(ctx); err != nil {
			_ = pg.Close()
			return nil, nil, err
		}
		return &support.Service{Store: pg, Users: pg, MaxGrantTTL: cfg.Support.MaxGrantTTL}, pg, nil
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
