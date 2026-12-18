// Package firebase adapts the Firebase Admin SDK to ports.IdentityProvider. It is the
// only place that verifies provider ID tokens or deletes provider users. The normal
// suite uses the fake; no live credentials or signatures are exercised here.
package firebase

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	firebase "firebase.google.com/go/v4"
	"firebase.google.com/go/v4/auth"
	"google.golang.org/api/option"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Config is the server-only Admin SDK setup. CredentialsFile is optional; empty means
// Application Default Credentials. It is never logged.
type Config struct {
	ProjectID       string
	CredentialsFile string
}

type adapter struct {
	client *auth.Client
}

var _ ports.IdentityProvider = (*adapter)(nil)

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// New builds the Admin SDK app and auth client. Normal tests never call this with live
// credentials.
func New(ctx context.Context, cfg Config) (ports.IdentityProvider, error) {
	projectID := strings.TrimSpace(cfg.ProjectID)
	if projectID == "" {
		return nil, fmt.Errorf("firebase identity: project id is required")
	}
	opts := make([]option.ClientOption, 0, 1)
	if path := strings.TrimSpace(cfg.CredentialsFile); path != "" {
		// The configured file is a service-account JSON. The typed option avoids the
		// deprecated untyped credential loaders; path and contents are never logged.
		opts = append(opts, option.WithAuthCredentialsFile(option.ServiceAccount, path))
	}
	app, err := firebase.NewApp(ctx, &firebase.Config{ProjectID: projectID}, opts...)
	if err != nil {
		return nil, fmt.Errorf("firebase identity: initialize admin app")
	}
	client, err := app.Auth(ctx)
	if err != nil {
		return nil, fmt.Errorf("firebase identity: initialize auth client")
	}
	return &adapter{client: client}, nil
}

// VerifyIDToken verifies signature, issuer, audience, expiry, revocation and disabled
// state through the Admin SDK, then maps claims to the provider-neutral identity.
func (a *adapter) VerifyIDToken(ctx context.Context, rawIDToken string) (domain.VerifiedIdentity, error) {
	if strings.TrimSpace(rawIDToken) == "" {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	token, err := a.client.VerifyIDTokenAndCheckRevoked(ctx, rawIDToken)
	if err != nil {
		if auth.IsIDTokenInvalid(err) {
			return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
		}
		return domain.VerifiedIdentity{}, ports.ErrIdentityProviderUnavailable
	}
	return mapToken(token)
}

// DeleteUser deletes the Firebase user. A missing user is success for this workflow.
func (a *adapter) DeleteUser(ctx context.Context, uid string) error {
	if strings.TrimSpace(uid) == "" {
		return nil
	}
	if err := a.client.DeleteUser(ctx, uid); err != nil {
		if auth.IsUserNotFound(err) {
			return nil
		}
		return ports.ErrIdentityProviderUnavailable
	}
	return nil
}

// mapToken extracts the only identity fields this stage trusts. It never includes the
// raw token or claim map in an error.
func mapToken(token *auth.Token) (domain.VerifiedIdentity, error) {
	if token == nil || strings.TrimSpace(token.UID) == "" {
		return domain.VerifiedIdentity{}, ports.ErrIdentityIncomplete
	}
	identity := domain.VerifiedIdentity{
		UID:            token.UID,
		SignInProvider: token.Firebase.SignInProvider,
	}
	email, ok := claimString(token.Claims, "email")
	if !ok || strings.TrimSpace(email) == "" {
		return domain.VerifiedIdentity{}, ports.ErrIdentityIncomplete
	}
	identity.Email = email
	emailVerified, ok := claimBool(token.Claims, "email_verified")
	if !ok {
		return domain.VerifiedIdentity{}, ports.ErrIdentityIncomplete
	}
	identity.EmailVerified = emailVerified
	if phone, ok := claimString(token.Claims, "phone_number"); ok && phone != "" {
		if !e164.MatchString(phone) {
			return domain.VerifiedIdentity{}, ports.ErrIdentityIncomplete
		}
		identity.PhoneNumber = phone
	}
	identity.AuthTime = unixTime(token.AuthTime)
	identity.IssuedAt = unixTime(token.IssuedAt)
	identity.ExpiresAt = unixTime(token.Expires)
	if identity.ExpiresAt.IsZero() {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	return identity, nil
}

func claimString(claims map[string]interface{}, key string) (string, bool) {
	value, ok := claims[key]
	if !ok {
		return "", false
	}
	s, ok := value.(string)
	return s, ok
}

func claimBool(claims map[string]interface{}, key string) (bool, bool) {
	value, ok := claims[key]
	if !ok {
		return false, false
	}
	b, ok := value.(bool)
	return b, ok
}

func unixTime(seconds int64) (t time.Time) {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0).UTC()
}
