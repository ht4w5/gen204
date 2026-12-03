# 03: Idle deadline bounds all client-byte waiting

**What to build:** No wait for client bytes is ever unbounded. All waiting — the first request and between requests on a persistent connection — ends at an idle deadline (production constant, about ten seconds, in the spirit of the drain cap; no new flag). On expiry with a request in flight (a probe holding its write side open), that request's 204 is emitted and the connection closes — the recorded issue-03 decision. On expiry with no request in flight (an idle persistent connection), the connection closes with no response: a 204 must never exist without a request. The deadline travels on the serve seam's context the same way the traffic limit does, so the seam keeps its single signature and tests inject short deadlines without multi-second waits.

**Blocked by:** 02

**Status:** ready-for-agent

- [ ] Every wait for client bytes — first request and between requests — ends at the idle deadline
- [ ] On expiry with a request in flight: the pending 204 is emitted, then the connection closes cleanly
- [ ] On expiry with no request in flight: the connection closes with no response (never a phantom 204)
- [ ] Production uses a constant deadline (about ten seconds); no new flag or configuration
- [ ] The deadline is injectable through the serve seam's context, mirroring how the traffic limit travels; tests use short values and never wait multi-second real times
- [ ] Serve-seam tests cover both expiry cases: in-flight 204-then-close and silent idle close
