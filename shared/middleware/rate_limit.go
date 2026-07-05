package middleware

import (
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const bucketIdleTTL = 10 * time.Minute

type tokenBucket struct {
	tokens     float64
	maxTokens  float64
	refillRate float64 // tokens per second
	lastRefill time.Time
	lastSeen   time.Time
	mu         sync.Mutex
}

func (b *tokenBucket) allow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()

	now := time.Now()
	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens += elapsed * b.refillRate
	if b.tokens > b.maxTokens {
		b.tokens = b.maxTokens
	}
	b.lastRefill = now
	b.lastSeen = now

	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

type ipRateLimiter struct {
	buckets    map[string]*tokenBucket
	mu         sync.Mutex
	ratePerSec float64
	burst      float64
}

func newIPRateLimiter(ratePerSec, burst float64) *ipRateLimiter {
	l := &ipRateLimiter{
		buckets:    make(map[string]*tokenBucket),
		ratePerSec: ratePerSec,
		burst:      burst,
	}
	go l.evictLoop()
	return l
}

// evictLoop removes buckets that haven't been used in bucketIdleTTL, preventing
// unbounded memory growth under high IP diversity (e.g. scraper traffic).
func (l *ipRateLimiter) evictLoop() {
	tick := time.NewTicker(5 * time.Minute)
	defer tick.Stop()
	for range tick.C {
		cutoff := time.Now().Add(-bucketIdleTTL)
		l.mu.Lock()
		for ip, b := range l.buckets {
			b.mu.Lock()
			idle := b.lastSeen.Before(cutoff)
			b.mu.Unlock()
			if idle {
				delete(l.buckets, ip)
			}
		}
		l.mu.Unlock()
	}
}

func (l *ipRateLimiter) get(ip string) *tokenBucket {
	l.mu.Lock()
	defer l.mu.Unlock()

	if b, ok := l.buckets[ip]; ok {
		return b
	}
	now := time.Now()
	b := &tokenBucket{
		tokens:     l.burst,
		maxTokens:  l.burst,
		refillRate: l.ratePerSec,
		lastRefill: now,
		lastSeen:   now,
	}
	l.buckets[ip] = b
	return b
}

// RateLimitMiddleware limits requests per IP using a token bucket algorithm.
// ratePerSec is the sustained request rate; burst is the maximum burst size.
func RateLimitMiddleware(ratePerSec, burst float64) gin.HandlerFunc {
	limiter := newIPRateLimiter(ratePerSec, burst)
	return func(c *gin.Context) {
		// Use RemoteAddr directly to prevent X-Forwarded-For spoofing.
		// The api-gateway is the only entry point, so RemoteAddr is reliable there.
		ip, _, err := net.SplitHostPort(c.Request.RemoteAddr)
		if err != nil {
			ip = c.Request.RemoteAddr
		}
		if !limiter.get(ip).allow() {
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": gin.H{
					"code":    "RATE_LIMITED",
					"message": "Too many requests — please slow down",
				},
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
