package security

import (
	"testing"
	"time"
)

func TestLoginAttempts(t *testing.T) {
	var a LoginAttempts
	now := time.Now()
	for _, name := range []string{"", " ", "\t"} {
		a.Failure(name, now)
		if n, d := a.Status(name, now); n != 0 || d != 0 {
			t.Fatal("blank username")
		}
	}
	for i := 1; i <= 6; i++ {
		a.Failure("Admin", now)
		if n, d := a.Status("ADMIN", now); n != i || (d > 0) != (i >= 5) {
			t.Fatal(n, d)
		}
	}
	if n, d := a.Status("other", now); n != 0 || d > 0 {
		t.Fatal("independent user")
	}
	if _, d := a.Status("admin", now.Add(time.Minute)); d != 29*time.Minute {
		t.Fatal(d)
	}
	a.Success("admin")
	if n, d := a.Status("Admin", now); n != 0 || d > 0 {
		t.Fatal("reset")
	}
	for range 5 {
		a.Failure("expired", now)
	}
	if n, d := a.Status("expired", now.Add(30*time.Minute)); n != 0 || d > 0 {
		t.Fatal("expiration")
	}
}
func TestRateLimits(t *testing.T) {
	for _, limit := range []int{10, 100, 300} {
		var l Limits
		now := time.Now()
		for range limit {
			if !l.Allow("a", limit, time.Minute, now) {
				t.Fatal("rejected within limit")
			}
		}
		if l.Allow("a", limit, time.Minute, now) || !l.Allow("b", limit, time.Minute, now) || !l.Allow("a", limit, time.Minute, now.Add(time.Minute)) {
			t.Fatal("window isolation")
		}
		for range limit + 1 {
			if !l.Allow(" ", limit, time.Minute, now) {
				t.Fatal("blank address")
			}
		}
	}
}
