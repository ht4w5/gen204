package server_test

import (
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/ht4w5/gen204/internal/throttle"
)

// probeTimeout is deliberately generous: throttled responses arrive
// late by design, and the tests bound lateness from above only loosely.
const probeTimeout = 30 * time.Second

// probeResult is what one probe observed: the exact bytes received and
// when its response arrived, measured from the test's start.
type probeResult struct {
	response string
	arrived  time.Duration
	err      error
}

// probe dials one connection, sends a plain request, and records what
// came back; a throttled probe blocks until its response slot opens.
func probe(addr string, start time.Time) probeResult {
	got, err := exchange(addr, probeTimeout, sendProbeRequest)
	return probeResult{response: string(got), arrived: time.Since(start), err: err}
}

// sendProbeRequest writes one plain request head and finishes its send,
// the way a one-sample-per-connection RTT probe does.
func sendProbeRequest(c net.Conn) error {
	if _, err := io.WriteString(c, "GET / HTTP/1.1\r\nHost: example.test\r\n\r\n"); err != nil {
		return err
	}
	return c.(*net.TCPConn).CloseWrite()
}

// runProbes dials n connections concurrently, returning results in dial order.
func runProbes(t *testing.T, addr string, n int) []probeResult {
	t.Helper()
	start := time.Now()
	results := make([]probeResult, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = probe(addr, start)
		}()
	}
	wg.Wait()
	return results
}

// checkResponses asserts every probe got exactly the 204 Response:
// throttling delays, never sheds.
func checkResponses(t *testing.T, results []probeResult) {
	t.Helper()
	for i, r := range results {
		if r.err != nil {
			t.Errorf("probe %d: %v", i, r.err)
			continue
		}
		if r.response != want204Response {
			t.Errorf("probe %d response = %q, want %q", i, r.response, want204Response)
		}
	}
}

// arrivalSpan reports the earliest and latest response arrivals.
func arrivalSpan(results []probeResult) (earliest, latest time.Duration) {
	earliest = results[0].arrived
	latest = results[0].arrived
	for _, r := range results[1:] {
		if r.arrived < earliest {
			earliest = r.arrived
		}
		if r.arrived > latest {
			latest = r.arrived
		}
	}
	return earliest, latest
}

// spanFor is the pacing span of n responses at rate: ~(n-1)/rate seconds.
func spanFor(n int, rate float64) time.Duration {
	return time.Duration(float64(n-1) / rate * float64(time.Second))
}

// checkPacing asserts the responses span at least 0.9×(n-1)/rate seconds (the 0.9 tolerates jitter)
// and the last arrives within upper× that span: throttling may only delay, never stall.
func checkPacing(t *testing.T, results []probeResult, rate, upper float64) {
	t.Helper()
	earliest, latest := arrivalSpan(results)
	wantSpan := spanFor(len(results), rate)
	if span := latest - earliest; span < wantSpan*9/10 {
		t.Errorf("responses span %v, want at least %v (0.9 * %v pacing bound)", span, wantSpan*9/10, wantSpan)
	}
	if max := time.Duration(upper * float64(wantSpan)); latest > max {
		t.Errorf("latest response arrived after %v, want at most %v (%g * %v pacing bound)", latest, max, upper, wantSpan)
	}
}

func TestTrafficLimitPacesConcurrentProbesSmoothly(t *testing.T) {
	const rate = 4.0
	const probes = 5
	th, err := throttle.New(rate)
	if err != nil {
		t.Fatalf("New(%g): %v", rate, err)
	}
	addr := startServerWithThrottle(t, th)

	results := runProbes(t, addr, probes)
	checkResponses(t, results)

	// Even after the server was idle, N probes at limit R span ~(N-1)/R
	// seconds: idle time never banks slots.
	checkPacing(t, results, rate, 5)
}

func TestTrafficLimitCapsSequentialProbesToTheCeiling(t *testing.T) {
	const rate = 4.0
	const probes = 5
	th, err := throttle.New(rate)
	if err != nil {
		t.Fatalf("New(%g): %v", rate, err)
	}
	addr := startServerWithThrottle(t, th)

	start := time.Now()
	results := make([]probeResult, probes)
	for i := range probes {
		results[i] = probe(addr, start)
	}
	checkResponses(t, results)

	// Sequential probes face the same ~(N-1)/R span ceiling.
	checkPacing(t, results, rate, 5)
}

