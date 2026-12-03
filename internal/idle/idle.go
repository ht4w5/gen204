// Package idle carries the idle deadline — the bound on every wait for
// client bytes — through a context to server.Serve, the same way
// package throttle carries the traffic limit. Production always uses
// the server's constant; tests inject a short deadline so the suite
// never waits multi-second real times.
package idle

import (
	"context"
	"time"
)

// idleKey carries the idle deadline through a context. The deadline
// travels this way so the serve seam keeps the single
// Serve(ctx, listener) error signature the spec fixes, instead of
// growing a parameter.
type idleKey struct{}

// InContext returns a copy of ctx carrying d as the idle deadline.
func InContext(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, idleKey{}, d)
}

// FromContext returns the idle deadline carried by ctx and whether one
// was set at all.
func FromContext(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(idleKey{}).(time.Duration)
	return d, ok
}
