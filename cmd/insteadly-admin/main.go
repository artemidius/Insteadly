// Command insteadly-admin is the operator-only account role CLI. It seeds the first admin
// through an explicit bootstrap action and lets an active admin grant the role by email or
// user id afterwards. It is not mounted in the HTTP app, requires an explicit actor and
// reason, never creates identities and never prints credentials.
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
	"github.com/artemidius/insteadly/internal/core/admin"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-admin:", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || args[0] != "grant" {
		return errors.New("usage: insteadly-admin grant (-email <email> | -user <id>) -actor <id|label> -reason <text> [-bootstrap]")
	}
	fs := flag.NewFlagSet("grant", flag.ContinueOnError)
	fs.SetOutput(stderr)
	email := fs.String("email", "", "target account email (required unless -user)")
	user := fs.String("user", "", "target user id (required unless -email)")
	actor := fs.String("actor", "", "active admin user id, or an operator label with -bootstrap (required)")
	reason := fs.String("reason", "", "explicit operator reason (required)")
	bootstrap := fs.Bool("bootstrap", false, "allow only when no eligible admin exists")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	emailValue := strings.TrimSpace(*email)
	userValue := strings.TrimSpace(*user)
	actorValue := strings.TrimSpace(*actor)
	reasonValue := strings.TrimSpace(*reason)
	if (emailValue == "") == (userValue == "") {
		return errors.New("specify exactly one of -email or -user")
	}
	if actorValue == "" || reasonValue == "" {
		return errors.New("-actor and -reason are required")
	}
	svc, users, closer, err := openService()
	if err != nil {
		return err
	}
	defer func() { _ = closer.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	targetID := domain.UserID(userValue)
	if emailValue != "" {
		account, err := users.GetUserByEmail(ctx, emailValue)
		if err != nil {
			if errors.Is(err, ports.ErrNotFound) {
				return errors.New("no account exists for that email; the owner must sign in first")
			}
			return err
		}
		targetID = account.ID
	}
	if err := svc.GrantFromCLI(ctx, targetID, domain.UserID(actorValue), actorValue, reasonValue, *bootstrap); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "admin %s role=admin\n", targetID)
	return nil
}

func openService() (*admin.Service, ports.AuthStore, io.Closer, error) {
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
		return &admin.Service{Store: store, Users: store}, store, nopCloser{}, nil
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
		return &admin.Service{Store: store, Users: store}, store, store, nil
	default:
		return nil, nil, nil, fmt.Errorf("unsupported storage provider %q", cfg.Storage.Provider)
	}
}

type nopCloser struct{}

func (nopCloser) Close() error { return nil }
