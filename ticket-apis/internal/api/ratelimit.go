package api

import (
	"context"
	_ "embed"
	"math"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Limit allows Count requests in any stretch of time as long as Window.
type Limit struct {
	Count  int
	Window time.Duration
}

type Limits struct {
	SendPhone, SendIP, VerifyIP, Browse, Hold, Confirm Limit
}

// DefaultLimits are the starting points from section 9 of the plan.
var DefaultLimits = Limits{
	SendPhone: Limit{3, 10 * time.Minute},
	SendIP:    Limit{30, 10 * time.Minute},
	VerifyIP:  Limit{60, 10 * time.Minute},
	Browse:    Limit{600, time.Minute},
	Hold:      Limit{20, time.Minute},
	Confirm:   Limit{10, time.Minute},
}

var (
	//go:embed ratelimit.lua
	rateLimitLua string
	rateLimit    = redis.NewScript(rateLimitLua)
)

// allow counts one request against a limit. If it returns false, it has
// already answered.
func (s *Server) allow(w http.ResponseWriter, r *http.Request, name, subject string, l Limit) bool {
	ctx, cancel := context.WithTimeout(r.Context(), readTimeout)
	defer cancel()
	key := s.RedisPrefix + "limit:" + name + ":" + subject
	res, err := rateLimit.Run(ctx, s.Redis, []string{key}, l.Count, l.Window.Milliseconds(), uuid.NewString()).Int64Slice()
	if err != nil {
		s.unavailable(w, r, err)
		return false
	}
	if res[0] == 1 {
		return true
	}
	wait := max(1, int(math.Ceil(float64(res[1])/1000)))
	w.Header().Set("Retry-After", strconv.Itoa(wait))
	writeError(w, http.StatusTooManyRequests, codeTooManyRequests, "Too many requests. Please wait a little and try again.")
	return false
}

// clientIP is the address the request came from. X-Forwarded-For counts only
// if our own load balancer sent the request, and then only its right-most
// address that is not ours. Anyone can fake the rest.
func (s *Server) clientIP(r *http.Request) string {
	ap, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	addr := ap.Addr().Unmap()
	if !s.isOurs(addr) {
		return addr.String()
	}
	hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	for _, hop := range slices.Backward(hops) {
		a, err := netip.ParseAddr(strings.TrimSpace(hop))
		if err != nil {
			break
		}
		if addr = a.Unmap(); !s.isOurs(addr) {
			break
		}
	}
	return addr.String()
}

func (s *Server) isOurs(a netip.Addr) bool {
	return slices.ContainsFunc(s.TrustedProxies, func(p netip.Prefix) bool { return p.Contains(a) })
}
