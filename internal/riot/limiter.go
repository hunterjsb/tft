package riot

import (
	"sync"
	"time"
)

type rateLimit struct {
	requests int
	window   time.Duration
}

// Riot's app limits (20 per second, 100 per 2 minutes), with each window
// padded so latency never tips a request into the one before.
var appLimits = []rateLimit{
	{20, 1100 * time.Millisecond},
	{100, 121 * time.Second},
}

var (
	limiters sync.Map // host -> *limiter
	now      = time.Now
	sleep    = time.Sleep
)

// limiter paces requests to one host; Riot counts each host separately.
type limiter struct {
	mu   sync.Mutex
	sent []time.Time // oldest first, pruned to the longest window
}

func limiterFor(host string) *limiter {
	l, _ := limiters.LoadOrStore(host, &limiter{})
	return l.(*limiter)
}

// wait blocks until one more request fits inside every window, then claims it.
func (l *limiter) wait() {
	for {
		delay := l.reserve()
		if delay <= 0 {
			return
		}
		sleep(delay)
	}
}

func (l *limiter) reserve() time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()

	t := now()
	longest := appLimits[len(appLimits)-1].window
	for len(l.sent) > 0 && t.Sub(l.sent[0]) >= longest {
		l.sent = l.sent[1:]
	}

	var delay time.Duration
	for _, limit := range appLimits {
		if len(l.sent) < limit.requests {
			continue
		}
		// The window is full until the request this many back has left it.
		blocker := l.sent[len(l.sent)-limit.requests]
		delay = max(delay, limit.window-t.Sub(blocker))
	}
	if delay <= 0 {
		l.sent = append(l.sent, t)
	}
	return delay
}
