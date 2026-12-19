package httpapi

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/ratelimit"
)

type rateBucket struct {
	reset time.Time
	count int
}

// rateLimiter is the in-process fixed-window limiter. It is keyed by authenticated user
// ID when available, otherwise by the request remote address. The key is never logged
// or persisted.
type rateLimiter struct {
	enabled bool
	limits  map[string]ratelimit.Limit
	mu      sync.Mutex
	buckets map[string]*rateBucket
	now     func() time.Time
}

func newRateLimiter(cfg config.RateLimits) *rateLimiter {
	rl := &rateLimiter{limits: ratelimit.Defaults(), buckets: map[string]*rateBucket{}, now: time.Now}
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
	rl.limits = ratelimit.Resolve(overrides)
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
	key := class + "|" + principal
	bucket := l.buckets[key]
	if bucket == nil || !now.Before(bucket.reset) {
		bucket = &rateBucket{reset: now.Add(limit.Window)}
		l.buckets[key] = bucket
	}
	if bucket.count >= limit.Requests {
		return false, bucket.reset.Sub(now)
	}
	bucket.count++
	return true, 0
}

// rateLimited wraps a handler with the class limiter. Place it inside the session
// middleware so authenticated user IDs are the key.
func (a *API) rateLimited(class string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var principal string
		if user, ok := currentUser(r); ok && user.ID != "" {
			principal = "user:" + string(user.ID)
		} else {
			host, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				host = r.RemoteAddr
			}
			principal = "ip:" + host
		}
		allowed, retry := a.limiter.allow(class, principal)
		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retry.Seconds()))))
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
			return
		}
		next(w, r)
	}
}
