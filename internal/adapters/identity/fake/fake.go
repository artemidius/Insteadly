// Package fake is a test-only ports.IdentityProvider. It is imported only by tests and
// the browser fixture server; no production configuration can select it.
package fake

import (
	"context"
	"sync"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Fake is an in-memory token -> verified identity map with opt-in failures.
type Fake struct {
	mu         sync.Mutex
	tokens     map[string]domain.VerifiedIdentity
	tokenErrs  map[string]error
	verifyErr  error
	deleteErr  error
	deleted    []string
	deleteCall []string
	resolver   func(string) (domain.VerifiedIdentity, error)
}

// New returns an empty fake provider.
func New() *Fake {
	return &Fake{
		tokens:    make(map[string]domain.VerifiedIdentity),
		tokenErrs: make(map[string]error),
	}
}

// AddToken maps an opaque test token to verified claims.
func (f *Fake) AddToken(token string, identity domain.VerifiedIdentity) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tokens[token] = identity
	delete(f.tokenErrs, token)
}

// SetTokenError makes one token fail with a chosen sentinel (revoked, disabled, etc.).
func (f *Fake) SetTokenError(token string, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tokens, token)
	f.tokenErrs[token] = err
}

// SetTokenResolver adds a test-only dynamic resolver checked after the token map. The
// browser E2E fixture uses it for opaque tokens minted by its test HTTP mock; no
// production configuration can select it.
func (f *Fake) SetTokenResolver(resolver func(string) (domain.VerifiedIdentity, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolver = resolver
}

// SetVerifyError is a provider-wide outage.
func (f *Fake) SetVerifyError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.verifyErr = err
}

// SetDeleteError makes DeleteUser fail with the supplied error.
func (f *Fake) SetDeleteError(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteErr = err
}

// DeletedUIDs returns successful DeleteUser calls.
func (f *Fake) DeletedUIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleted...)
}

// DeleteCalls returns every DeleteUser attempt.
func (f *Fake) DeleteCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.deleteCall...)
}

// VerifyIDToken resolves only known fake tokens.
func (f *Fake) VerifyIDToken(_ context.Context, rawIDToken string) (domain.VerifiedIdentity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.verifyErr != nil {
		return domain.VerifiedIdentity{}, f.verifyErr
	}
	if err, ok := f.tokenErrs[rawIDToken]; ok {
		return domain.VerifiedIdentity{}, err
	}
	identity, ok := f.tokens[rawIDToken]
	if ok {
		return identity, nil
	}
	if f.resolver != nil {
		return f.resolver(rawIDToken)
	}
	return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
}

// DeleteUser records attempts and can fail. Missing users are not modelled as errors.
func (f *Fake) DeleteUser(_ context.Context, uid string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCall = append(f.deleteCall, uid)
	if f.deleteErr != nil {
		return f.deleteErr
	}
	f.deleted = append(f.deleted, uid)
	return nil
}
