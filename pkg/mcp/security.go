package mcp

import (
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/tetragon-mcp/server/pkg/config"
)

// Provides HTTP security enhancements
type SecurityMiddleware struct {
	config      *config.SecurityConfig
	logger      *logrus.Logger
	rateLimiter *RateLimiter
}

// Implements a simple token bucket rate limiter with concurrent access support.
type RateLimiter struct {
	requests    sync.Map // map[string]*bucket
	maxRPS      int
	cleanupOnce sync.Once
	stopCleanup chan struct{}
}

type bucket struct {
	tokens   int
	lastSeen time.Time
	mu       sync.Mutex
}

// Creates a new security middleware instance
func NewSecurityMiddleware(config *config.SecurityConfig, logger *logrus.Logger) *SecurityMiddleware {
	rl := &RateLimiter{
		maxRPS:      config.RateLimitRPS,
		stopCleanup: make(chan struct{}),
	}
	rl.startCleanup()

	return &SecurityMiddleware{
		config:      config,
		logger:      logger,
		rateLimiter: rl,
	}
}

// Returns the HTTP middleware function
func (sm *SecurityMiddleware) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Apply security headers
		sm.applySecurityHeaders(w, r)

		// Check rate limiting
		if !sm.rateLimiter.Allow(sm.getClientIP(r)) {
			sm.logger.WithField("client_ip", sm.getClientIP(r)).Warn("Rate limit exceeded")
			http.Error(w, "Rate limit exceeded", http.StatusTooManyRequests)
			return
		}

		// Validate Origin header for MCP endpoints
		if sm.isMCPEndpoint(r.URL.Path) {
			if !sm.validateOrigin(r) {
				sm.logger.WithFields(logrus.Fields{
					"origin":     r.Header.Get("Origin"),
					"referer":    r.Header.Get("Referer"),
					"user_agent": r.Header.Get("User-Agent"),
					"path":       r.URL.Path,
				}).Warn("Origin validation failed")
				http.Error(w, "Origin not allowed", http.StatusForbidden)
				return
			}
		}

		// Validate request size
		if r.ContentLength > int64(sm.config.MaxRequestSizeMB*1024*1024) {
			sm.logger.WithField("content_length", r.ContentLength).Warn("Request too large")
			http.Error(w, "Request entity too large", http.StatusRequestEntityTooLarge)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// Adds security headers to the response
func (sm *SecurityMiddleware) applySecurityHeaders(w http.ResponseWriter, r *http.Request) {
	// Standard security headers
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-XSS-Protection", "1; mode=block")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")

	// CORS headers if enabled
	if sm.config.EnableCORS {
		origin := r.Header.Get("Origin")
		if sm.isAllowedOrigin(origin) {
			w.Header().Set("Access-Control-Allow-Origin", origin)
		} else if len(sm.config.AllowedOrigins) == 1 && sm.config.AllowedOrigins[0] == "*" {
			w.Header().Set("Access-Control-Allow-Origin", "*")
		}

		w.Header().Set("Access-Control-Allow-Methods", "POST, GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		w.Header().Set("Access-Control-Max-Age", "3600")

		// Handle preflight requests
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusOK)
			return
		}
	}
}

// Checks if the request origin is allowed
func (sm *SecurityMiddleware) validateOrigin(r *http.Request) bool {
	// Skip validation for health checks
	if r.URL.Path == "/health" {
		return true
	}

	// Skip validation if no origins configured or wildcard
	if len(sm.config.AllowedOrigins) == 0 ||
		(len(sm.config.AllowedOrigins) == 1 && sm.config.AllowedOrigins[0] == "*") {
		return true
	}

	origin := r.Header.Get("Origin")
	referer := r.Header.Get("Referer")

	// For direct API calls without Origin header, check Referer
	if origin == "" && referer != "" {
		return sm.isAllowedReferer(referer)
	}

	// For browser requests, check Origin header
	if origin != "" {
		return sm.isAllowedOrigin(origin)
	}

	// For requests without Origin or Referer (like curl), allow if from localhost
	clientIP := sm.getClientIP(r)
	if sm.isLocalhost(clientIP) {
		return true
	}

	// Deny by default for security
	return false
}

// Checks if the origin is in the allowed list
func (sm *SecurityMiddleware) isAllowedOrigin(origin string) bool {
	if origin == "" {
		return false
	}

	for _, allowed := range sm.config.AllowedOrigins {
		if allowed == "*" || allowed == origin {
			return true
		}
		// Support wildcard subdomains
		if strings.HasPrefix(allowed, "*.") {
			domain := strings.TrimPrefix(allowed, "*.")
			if strings.HasSuffix(origin, domain) {
				return true
			}
		}
	}
	return false
}

