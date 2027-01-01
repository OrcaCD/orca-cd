package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/OrcaCD/orca-cd/internal/hub/auth"
	"github.com/OrcaCD/orca-cd/internal/hub/models"
	"github.com/gin-gonic/gin"
	"golang.org/x/time/rate"
)

func TestRateLimit_AllowsWithinBurst(t *testing.T) {
	router := gin.New()
	router.POST("/login", RateLimit(time.Second, 5), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{})
	})

	for i := range 5 {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "192.0.2.1:1234"
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("request %d: expected 200, got %d", i+1, w.Code)
		}
	}
}

func TestRateLimit_BlocksAfterBurst(t *testing.T) {
	// Interval of one hour means no refill occurs during the test.
	rl := newRateLimiter(rate.Every(time.Hour), 3)

	router := gin.New()
	router.POST("/login", func(c *gin.Context) {
		if !rl.get(c.ClientIP()).Allow() {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many requests, please try again later"})
			c.Abort()
			return
		}
		c.JSON(http.StatusOK, gin.H{})
	})

	for range 3 {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "192.0.2.2:1234"
		router.ServeHTTP(w, req)
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "192.0.2.2:1234"
	router.ServeHTTP(w, req)

	if w.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429, got %d", w.Code)
	}
}

func TestLimiterKey(t *testing.T) {
	tests := []struct {
		ip   string
		want string
	}{
		{"192.0.2.10", "192.0.2.10"},
		{"::ffff:192.0.2.10", "192.0.2.10"},
		{"2001:db8:1:2:aaaa:bbbb:cccc:dddd", "2001:db8:1:2::/64"},
		{"2001:db8:1:2:1111:2222:3333:4444", "2001:db8:1:2::/64"},
		{"not-an-ip", "not-an-ip"},
	}
	for _, tt := range tests {
		if got := ClientKey(tt.ip); got != tt.want {
			t.Errorf("ClientKey(%q) = %q, want %q", tt.ip, got, tt.want)
		}
	}
}

func TestRateLimit_SharesIPv6Prefix(t *testing.T) {
	rl := newRateLimiter(rate.Every(time.Hour), 1)

	if !rl.get(ClientKey("2001:db8:1:2::1")).Allow() {
		t.Fatal("first request should be allowed")
	}
	if rl.get(ClientKey("2001:db8:1:2::2")).Allow() {
		t.Error("address in the same /64 should share the bucket")
	}
	if !rl.get(ClientKey("2001:db8:1:3::1")).Allow() {
		t.Error("address in a different /64 should have its own bucket")
	}
}

func TestRateLimit_IsolatesIPs(t *testing.T) {
	rl := newRateLimiter(rate.Every(time.Hour), 1)

	router := gin.New()
	router.POST("/login", func(c *gin.Context) {
		if !rl.get(c.ClientIP()).Allow() {
			c.JSON(http.StatusTooManyRequests, gin.H{"error": "too many requests, please try again later"})
			c.Abort()
			return
		}
		c.JSON(http.StatusOK, gin.H{})
	})

	for range 2 {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "192.0.2.10:1234"
		router.ServeHTTP(w, req)
	}
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	router.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("IP A: expected 429, got %d", w.Code)
	}

	// IP B has its own independent bucket.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "192.0.2.11:1234"
	router.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("IP B: expected 200, got %d", w.Code)
	}
}

func TestRateLimitPerUser_IsolatesUsersAcrossIPs(t *testing.T) {
	router := gin.New()
	router.GET("/logs", func(c *gin.Context) {
		auth.SetUser(c, &models.User{Id: c.GetHeader("X-Test-User")})
	}, RateLimitPerUser(time.Hour, 1), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{})
	})

	get := func(user, remoteAddr string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/logs", nil)
		req.Header.Set("X-Test-User", user)
		req.RemoteAddr = remoteAddr
		router.ServeHTTP(w, req)
		return w.Code
	}

	if code := get("alice", "192.0.2.30:1234"); code != http.StatusOK {
		t.Fatalf("first request: expected 200, got %d", code)
	}
	if code := get("alice", "192.0.2.31:1234"); code != http.StatusTooManyRequests {
		t.Errorf("same user from another IP: expected 429, got %d", code)
	}
	if code := get("bob", "192.0.2.30:1234"); code != http.StatusOK {
		t.Errorf("other user from the same IP: expected 200, got %d", code)
	}
}

func TestRateLimitPerUser_WithoutUserIsRejected(t *testing.T) {
	router := gin.New()
	router.GET("/logs", RateLimitPerUser(time.Second, 5), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{})
	})

	w := httptest.NewRecorder()
	router.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/logs", nil))
	if w.Code != http.StatusUnauthorized {
		t.Errorf("expected 401, got %d", w.Code)
	}
}

func TestRateLimit_InvalidIntervalFallsBackToDefault(t *testing.T) {
	router := gin.New()
	router.POST("/login", RateLimit(0, 5), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{})
	})

	for i := range 5 {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/login", nil)
		req.RemoteAddr = "192.0.2.20:1234"
		router.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("request %d: expected 200, got %d", i+1, w.Code)
		}
	}

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "192.0.2.20:1234"
	router.ServeHTTP(w, req)
	if w.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429, got %d", w.Code)
	}
}

func TestRateLimit_InvalidBurstFallsBackToDefault(t *testing.T) {
	router := gin.New()
	router.POST("/login", RateLimit(time.Hour, 0), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{})
	})

	first := httptest.NewRecorder()
	firstReq := httptest.NewRequest(http.MethodPost, "/login", nil)
	firstReq.RemoteAddr = "192.0.2.21:1234"
	router.ServeHTTP(first, firstReq)
	if first.Code != http.StatusOK {
		t.Fatalf("first request: expected 200, got %d", first.Code)
	}

	second := httptest.NewRecorder()
	secondReq := httptest.NewRequest(http.MethodPost, "/login", nil)
	secondReq.RemoteAddr = "192.0.2.21:1234"
	router.ServeHTTP(second, secondReq)
	if second.Code != http.StatusTooManyRequests {
		t.Errorf("second request: expected 429, got %d", second.Code)
	}
}

func TestRateLimitPerUser_DoesNotNormalizeIPKeys(t *testing.T) {
	router := gin.New()
	router.GET("/logs", func(c *gin.Context) {
		auth.SetUser(c, &models.User{Id: c.GetHeader("X-Test-User")})
	}, RateLimitPerUser(time.Hour, 1), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{})
	})

	get := func(user string) int {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/logs", nil)
		req.Header.Set("X-Test-User", user)
		router.ServeHTTP(w, req)
		return w.Code
	}

	// Two keys in the same IPv6 /64 must stay separate because RateLimitPerUser skips ClientKey.
	if code := get("2001:db8:1:2::1"); code != http.StatusOK {
		t.Fatalf("first key: expected 200, got %d", code)
	}
	if code := get("2001:db8:1:2::2"); code != http.StatusOK {
		t.Errorf("second key in same /64: expected 200, got %d", code)
	}
	if code := get("2001:db8:1:2::1"); code != http.StatusTooManyRequests {
		t.Errorf("repeated first key: expected 429, got %d", code)
	}
}

func TestKeyLimiter_LimitsEachKey(t *testing.T) {
	limiter := NewKeyLimiter(time.Hour, 2)
	for i, want := range []bool{true, true, false} {
		if got := limiter.Allow("user-1"); got != want {
			t.Errorf("call %d: Allow() = %v, want %v", i+1, got, want)
		}
	}
	if !limiter.Allow("user-2") {
		t.Error("expected another key to have its own limit")
	}
}
