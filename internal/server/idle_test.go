package server_test

import (
	"io"
	"net"
	"testing"
	"time"
)

// idleWait is the injected idle deadline: short enough that the suite
// never waits multi-second real times, tolerant of scheduling jitter.
const idleWait = 250 * time.Millisecond

// A connection that stops sending with no request in flight closes at
// the idle deadline with no response — a 204 never exists without a request.
func TestIdleDeadlineClosesSilentlyWithoutARequestInFlight(t *testing.T) {
	tests := []struct {
		name string
		// prior sends one roundtrip before the connection goes idle.
		prior bool
	}{
		{name: "before any request"},
		{name: "between requests", prior: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := startServerWithIdleDeadline(t, idleWait)
			c := mustDial(t, addr)

			if tt.prior {
				if _, err := roundTrip(c, testTimeout, sendRequest); err != nil {
					t.Fatalf("roundtrip: %v", err)
				}
			}

			start := time.Now()
			checkClosedClean(t, c)
			elapsed := time.Since(start)
			if elapsed < idleWait*9/10 {
				t.Errorf("closed after %v, want at least %v (0.9 * the idle deadline)", elapsed, idleWait*9/10)
			}
		})
	}
}

// Input that never completes still yields its 204 Response when the idle
// deadline fires, followed by a clean close.
func TestIdleDeadlineAnswersAnUnfinishedRequestThenCloses(t *testing.T) {
	tests := []struct {
		name string
		// prior sends one roundtrip first: the between-request wait is
		// bounded the same way as the first wait.
		prior bool
	}{
		{name: "on the first request"},
		{name: "between requests", prior: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := startServerWithIdleDeadline(t, idleWait)
			c := mustDial(t, addr)

			if tt.prior {
				if _, err := roundTrip(c, testTimeout, sendRequest); err != nil {
					t.Fatalf("roundtrip: %v", err)
				}
			}

			start := time.Now()
			got, err := roundTrip(c, testTimeout, func(c net.Conn) error {
				_, err := io.WriteString(c, "GET / HTT")
				return err
			})
			elapsed := time.Since(start)
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			if got != want204Response {
				t.Errorf("response = %q, want %q", got, want204Response)
			}
			if elapsed < idleWait*9/10 {
				t.Errorf("responded after %v, want at least %v (0.9 * the idle deadline)", elapsed, idleWait*9/10)
			}
			checkClosedClean(t, c)
		})
	}
}