// Checks if the referer is allowed
func (sm *SecurityMiddleware) isAllowedReferer(referer string) bool {
	// Extract hostname from referer URL
	if strings.HasPrefix(referer, "http://") {
		referer = strings.TrimPrefix(referer, "http://")
	} else if strings.HasPrefix(referer, "https://") {
		referer = strings.TrimPrefix(referer, "https://")
	}

	// Get just the hostname part
	parts := strings.Split(referer, "/")
	if len(parts) > 0 {
		hostname := parts[0]
		// Remove port if present
		if idx := strings.Index(hostname, ":"); idx != -1 {
			hostname = hostname[:idx]
		}
		return sm.isAllowedOrigin("https://"+hostname) || sm.isAllowedOrigin("http://"+hostname)
	}

	return false
}

func (sm *SecurityMiddleware) getClientIP(r *http.Request) string {
	// Extract the direct connection IP
	remoteIP := r.RemoteAddr
	if idx := strings.LastIndex(remoteIP, ":"); idx != -1 {
		remoteIP = remoteIP[:idx]
	}

	// Only trust X-Forwarded-For if request comes from trusted proxy
	if !sm.isTrustedProxy(remoteIP) {
		// Request not from trusted proxy, use RemoteAddr directly
		return remoteIP
	}

	// Request is from trusted proxy, parse X-Forwarded-For from right to left
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		ips := strings.Split(xff, ",")
		// Traverse from right to left to find the first non-trusted IP
		for i := len(ips) - 1; i >= 0; i-- {
			ip := strings.TrimSpace(ips[i])
			if !sm.isTrustedProxy(ip) {
				return ip
			}
		}
	}

	// Check X-Real-IP header as fallback (only from trusted proxy)
	if xri := r.Header.Get("X-Real-IP"); xri != "" {
		return strings.TrimSpace(xri)
	}

	// Fall back to remote address
	return remoteIP
}

// Checks if the IP is a trusted proxy
func (sm *SecurityMiddleware) isTrustedProxy(ip string) bool {
	for _, trusted := range sm.config.TrustedProxies {
		if trusted == ip {
			return true
		}
	}
	return false
}

// Cchecks if the IP is localhost
func (sm *SecurityMiddleware) isLocalhost(ip string) bool {
	return ip == "127.0.0.1" || ip == "::1" || ip == "localhost"
}

// Checks if the path is an MCP endpoint
func (sm *SecurityMiddleware) isMCPEndpoint(path string) bool {
	return strings.HasPrefix(path, "/mcp/")
}

// startCleanup starts a background goroutine to clean up old entries
func (rl *RateLimiter) startCleanup() {
	rl.cleanupOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(30 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					rl.cleanup()
				case <-rl.stopCleanup:
					return
				}
			}
		}()
	})
}

// Removes stale entries from the rate limiter
func (rl *RateLimiter) cleanup() {
	now := time.Now()
	rl.requests.Range(func(key, value interface{}) bool {
		b := value.(*bucket)
		b.mu.Lock()
		if now.Sub(b.lastSeen) > 2*time.Minute {
			rl.requests.Delete(key)
		}
		b.mu.Unlock()
		return true
	})
}

// Stops the cleanup goroutine
func (rl *RateLimiter) Close() {
	close(rl.stopCleanup)
}

// Checks if a request from the given IP should be allowed
func (rl *RateLimiter) Allow(ip string) bool {
	if rl.maxRPS <= 0 {
		return true // No rate limiting
	}

	now := time.Now()

	// Try to load existing bucket
	value, exists := rl.requests.Load(ip)
	if !exists {
		// Create new bucket
		newBucket := &bucket{
			tokens:   rl.maxRPS - 1,
			lastSeen: now,
		}
		// Try to store it (another goroutine might have created it)
		actual, loaded := rl.requests.LoadOrStore(ip, newBucket)
		if !loaded {
			// We created it successfully
			return true
		}
		// Another goroutine created it, use that one
		value = actual
	}

	b := value.(*bucket)
	b.mu.Lock()
	defer b.mu.Unlock()

	// Refill tokens based on time elapsed
	elapsed := now.Sub(b.lastSeen)
	tokensToAdd := int(elapsed.Seconds() * float64(rl.maxRPS))
	b.tokens += tokensToAdd
	if b.tokens > rl.maxRPS {
		b.tokens = rl.maxRPS
	}
	b.lastSeen = now

	// Check if we have tokens available
	if b.tokens > 0 {
		b.tokens--
		return true
	}

	return false
}
