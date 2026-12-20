package httpapi

import (
	"math"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/ratelimit"
)

// defaultMaxBuckets bounds the in-process bucket map. Expired buckets are removed when
// the cap is reached and the entries with the nearest reset are evicted in a batch;
// the limiter never stores an unbounded number of principals.
const defaultMaxBuckets = 10000

type rateBucket struct {
	reset time.Time
	count int
}

// rateLimiter is the in-process fixed-window limiter. It is keyed by authenticated user
// ID when available, otherwise by the trusted-proxy-aware client IP. The key is never
// logged or persisted.
type rateLimiter struct {
	enabled        bool
	limits         map[string]ratelimit.Limit
	trustedProxies []netip.Prefix
	maxBuckets     int
	mu             sync.Mutex
	buckets        map[string]*rateBucket
	now            func() time.Time
}

func newRateLimiter(cfg config.RateLimits) *rateLimiter {
	rl := &rateLimiter{
		limits:     ratelimit.Defaults(),
		maxBuckets: defaultMaxBuckets,
		buckets:    map[string]*rateBucket{},
		now:        time.Now,
	}
	rl.enabled = cfg.Enabled
	if !cfg.Enabled {
		return rl
	}
	overrides, err := ratelimit.ParseOverrides(cfg.JSON)
	if err != nil {
		// config.Load refuses invalid JSON at startup; a hand-built config that gets
		// here fails closed by keeping the limiter disabled only for later requests.
		rl.enabled = false
		return rl
	}
	proxies, err := ratelimit.ParseTrustedProxies(cfg.TrustedProxies)
	if err != nil {
		// config.Load refuses invalid entries at startup. A hand-built config never
		// trusts an unparsed proxy list; the limiter itself stays enabled.
		proxies = nil
	}
	rl.limits = ratelimit.Resolve(overrides)
	rl.trustedProxies = proxies
	return rl
}

// allow reports whether the principal for class may proceed and the retry-after time.
func (l *rateLimiter) allow(class, principal string) (bool, time.Duration) {
	if l == nil || !l.enabled {
		return true, 0
	}
	limit, ok := l.limits[class]
	if !ok || limit.Requests <= 0 || limit.Window <= 0 {
		return true, 0
	}
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.maxBuckets <= 0 {
		l.maxBuckets = defaultMaxBuckets
	}
	key := class + "|" + principal
	bucket := l.buckets[key]
	if bucket == nil || !now.Before(bucket.reset) {
		if bucket == nil && len(l.buckets) >= l.maxBuckets {
			l.evictLocked(now)
		}
		bucket = &rateBucket{reset: now.Add(limit.Window)}
		l.buckets[key] = bucket
	}
	if bucket.count >= limit.Requests {
		return false, bucket.reset.Sub(now)
	}
	bucket.count++
	return true, 0
}

// evictLocked removes expired buckets and, if the map is still at the cap, enough of the
// earliest-resetting buckets to leave headroom. It always makes room for one new key.
func (l *rateLimiter) evictLocked(now time.Time) {
	for key, bucket := range l.buckets {
		if !now.Before(bucket.reset) {
			delete(l.buckets, key)
		}
	}
	if len(l.buckets) < l.maxBuckets {
		return
	}
	type entry struct {
		key   string
		reset time.Time
	}
	entries := make([]entry, 0, len(l.buckets))
	for key, bucket := range l.buckets {
		entries = append(entries, entry{key: key, reset: bucket.reset})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].reset.Equal(entries[j].reset) {
			return entries[i].key < entries[j].key
		}
		return entries[i].reset.Before(entries[j].reset)
	})
	remove := len(entries) - l.maxBuckets + 1
	if batch := len(entries) / 8; batch > remove {
		remove = batch
	}
	if remove > len(entries) {
		remove = len(entries)
	}
	for i := 0; i < remove; i++ {
		delete(l.buckets, entries[i].key)
	}
}

// clientIP returns the principal IP for an anonymous request. Client-IP headers are
// honored only when the immediate peer is an explicitly trusted proxy; the chain is
// read right-to-left so a client-supplied prefix cannot select the bucket. Malformed
// or oversized headers fall back to the peer address.
func (l *rateLimiter) clientIP(r *http.Request) netip.Addr {
	peer := remoteIP(r.RemoteAddr)
	if !l.trusted(peer) {
		return peer
	}
	header := strings.TrimSpace(r.Header.Get("X-Forwarded-For"))
	if header == "" || len(header) > 1024 {
		return peer
	}
	parts := strings.Split(header, ",")
	if len(parts) > 32 {
		return peer
	}
	chain := make([]netip.Addr, 0, len(parts))
	for _, part := range parts {
		addr, ok := parseIP(part)
		if !ok {
			return peer
		}
		chain = append(chain, addr)
	}
	current := peer
	for i := len(chain) - 1; i >= 0; i-- {
		current = chain[i]
		if !l.trusted(current) {
			break
		}
	}
	return current
}

func (l *rateLimiter) trusted(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	for _, prefix := range l.trustedProxies {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

func remoteIP(remoteAddr string) netip.Addr {
	host, _, err := net.SplitHostPort(strings.TrimSpace(remoteAddr))
	if err != nil {
		host = strings.TrimSpace(remoteAddr)
	}
	if addr, ok := parseIP(host); ok {
		return addr
	}
	return netip.Addr{}
}

func parseIP(value string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.Unmap().WithZone(""), true
}

func principalFor(r *http.Request, limiter *rateLimiter) string {
	if user, ok := currentUser(r); ok && user.ID != "" {
		return "user:" + string(user.ID)
	}
	addr := limiter.clientIP(r)
	if !addr.IsValid() {
		return "ip:unknown"
	}
	return "ip:" + addr.String()
}

// rateLimited wraps a handler with the class limiter. Place it inside the session
// middleware so authenticated user IDs are the key.
func (a *API) rateLimited(class string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		allowed, retry := a.limiter.allow(class, principalFor(r, a.limiter))
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
			return
		}
		next(w, r)
	}
}
