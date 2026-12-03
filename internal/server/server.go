// Package server answers every request with one fixed 204 Response. Heads are scanned, never
// parsed (ADR-0001); connections persist while framing stays unambiguous (ADR-0002).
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

// response204 is sent verbatim: no Connection or Date header (deliberate RFC 7231 deviation,
// ADR-0001), and the close is never announced in the response (ADR-0002).
var response204 = []byte("HTTP/1.1 204 No Content\r\n\r\n")

// requestTerminator ends a request head; the stream is scanned for it,
// never parsed.
var requestTerminator = []byte("\r\n\r\n")

// drainCap bounds the client bytes accumulated for one request before
// answering anyway.
const drainCap = 8 << 10

// idleDeadline bounds every wait for client bytes before the connection
// closes; tests inject a shorter one through the context (see package idle).
const idleDeadline = 10 * time.Second

// Serve answers every request on l with one 204 Response and returns nil when ctx is cancelled.
// ctx may carry a Throttle and an idle-deadline override (see throttle.InContext, idle.InContext).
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

// serveConn answers c's requests one at a time: read a request's bytes (never parsing), write
// the 204 Response in a throttle slot, then hold for the next request or close — never without a request.
func serveConn(c net.Conn, th *throttle.Throttle, idleWait time.Duration) {
	defer c.Close()
	var carry []byte
	for answered := false; ; {
		head, rest, end := readRequest(c, carry, idleWait)
		carry = rest
		if len(head) == 0 && (end == endIdle || answered) {
			return // nothing asked, nothing sent
		}
		// The empty first input is still the probe's request and gets the
		// connection's one 204 Response.
		if err := respond(c, th); err != nil {
			return
		}
		answered = true
		if len(head) == 0 || end != endTerminator || hasIndicators(head) {
			return // ambiguous framing: answer once, then close
		}
	}
}

// respond writes the 204 Response in a throttle slot: throttling delays
// the write, never drops it.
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

// readRequest accumulates exactly one request's bytes from carry and c (never parsing) until the
// terminator, the drain cap, or end of input — bounded by the idle deadline — and reports how it ended.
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

// hasIndicators reports whether a request head carries a body indicator (Content-Length, Transfer-Encoding)
// or Connection: close. It errs toward ambiguity: a false match costs persistence, never pairing.
func hasIndicators(head []byte) bool {
	folded := bytes.ToLower(head)
	folded = bytes.ReplaceAll(folded, []byte(" "), nil)
	folded = bytes.ReplaceAll(folded, []byte("\t"), nil)
	return bytes.Contains(folded, []byte("content-length")) ||
		bytes.Contains(folded, []byte("transfer-encoding")) ||
		bytes.Contains(folded, []byte("connection:close"))
}
