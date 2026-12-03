// Package throttle paces 204 Responses to a traffic limit: one response slot per 1/N seconds at
// a limit of N/s, aggregate across all connections; excess demand waits for a slot, never shed.
package throttle

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
)

// Throttle hands out response slots under a traffic limit.
type Throttle struct {
	interval time.Duration // spacing between response slots; 0 = unlimited
	mu       sync.Mutex
	next     time.Time // when the next response slot opens
}

// New returns a Throttle pacing 204 Responses to rate (responses per
// second). Rate 0 means unlimited; negative or NaN is invalid.
func New(rate float64) (*Throttle, error) {
	if math.IsNaN(rate) || rate < 0 {
		return nil, fmt.Errorf("traffic limit must be zero or positive (got %g)", rate)
	}
	t := &Throttle{}
	if rate > 0 {
		switch ns := float64(time.Second) / rate; {
		case ns >= math.MaxInt64:
			t.interval = time.Duration(math.MaxInt64) // a limit this low paces effectively forever
		default:
			t.interval = time.Duration(ns)
		}
	}
	return t, nil
}

// Do runs f at the next response slot and opens the following slot one interval after f actually
// ran (idle time never banks slots). It only delays — a nil or unlimited Throttle just runs f.
func (t *Throttle) Do(f func() error) error {
	if t == nil || t.interval <= 0 {
		return f()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if d := time.Until(t.next); d > 0 {
		time.Sleep(d)
	}
	err := f()
	t.next = time.Now().Add(t.interval)
	return err
}

// The Throttle rides a context so Serve keeps its fixed
// Serve(ctx, listener) error signature instead of growing a parameter.
type throttleKey struct{}

// InContext returns a copy of ctx carrying t. A nil t means no traffic
// limit.
func InContext(ctx context.Context, t *Throttle) context.Context {
	return context.WithValue(ctx, throttleKey{}, t)
}

// FromContext returns the Throttle carried by ctx, or nil for no
// traffic limit.
func FromContext(ctx context.Context) *Throttle {
	th, _ := ctx.Value(throttleKey{}).(*Throttle)
	return th
}
