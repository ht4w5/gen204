// Package server answers every request on an accepted connection with
// one fixed 204 Response. Requests are scanned for framing cues and
// discarded, never parsed (ADR-0001); a connection persists across
// unambiguous requests and closes otherwise (ADR-0002).
package server

import (
	"bytes"
	"context"
	"errors"
	"net"
	"os"
	"time"

	"github.com/ht4w5/gen204/internal/idle"
	"github.com/ht4w5/gen204/internal/throttle"
)

// response204 is the fixed 204 Response: a 204 status line and an empty
// line — no Connection line, no Date header (deliberate RFC 7231
// deviation, ADR-0001). It is sent verbatim on every connection; when
// the connection closes, that is never announced in the response
// (ADR-0002).
var response204 = []byte("HTTP/1.1 204 No Content\r\n\r\n")

// requestTerminator marks the end of a request head. The stream is never
// parsed; scanning only looks for these bytes.
var requestTerminator = []byte("\r\n\r\n")

// drainCap bounds how many client bytes are accumulated for one request
// before answering anyway.
const drainCap = 8 << 10

// idleDeadline bounds every wait for client bytes — the first request
// and between requests — before the connection is closed. Production
// always uses this constant; tests inject a shorter deadline through
// the serve seam's context (see package idle).
const idleDeadline = 10 * time.Second

// Serve accepts connections on l and answers every request on each with
// one 204 Response. A connection persists across requests while framing
// stays unambiguous and closes otherwise (ADR-0002); every wait for
// client bytes ends at the idle deadline. It serves until ctx is
// cancelled or Accept fails; on cancellation Serve closes l and returns
// nil. A Throttle carried by ctx throttles the responses (see
// throttle.InContext), and an idle deadline carried by ctx overrides
// the constant (see idle.InContext).
func Serve(ctx context.Context, l net.Listener) error {
	th := throttle.FromContext(ctx)
	idleWait := idleDeadline
	if d, ok := idle.FromContext(ctx); ok && d > 0 {
		idleWait = d
	}
	served := make(chan struct{})
	defer close(served)
	go func() {
		select {
		case <-ctx.Done():
			l.Close()
		case <-served:
		}
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		go serveConn(c, th, idleWait)
	}
}

// serveConn runs the per-request cycle on c: read one request's bytes —
// never parsing — write the 204 Response inside the throttle's slot,
// then hold the connection for the next request or close it. Each
// request is answered exactly once, in order; every wait for client
// bytes ends at the idle deadline, where a request in flight gets its
// 204 and an idle connection closes silently — a 204 Response never
// exists without a request.
func serveConn(c net.Conn, th *throttle.Throttle, idleWait time.Duration) {
	defer c.Close()
	var carry []byte
	for answered := false; ; {
		head, rest, end := readRequest(c, carry, idleWait)
		carry = rest
		if len(head) == 0 && (end == endIdle || answered) {
			return // nothing in flight at the idle deadline, or input ended between requests: nothing asked, nothing sent
		}
		// The empty first input — the client connects and finishes its
		// send — is still a probe's request and gets the connection's one
		// 204 Response.
		if err := respond(c, th); err != nil {
			return
		}
		answered = true
		if len(head) == 0 || end != endTerminator || hasIndicators(head) {
			return // ambiguous framing: answer once, then close
		}
	}
}

// respond writes the 204 Response inside the throttle's slot —
// throttling delays the write, never drops it, and the next slot opens
// after this emission actually happened.
func respond(c net.Conn, th *throttle.Throttle) error {
	return th.Do(func() error {
		_, err := c.Write(response204)
		return err
	})
}

// requestEnd says how a request's bytes ended.
type requestEnd int

const (
	endTerminator requestEnd = iota // the head ended cleanly at the request terminator
	endInput                        // end of input or the byte cap cut the request short
	endIdle                         // the idle deadline fired before the request completed
)

// readRequest accumulates exactly one request's bytes from carry and c —
// never parsing — until the request terminator, the byte cap, or end of
// input, with the idle deadline bounding the wait. It returns the
// request's bytes, the bytes read past the terminator (the next
// request's start), and how the request ended.
func readRequest(c net.Conn, carry []byte, idleWait time.Duration) (head, rest []byte, end requestEnd) {
	buf := make([]byte, 1024)
	acc := carry
	if err := c.SetReadDeadline(time.Now().Add(idleWait)); err != nil {
		return acc, nil, endIdle
	}
	for {
		if h, r, ok := splitAtTerminator(acc); ok {
			return h, r, endTerminator
		}
		if len(acc) >= drainCap {
			return acc, nil, endInput
		}
		n, err := c.Read(buf)
		acc = append(acc, buf[:n]...)
		if err != nil {
			if n > 0 {
				continue // a final read can carry the terminator along with end of input
			}
			if errors.Is(err, os.ErrDeadlineExceeded) {
				return acc, nil, endIdle
			}
			return acc, nil, endInput
		}
	}
}

// splitAtTerminator cuts acc at the first request terminator.
func splitAtTerminator(acc []byte) (head, rest []byte, ok bool) {
	i := bytes.Index(acc, requestTerminator)
	if i < 0 {
		return acc, nil, false
	}
	end := i + len(requestTerminator)
	return acc[:end], acc[end:], true
}

// hasIndicators reports whether a request head carries a body indicator
// (Content-Length, Transfer-Encoding) or asks for a close (Connection:
// close). The head is never parsed: this is a case-insensitive token
// scan over the raw bytes, spaces ignored. The scan errs toward
// ambiguity — a false match only costs persistence (the connection
// closes after its 204), it can never desynchronize pairing.
func hasIndicators(head []byte) bool {
	folded := bytes.ToLower(head)
	folded = bytes.ReplaceAll(folded, []byte(" "), nil)
	folded = bytes.ReplaceAll(folded, []byte("\t"), nil)
	return bytes.Contains(folded, []byte("content-length")) ||
		bytes.Contains(folded, []byte("transfer-encoding")) ||
		bytes.Contains(folded, []byte("connection:close"))
}
