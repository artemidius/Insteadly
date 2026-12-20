// Command insteadly-calls is the operator-only Stage 4A dialing switch CLI. It uses
// direct store access, is not mounted in the HTTP app, and requires explicit actor and
// reason. It never prints secrets, phone numbers or health data.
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
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-calls:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: insteadly-calls <status|enable|disable|cancel-active> [flags]")
	}
	switch args[0] {
	case "status":
		return runStatus(stdout)
	case "enable":
		return runSet(args[1:], stdout, stderr, true, false)
	case "disable":
		return runSet(args[1:], stdout, stderr, false, false)
	case "cancel-active":
		return runSet(args[1:], stdout, stderr, false, true)
	default:
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func openStore(ctx context.Context, cfg config.Config) (ports.CallStore, io.Closer, error) {
	switch cfg.Storage.Provider {
	case "local":
		store, err := local.New(cfg.Storage.Local.Dir)
		if err != nil {
			return nil, nil, err
		}
		return store.CallStore(), nopCloser{}, nil
	case "postgres":
		store, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return nil, nil, err
		}
		if cfg.Environment == "production" {
			if err := store.VerifyProductionReady(ctx); err != nil {
				_ = store.Close()
				return nil, nil, err
			}
		} else if err := store.Migrate(ctx); err != nil {
			_ = store.Close()
			return nil, nil, err
		}
		return store.CallStore(), store, nil
	default:
		return nil, nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }

func loadConfig() (config.Config, error) {
	cfg, err := config.Load()
	if err != nil {
		return config.Config{}, fmt.Errorf("configuration: %w", err)
	}
	return cfg, nil
}

func runStatus(stdout io.Writer) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, closer, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closer.Close()
	control, err := store.ReadCallControl(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "dialing_enabled=%t cancel_active=%t actor=%s reason=%s updated_at=%s\n",
		control.DialingEnabled, control.CancelActive, control.Actor, control.Reason,
		control.UpdatedAt.UTC().Format(time.RFC3339))
	return nil
}

func runSet(args []string, stdout, stderr io.Writer, enableDialing, cancelActive bool) error {
	fs := flag.NewFlagSet("insteadly-calls", flag.ContinueOnError)
	fs.SetOutput(stderr)
	actor := fs.String("actor", "", "operator actor (required)")
	reason := fs.String("reason", "", "audit reason (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*actor) == "" || strings.TrimSpace(*reason) == "" {
		return errors.New("-actor and -reason are required")
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	store, closer, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	defer closer.Close()
	control := domain.CallControl{
		DialingEnabled: enableDialing, CancelActive: cancelActive,
		Actor: strings.TrimSpace(*actor), Reason: strings.TrimSpace(*reason),
		UpdatedAt: time.Now().UTC(),
	}
	if err := store.WriteCallControl(ctx, control); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "call control updated: dialing_enabled=%t cancel_active=%t\n",
		control.DialingEnabled, control.CancelActive)
	return nil
}
