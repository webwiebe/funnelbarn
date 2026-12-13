package api

import (
	"math"
	"testing"
)

func TestRateLimitOrDefaultFillsEachZeroFieldAlone(t *testing.T) {
	def := RateLimit{PerMinute: 10, Burst: 5}
	for _, c := range []struct {
		name     string
		in, want RateLimit
		def      RateLimit
	}{
		{"all zero takes the default", RateLimit{}, def, def},
		{"zero burst only", RateLimit{PerMinute: 7}, RateLimit{PerMinute: 7, Burst: 5}, def},
		{"zero rate only", RateLimit{Burst: 3}, RateLimit{PerMinute: 10, Burst: 3}, def},
		{"nothing to fill", RateLimit{PerMinute: 7, Burst: 3}, RateLimit{PerMinute: 7, Burst: 3}, def},
		{"no default leaves zero", RateLimit{}, RateLimit{}, RateLimit{}},
	} {
		if got := c.in.orDefault(c.def); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestNewServerAppliesTheSetupAndMCPDefaults(t *testing.T) {
	near := func(got, want float64) bool { return math.Abs(got-want) < 1e-9 }
	s := NewServer(ServerConfig{})
	if !near(s.setupLimiter.rate, 10.0/60.0) || s.setupLimiter.capacity != 5 {
		t.Errorf("setup limiter = %v/%v, want 10 per minute, burst 5", s.setupLimiter.rate*60, s.setupLimiter.capacity)
	}
	if !near(s.mcpLimiter.rate, 120.0/60.0) || s.mcpLimiter.capacity != 30 {
		t.Errorf("mcp limiter = %v/%v, want 120 per minute, burst 30", s.mcpLimiter.rate*60, s.mcpLimiter.capacity)
	}
	if s.loginLimiter.capacity != 0 {
		t.Errorf("login limiter has no default, got burst %v", s.loginLimiter.capacity)
	}
	if len(s.limiters) != 5 {
		t.Errorf("StartCleanup covers %d limiters, want 5", len(s.limiters))
	}

	s = NewServer(ServerConfig{SetupRate: RateLimit{PerMinute: 60}})
	if !near(s.setupLimiter.rate, 1) || s.setupLimiter.capacity != 5 {
		t.Errorf("setup limiter with only a rate set = %v/%v, want 60 per minute, burst 5", s.setupLimiter.rate*60, s.setupLimiter.capacity)
	}
}
