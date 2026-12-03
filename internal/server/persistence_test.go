package server_test

import (
	"io"
	"net"
	"testing"
)

// sendRequest writes one plain request head and leaves the write side
// open: a unified-delay probe holds its connection for more requests.
func sendRequest(c net.Conn) error {
	_, err := io.WriteString(c, "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n")
	return err
}

// TestServeKeepsConnectionOpenForSequentialRoundtrips: a unified-delay
// probe runs several request→response roundtrips on one connection —
// each answered with the same fixed 204 Response, so its later samples
// exclude the TCP handshake and see identical server work. Ending the
// send ends the connection with no phantom 204 and a clean close.
func TestServeKeepsConnectionOpenForSequentialRoundtrips(t *testing.T) {
	addr := startServer(t)
	c := mustDial(t, addr)

	for i := range 3 {
		got, err := roundTrip(c, testTimeout, sendRequest)
		if err != nil {
			t.Fatalf("roundtrip %d: %v", i+1, err)
		}
		if got != want204Response {
			t.Errorf("roundtrip %d response = %q, want %q", i+1, got, want204Response)
		}
	}

	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatalf("close write: %v", err)
	}
	rest, err := readUntilClose(c, testTimeout)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if rest != "" {
		t.Errorf("trailing bytes after last response = %q, want none", rest)
	}
}

// TestServeFallsBackToOneShotOnAmbiguousRequests: anything that makes
// request/response pairing ambiguous — a body indicator or an explicit
// close — gets its 204 Response followed by a clean close even though
// the client keeps its write side open. Garbage and partial input
// (ended by the client's own send) are covered by the input-variation
// test; the drain cap has its own test.
func TestServeFallsBackToOneShotOnAmbiguousRequests(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "content length indicates a body",
			input: "POST /probe HTTP/1.1\r\nContent-Length: 5\r\n\r\n",
		},
		{
			name:  "transfer encoding indicates a body",
			input: "POST /probe HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\n",
		},
		{
			name:  "connection close requested",
			input: "GET /probe HTTP/1.1\r\nConnection: close\r\n\r\n",
		},
		{
			name:  "connection close requested in lowercase",
			input: "GET /probe HTTP/1.1\r\nconnection: CLOSE\r\n\r\n",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := startServer(t)
			c := mustDial(t, addr)

			got, err := roundTrip(c, testTimeout, func(c net.Conn) error {
				_, err := io.WriteString(c, tt.input)
				return err
			})
			if err != nil {
				t.Fatalf("probe: %v", err)
			}
			if got != want204Response {
				t.Errorf("response = %q, want %q", got, want204Response)
			}
			rest, err := readUntilClose(c, testTimeout)
			if err != nil {
				t.Fatalf("close: %v", err)
			}
			if rest != "" {
				t.Errorf("trailing bytes = %q, want none", rest)
			}
		})
	}
}

// TestServeRespondsAtTheDrainCapWithoutWaitingForEndOfInput:
// terminator-free input that fills the drain cap gets its 204 Response
// and a clean close without the client ending its send. The 8 KiB below
// is the server's drain cap: it must be sent in full for the cap to
// fire before any end of input.
func TestServeRespondsAtTheDrainCapWithoutWaitingForEndOfInput(t *testing.T) {
	addr := startServer(t)
	c := mustDial(t, addr)

	got, err := roundTrip(c, testTimeout, func(c net.Conn) error {
		_, err := c.Write(make([]byte, 8<<10))
		return err
	})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got != want204Response {
		t.Errorf("response = %q, want %q", got, want204Response)
	}
	rest, err := readUntilClose(c, testTimeout)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if rest != "" {
		t.Errorf("trailing bytes = %q, want none", rest)
	}
}

// TestServeAnswersPipelinedRequestsInOrder: bytes past a request's
// terminator are the next request. A burst of two clean heads (the
// second requesting a close) gets one 204 Response per request, in
// order — the responses are one fixed byte sequence, so "in order"
// means exactly two responses arrive before the close — and the close
// honored at the end. The client holds its write side open throughout,
// so every close below is the server's.
func TestServeAnswersPipelinedRequestsInOrder(t *testing.T) {
	addr := startServer(t)
	c := mustDial(t, addr)

	first, err := roundTrip(c, testTimeout, func(c net.Conn) error {
		_, err := io.WriteString(c,
			"GET /one HTTP/1.1\r\nHost: example.test\r\n\r\n"+
				"GET /two HTTP/1.1\r\nConnection: close\r\n\r\n")
		return err
	})
	if err != nil {
		t.Fatalf("first roundtrip: %v", err)
	}
	if first != want204Response {
		t.Errorf("first response = %q, want %q", first, want204Response)
	}
	second, err := readResponse(c, testTimeout)
	if err != nil {
		t.Fatalf("second roundtrip: %v", err)
	}
	if second != want204Response {
		t.Errorf("second response = %q, want %q", second, want204Response)
	}
	rest, err := readUntilClose(c, testTimeout)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if rest != "" {
		t.Errorf("trailing bytes = %q, want none", rest)
	}
}

// TestServeNeverAnswersBeyondAOneShotRequest: an ambiguous request ends
// the connection after its one 204 Response, so bytes pipelined behind
// it never extract a second response — no phantom 204s at the traffic
// limit's expense, and no desynchronized pairing.
func TestServeNeverAnswersBeyondAOneShotRequest(t *testing.T) {
	addr := startServer(t)
	c := mustDial(t, addr)

	got, err := roundTrip(c, testTimeout, func(c net.Conn) error {
		_, err := io.WriteString(c,
			"POST /probe HTTP/1.1\r\nContent-Length: 5\r\n\r\n"+
				"GET /two HTTP/1.1\r\nHost: example.test\r\n\r\n")
		return err
	})
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if got != want204Response {
		t.Errorf("response = %q, want %q", got, want204Response)
	}
	rest, err := readUntilClose(c, testTimeout)
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if rest != "" {
		t.Errorf("trailing bytes = %q, want none", rest)
	}
}
