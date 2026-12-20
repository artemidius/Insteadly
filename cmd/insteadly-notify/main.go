// Command insteadly-notify is the operator-only Stage 5A notification CLI. It reports
// PII-free outbox status and can cancel queued email for one user (actor/reason
// required). It never sends to an arbitrary address and never prints recipients or
// message bodies.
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

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-notify:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: insteadly-notify <status|cancel> [flags]")
	}
	switch args[0] {
	case "status":
		return runStatus(stdout, stderr)
	case "cancel":
		return runCancel(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func openStore() (ports.NotificationStore, ports.SupportStore, io.Closer, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("configuration: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	switch cfg.Storage.Provider {
	case "local":
		store, err := local.New(cfg.Storage.Local.Dir)
		if err != nil {
			return nil, nil, nil, err
		}
		return store, store, nopCloser{}, nil
	case "postgres":
		store, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return nil, nil, nil, err
		}
		if cfg.Environment == "production" {
			if err := store.VerifyProductionReady(ctx); err != nil {
				_ = store.Close()
				return nil, nil, nil, err
			}
		} else if err := store.Migrate(ctx); err != nil {
			_ = store.Close()
			return nil, nil, nil, err
		}
		return store, store, store, nil
	default:
		return nil, nil, nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func runStatus(stdout, stderr io.Writer) error {
	if len(os.Args) > 2 {
		_ = stderr
	}
	store, _, closer, err := openStore()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	ctx := context.Background()
	counts, err := store.EmailOutboxCounts(ctx)
	if err != nil {
		return err
	}
	oldest, err := store.EmailOutboxOldest(ctx)
	if err != nil {
		return err
	}
	states := make([]string, 0, len(counts))
	for state := range counts {
		states = append(states, string(state))
	}
	sort.Strings(states)
	for _, state := range states {
		key := domain.EmailOutboxState(state)
		line := fmt.Sprintf("email state=%s count=%d", state, counts[key])
		if at, ok := oldest[key]; ok {
			line += " oldest=" + at.UTC().Format(time.RFC3339)
		}
		fmt.Fprintln(stdout, line)
	}
	return nil
}

func runCancel(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("cancel", stderr)
	user := fs.String("user", "", "owner user id (required)")
	actor := fs.String("actor", "", "operator actor id (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*user) == "" || strings.TrimSpace(*actor) == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("-user, -actor and -reason are required")
	}
	store, supportStore, closer, err := openStore()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	ctx := context.Background()
	now := time.Now().UTC()
	cancelled, err := store.CancelPendingEmailsForUser(ctx, domain.UserID(strings.TrimSpace(*user)), now)
	if err != nil {
		return err
	}
	if supportStore != nil {
		if err := supportStore.AppendOperatorAudit(ctx, domain.OperatorAuditEvent{
			ID: domain.NewOperatorAuditID(), OccurredAt: now, ActorKind: "operator",
			ActorUserID: domain.UserID(strings.TrimSpace(*actor)), Action: "notify.cancel",
			SubjectType: "user", SubjectID: strings.TrimSpace(*user), Outcome: "allowed",
			ReasonCode: "operator_cancel",
		}); err != nil {
			return err
		}
	}
	fmt.Fprintf(stdout, "cancelled=%d user=%s\n", cancelled, strings.TrimSpace(*user))
	return nil
}
