package main

import (
	"flag"
	"fmt"
	"log"
	"math"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

type windowEntry struct {
	count   int
	resetAt time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	entries map[string]windowEntry
	limit   int
	window  time.Duration
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		entries: make(map[string]windowEntry),
		limit:   limit,
		window:  window,
	}
}

// startCleanup periodically removes expired rate-limit entries to prevent memory leaks.
func (rl *rateLimiter) startCleanup(interval time.Duration) {
	ticker := time.NewTicker(interval)
	go func() {
		for range ticker.C {
			rl.mu.Lock()
			now := time.Now()
			for key, entry := range rl.entries {
				if now.After(entry.resetAt) {
					delete(rl.entries, key)
				}
			}
			rl.mu.Unlock()
		}
	}()
}

// allow checks if key is under the limit. If blocked, returns remaining seconds until reset.
func (rl *rateLimiter) allow(key string) (bool, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	entry, exists := rl.entries[key]

	if !exists || now.After(entry.resetAt) {
		rl.entries[key] = windowEntry{
			count:   1,
			resetAt: now.Add(rl.window),
		}
		return true, 0
	}

	if entry.count >= rl.limit {
		retryAfter := int(math.Ceil(time.Until(entry.resetAt).Seconds()))
		if retryAfter < 1 {
			retryAfter = 1
		}
		return false, retryAfter
	}

	entry.count++
	rl.entries[key] = entry
	return true, 0
}

func newHandler(proxy http.Handler, limiter *rateLimiter, blockedPrefixes []string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 1. Check path blocklist -> 403 Forbidden
		for _, prefix := range blockedPrefixes {
			if strings.HasPrefix(r.URL.Path, prefix) {
				log.Printf("BLOCKED 403 | path=%s", r.URL.Path)
				http.Error(w, "403 Forbidden: path is blocked by GlowStick", http.StatusForbidden)
				return
			}
		}

		// 2. Pre-agent + per-path composite key
		agentID := r.Header.Get("X-Agent-ID")
		if agentID == "" {
			agentID = "anonymous"
		}
		key := agentID + ":" + r.URL.Path

		// 3. Rate limit check -> 429 + Retry-After
		allowed, retryAfter := limiter.allow(key)
		if !allowed {
			w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
			log.Printf("LIMITED 429 | key=%s retry-after=%ds", key, retryAfter)
			http.Error(w, fmt.Sprintf("429 Too Many Requests: retry after %ds", retryAfter), http.StatusTooManyRequests)
			return
		}

		log.Printf("ALLOWED | key=%s", key)
		proxy.ServeHTTP(w, r)
	})
}

func main() {
	port := flag.String("port", "8080", "Port for GlowStick to listen on")
	targetAddr := flag.String("target", "http://localhost:9000", "Upstream target URL")
	limit := flag.Int("limit", 3, "Max requests per agent per path per window")
	window := flag.Duration("window", 10*time.Second, "Rate limit reset window")
	blockList := flag.String("block", "/admin,/delete", "Comma-separated path prefixes to block")
	flag.Parse()

	targetURL, err := url.Parse(*targetAddr)
	if err != nil {
		log.Fatalf("Invalid target URL: %v", err)
	}

	// Parse blocklist prefixes
	var blockedPrefixes []string
	for _, p := range strings.Split(*blockList, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			blockedPrefixes = append(blockedPrefixes, p)
		}
	}

	limiter := newRateLimiter(*limit, *window)
	limiter.startCleanup(*window)

	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	handler := newHandler(proxy, limiter, blockedPrefixes)

	addr := ":" + *port
	log.Printf("GlowStick v0.1 listening on %s -> %s (limit=%d, window=%s, blocked=%v)",
		addr, *targetAddr, *limit, *window, blockedPrefixes)
	log.Fatal(http.ListenAndServe(addr, handler))
}
