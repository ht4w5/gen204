package server_test

import (
	"context"
	"fmt"
	"io"
	"net"
	"testing"
	"time"

	"github.com/ht4w5/gen204/internal/idle"
	"github.com/ht4w5/gen204/internal/server"
	"github.com/ht4w5/gen204/internal/throttle"
)

// want204Response is an independent literal of the fixed 204 Response:
// the tests must not derive it from the server.
const want204Response = "HTTP/1.1 204 No Content\r\n\r\n"

const testTimeout = 2 * time.Second

func startServer(t *testing.T) string {
	t.Helper()
	return startServerWith(t, nil, 0)
}

// startServerWithThrottle is startServer with traffic limit th (nil: none).
func startServerWithThrottle(t *testing.T, th *throttle.Throttle) string {
	t.Helper()
	return startServerWith(t, th, 0)
}

// startServerWithIdleDeadline is startServer with idle deadline d
// (0: the production constant).
func startServerWithIdleDeadline(t *testing.T, d time.Duration) string {
	t.Helper()
	return startServerWith(t, nil, d)
}

// startServerWith is startServer with a traffic limit (nil: none) and
// an idle deadline (0: the production constant) in effect.
func startServerWith(t *testing.T, th *throttle.Throttle, d time.Duration) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	ctx = throttle.InContext(ctx, th)
	if d > 0 {
		ctx = idle.InContext(ctx, d)
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, l) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve returned error after context cancellation: %v", err)
			}
		case <-time.After(testTimeout):
			t.Error("Serve did not return after context cancellation")
		}
	})
	return l.Addr().String()
}

func mustDial(t *testing.T, addr string) net.Conn {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// readResponse reads exactly one response — its fixed length is known —
// without waiting for a close, leaving the connection reusable.
func readResponse(c net.Conn, timeout time.Duration) (string, error) {
	if err := c.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return "", fmt.Errorf("set read deadline: %w", err)
	}
	buf := make([]byte, len(want204Response))
	if _, err := io.ReadFull(c, buf); err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}
	return string(buf), nil
}

// roundTrip sends one request and reads one response, leaving c reusable.
func roundTrip(c net.Conn, timeout time.Duration, send func(net.Conn) error) (string, error) {
	if err := send(c); err != nil {
		return "", fmt.Errorf("write: %w", err)
	}
	return readResponse(c, timeout)
}

// readUntilClose reads c to a clean EOF and returns any trailing bytes;
// a reset or a timeout surfaces as an error.
func readUntilClose(c net.Conn, timeout time.Duration) (string, error) {
	if err := c.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		return "", fmt.Errorf("set read deadline: %w", err)
	}
	rest, err := io.ReadAll(c)
	if err != nil {
		return "", fmt.Errorf("close: %w", err)
	}
	return string(rest), nil
}

// checkClosedClean fails unless the server closed c cleanly with nothing trailing.
func checkClosedClean(t *testing.T, c net.Conn) {
	t.Helper()
	rest, err := readUntilClose(c, testTimeout)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if rest != "" {
		t.Errorf("trailing bytes = %q, want none", rest)
	}
}

// exchange runs one raw-client round trip and returns the response followed by any trailing bytes,
// so comparing all of it against want204Response alone also proves a clean close.
func exchange(addr string, timeout time.Duration, send func(net.Conn) error) ([]byte, error) {
	c, err := net.Dial("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}
	defer c.Close()
	resp, err := roundTrip(c, timeout, send)
	if err != nil {
		return nil, err
	}
	rest, err := readUntilClose(c, timeout)
	if err != nil {
		return nil, err
	}
	return []byte(resp + rest), nil
}

func TestServeRespondsWith204ResponseToHTTPRequest(t *testing.T) {
	addr := startServer(t)

	got, err := exchange(addr, testTimeout, func(c net.Conn) error {
		if _, err := io.WriteString(c, "GET /index.html HTTP/1.1\r\nHost: example.test\r\n\r\n"); err != nil {
			return err
		}
		return c.(*net.TCPConn).CloseWrite()
	})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if string(got) != want204Response {
		t.Errorf("response = %q, want %q", got, want204Response)
	}
}

func TestServeSendsIdentical204ResponseForAnyInput(t *testing.T) {
	// Each input is ended with a write-side close: draining ends at the
	// request terminator, the byte cap, or EOF.
	tests := []struct {
		name  string
		input []byte
	}{
		{
			name:  "http request",
			input: []byte("GET /index.html HTTP/1.1\r\nHost: example.test\r\n\r\n"),
		},
		{
			name:  "garbage",
			input: []byte("\x00\xff not http at all \x9cB"),
		},
		{
			name:  "partial write",
			input: []byte("GET / HTT"),
		},
		{
			name:  "empty",
			input: nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := startServer(t)

			got, err := exchange(addr, testTimeout, func(c net.Conn) error {
				if len(tt.input) > 0 {
					if _, err := c.Write(tt.input); err != nil {
						return err
					}
				}
				return c.(*net.TCPConn).CloseWrite()
			})
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			if string(got) != want204Response {
				t.Errorf("response = %q, want %q", got, want204Response)
			}
		})
	}
}

func TestServeDrainsClientBytesBeforeResponding(t *testing.T) {
	addr := startServer(t)
	c := mustDial(t, addr)

	// The terminator is split across writes and the write side stays open past the
	// response: the response must still arrive, and the close must be clean.
	got, err := roundTrip(c, testTimeout, func(c net.Conn) error {
		for _, chunk := range []string{"POST /probe HTTP/1.1\r\n", "Host: example.test\r\n", "\r", "\n"} {
			if _, err := io.WriteString(c, chunk); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got != want204Response {
		t.Errorf("response = %q, want %q", got, want204Response)
	}
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatalf("close write: %v", err)
	}
	checkClosedClean(t, c)
}

func TestServeAnswersConcurrentConnectionsIdentically(t *testing.T) {
	addr := startServer(t)

	results := runProbes(t, addr, 3)
	checkResponses(t, results)
}