func TestTrafficLimitHonorsFractionalRates(t *testing.T) {
	const rate = 2.5 // one slot per 400ms
	const probes = 5
	th, err := throttle.New(rate)
	if err != nil {
		t.Fatalf("New(%g): %v", rate, err)
	}
	addr := startServerWithThrottle(t, th)

	results := runProbes(t, addr, probes)
	checkResponses(t, results)

	// The tight upper bound is what catches a floor to whole rates: a
	// 1/s pace would take 4s, well past the 2× bound.
	checkPacing(t, results, rate, 2)
}

func TestThrottledProbesAreDelayedNotRejected(t *testing.T) {
	const rate = 3.0
	const probes = 6
	th, err := throttle.New(rate)
	if err != nil {
		t.Fatalf("New(%g): %v", rate, err)
	}
	addr := startServerWithThrottle(t, th)

	results := runProbes(t, addr, probes)
	checkResponses(t, results)
	checkPacing(t, results, rate, 5)
}

func TestTrafficLimitKeepsAcceptingWhileProbesWait(t *testing.T) {
	const rate = 20.0 // one slot per 50ms
	const waiting = 24
	const late = 5
	th, err := throttle.New(rate)
	if err != nil {
		t.Fatalf("New(%g): %v", rate, err)
	}
	addr := startServerWithThrottle(t, th)

	start := time.Now()
	results := make([]probeResult, waiting+late)
	var wg sync.WaitGroup
	probeN := func(i int) {
		defer wg.Done()
		results[i] = probe(addr, start)
	}
	for i := range waiting {
		wg.Add(1)
		go probeN(i)
	}
	// The first batch needs ~1.2s at one slot per 50ms, so the late
	// dials land mid-queue and must still connect and be served.
	time.Sleep(100 * time.Millisecond)
	for i := waiting; i < waiting+late; i++ {
		wg.Add(1)
		go probeN(i)
	}
	wg.Wait()

	checkResponses(t, results)
	checkPacing(t, results, rate, 5)
}

func TestTrafficLimitOfZeroIsUnlimited(t *testing.T) {
	tests := []struct {
		name        string
		newThrottle func(t *testing.T) *throttle.Throttle
	}{
		{
			name: "zero rate",
			newThrottle: func(t *testing.T) *throttle.Throttle {
				th, err := throttle.New(0)
				if err != nil {
					t.Fatalf("New(0): %v", err)
				}
				return th
			},
		},
		{
			name:        "no traffic limit at all",
			newThrottle: func(t *testing.T) *throttle.Throttle { return nil },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			addr := startServerWithThrottle(t, tt.newThrottle(t))

			results := runProbes(t, addr, 8)
			checkResponses(t, results)

			_, latest := arrivalSpan(results)
			// At even one per second, eight probes would span seven
			// seconds: nothing may be held at all.
			if latest > 2*time.Second {
				t.Errorf("latest response arrived after %v, want unpaced (< 2s)", latest)
			}
		})
	}
}

// The traffic limit counts every emitted 204 Response regardless of connection reuse: roundtrips
// on one connection are paced exactly like one-connection-per-sample probes.
func TestTrafficLimitPacesRoundtripsOnOneConnection(t *testing.T) {
	const rate = 4.0
	const roundtrips = 5
	th, err := throttle.New(rate)
	if err != nil {
		t.Fatalf("New(%g): %v", rate, err)
	}
	addr := startServerWithThrottle(t, th)

	c := mustDial(t, addr)
	start := time.Now()
	results := make([]probeResult, roundtrips)
	for i := range roundtrips {
		got, err := roundTrip(c, probeTimeout, sendRequest)
		results[i] = probeResult{response: got, arrived: time.Since(start), err: err}
	}
	checkResponses(t, results)

	// Reused connection or not, the aggregate ceiling stands.
	checkPacing(t, results, rate, 5)
	if err := c.(*net.TCPConn).CloseWrite(); err != nil {
		t.Fatalf("close write: %v", err)
	}
	checkClosedClean(t, c)
}
