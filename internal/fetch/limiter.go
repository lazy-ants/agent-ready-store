package fetch

import (
	"context"
	"strings"
	"sync"
)

// limiter caps the number of requests in flight per host, so one audit never
// hammers a store.
type limiter struct {
	mu   sync.Mutex
	per  int
	sems map[string]chan struct{}
}

func newLimiter(per int) *limiter {
	return &limiter{per: per, sems: make(map[string]chan struct{})}
}

func (l *limiter) sem(host string) chan struct{} {
	host = strings.ToLower(host)
	l.mu.Lock()
	defer l.mu.Unlock()
	s, ok := l.sems[host]
	if !ok {
		s = make(chan struct{}, l.per)
		l.sems[host] = s
	}
	return s
}

// acquire blocks until a slot for host is free or ctx ends. The returned
// function releases the slot and is safe to call once.
func (l *limiter) acquire(ctx context.Context, host string) (func(), error) {
	s := l.sem(host)
	select {
	case s <- struct{}{}:
		return func() { <-s }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
