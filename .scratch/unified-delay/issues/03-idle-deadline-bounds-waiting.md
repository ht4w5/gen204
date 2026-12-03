# 03: Idle deadline bounds all client-byte waiting

**What to build:** No wait for client bytes is ever unbounded. All waiting — the first request and between requests on a persistent connection — ends at an idle deadline (production constant, about ten seconds, in the spirit of the drain cap; no new flag). On expiry with a request in flight (a probe holding its write side open), that request's 204 is emitted and the connection closes — the recorded issue-03 decision. On expiry with no request in flight (an idle persistent connection), the connection closes with no response: a 204 must never exist without a request. The deadline travels on the serve seam's context the same way the traffic limit does, so the seam keeps its single signature and tests inject short deadlines without multi-second waits.

**Blocked by:** 02

**Status:** resolved

- [x] Every wait for client bytes — first request and between requests — ends at the idle deadline
- [x] On expiry with a request in flight: the pending 204 is emitted, then the connection closes cleanly
- [x] On expiry with no request in flight: the connection closes with no response (never a phantom 204)
- [x] Production uses a constant deadline (about ten seconds); no new flag or configuration
- [x] The deadline is injectable through the serve seam's context, mirroring how the traffic limit travels; tests use short values and never wait multi-second real times
- [x] Serve-seam tests cover both expiry cases: in-flight 204-then-close and silent idle close

## Comments

- Implemented on `ticket/03-idle-deadline-bounds-waiting` (TDD: red on both expiry cases, green on the bounded waits). `readRequest` sets a read deadline per wait phase and classifies expiry as `endIdle`; `serveConn` answers the in-flight request then closes, or closes silently with nothing in flight. The deadline rides the serve seam's context via `internal/idle` (`InContext`/`FromContext`, exactly mirroring the throttle precedent so `internal/server` still exports only `Serve`); production uses the `idleDeadline` constant and `cmd/gen204` is untouched (no flag). Tests inject 250ms and assert tolerant 0.9× lower bounds plus generous upper bounds.

## Answer

Resolved on integration branch `integration/unified-delay` (merge `4e3d12e`, feature commit `e208094` "feat(server): idle deadline bounds all client-byte waiting"). All acceptance boxes checked and verified: both wait phases (first request, between requests) end at the idle deadline; in-flight input at expiry yields its 204 then a clean close; no-in-flight expiry closes silently — before any request and between requests alike; production constant of ten seconds with no new flag or configuration; injection through the serve seam's context (`idle.InContext`, mirroring `throttle.InContext`) with 250ms test values and no multi-second waits in the suite.
