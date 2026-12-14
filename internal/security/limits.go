package security

import (
	"strings"
	"sync"
	"time"
)

// Limits tracks fixed windows within a single server process.
type Limits struct {
	mu        sync.Mutex
	windows   map[string]window
	nextSweep time.Time
}
type window struct {
	count int
	end   time.Time
}

func (l *Limits) Allow(key string, max int, period time.Duration, now time.Time) bool {
	if strings.TrimSpace(key) == "" {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.windows == nil {
		l.windows = make(map[string]window)
	}
	if !now.Before(l.nextSweep) {
		for k, w := range l.windows {
			if !now.Before(w.end) {
				delete(l.windows, k)
			}
		}
		l.nextSweep = now.Add(time.Minute)
	}
	w := l.windows[key]
	if !now.Before(w.end) {
		w = window{end: now.Add(period)}
	}
	if w.count >= max {
		return false
	}
	w.count++
	l.windows[key] = w
	return true
}

type LoginAttempts struct {
	mu        sync.Mutex
	failures  map[string]window
	nextSweep time.Time
}

func (l *LoginAttempts) Failure(user string, now time.Time) {
	user = strings.ToLower(strings.TrimSpace(user))
	if user == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.failures == nil {
		l.failures = make(map[string]window)
	}
	if !now.Before(l.nextSweep) {
		for k, w := range l.failures {
			if !now.Before(w.end) {
				delete(l.failures, k)
			}
		}
		l.nextSweep = now.Add(time.Minute)
	}
	w := l.failures[user]
	if !now.Before(w.end) {
		w = window{}
	}
	w.count++
	w.end = now.Add(30 * time.Minute)
	l.failures[user] = w
}
func (l *LoginAttempts) Status(user string, now time.Time) (int, time.Duration) {
	user = strings.ToLower(strings.TrimSpace(user))
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.failures[user]
	if !now.Before(w.end) {
		delete(l.failures, user)
		return 0, 0
	}
	if w.count >= 5 {
		return w.count, w.end.Sub(now)
	}
	return w.count, 0
}
func (l *LoginAttempts) Success(user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, strings.ToLower(strings.TrimSpace(user)))
}

func (l *Limits) Clear(key string) { l.mu.Lock(); defer l.mu.Unlock(); delete(l.windows, key) }
