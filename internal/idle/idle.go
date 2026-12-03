// Package idle carries the idle deadline — the bound on every wait for
// client bytes — through a context to server.Serve.
package idle

import (
	"context"
	"time"
)

// The deadline rides a context so Serve keeps its fixed
// Serve(ctx, listener) error signature instead of growing a parameter.
type idleKey struct{}

// InContext returns a copy of ctx carrying d as the idle deadline.
func InContext(ctx context.Context, d time.Duration) context.Context {
	return context.WithValue(ctx, idleKey{}, d)
}

// FromContext returns the idle deadline carried by ctx and whether one
// was set.
func FromContext(ctx context.Context) (time.Duration, bool) {
	d, ok := ctx.Value(idleKey{}).(time.Duration)
	return d, ok
}
