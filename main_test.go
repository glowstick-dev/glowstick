package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestGlowStick(t *testing.T) {
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("ok"))
	})

	limiter := newRateLimiter(2, 5*time.Second)
	blocked := []string{"/admin", "/delete"}
	handler := newHandler(upstream, limiter, blocked)

	t.Run("Blocks restricted path with 403", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/admin/users", nil)
		req.Header.Set("X-Agent-ID", "agent-1")
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("Allows up to limit then returns 429 with Retry-After", func(t *testing.T) {
		for i := 1; i <= 2; i++ {
			req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
			req.Header.Set("X-Agent-ID", "agent-2")
			rec := httptest.NewRecorder()

			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("request %d: expected 200, got %d", i, rec.Code)
			}
		}

		req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
		req.Header.Set("X-Agent-ID", "agent-2")
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 429, got %d", rec.Code)
		}
		if rec.Header().Get("Retry-After") == "" {
			t.Fatal("expected Retry-After header to be set")
		}
	})

	t.Run("Separate agents have separate limits", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/data", nil)
		req.Header.Set("X-Agent-ID", "agent-3")
		rec := httptest.NewRecorder()

		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for fresh agent-3, got %d", rec.Code)
		}
	})
}

func TestCleanupRemovesExpiredEntries(t *testing.T) {
	limiter := newRateLimiter(1, 50*time.Millisecond)
	limiter.allow("agent-temp:/ping")
	limiter.startCleanup(60 * time.Millisecond)

	time.Sleep(150 * time.Millisecond)

	limiter.mu.Lock()
	remaining := len(limiter.entries)
	limiter.mu.Unlock()

	if remaining != 0 {
		t.Fatalf("expected 0 entries after cleanup, got %d", remaining)
	}
}
