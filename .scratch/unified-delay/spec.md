# Spec: unified-delay support

Status: resolved

## Problem Statement

A unified-delay probe (e.g. mihomo with `unified-delay: true`) measures pure round-trip time by running more than one request→response roundtrip on a single connection and timing only the later ones, so the TCP handshake is excluded from the sample. gen204 closes every connection after one response, so every measurement against it includes connection setup: unified-delay probes cannot get a handshake-free sample from gen204 at all, and the reference endpoint meant to measure network time instead measures network time plus TCP setup.

## Solution

gen204 keeps a connection open for further roundtrips whenever the request is unambiguous, answering every request with the same fixed 204 Response — so a unified-delay probe runs its roundtrips on one connection and measures pure round-trip time. Ambiguity degrades to today's one-shot behavior (respond, then close), so request/response pairing can never corrupt and no client can extract phantom 204s. Connection lifetime is bounded by an idle deadline, never by a request count; probing with the TCP handshake included stays available simply by using one connection per sample. Nothing about the response changes except that it no longer announces a close.

## User Stories

1. As a unified-delay probe, I want several request→response roundtrips on one connection, so that my sample excludes the TCP handshake and measures pure round-trip time.
2. As a unified-delay probe, I want every roundtrip answered with the same fixed 204 Response after the same server work, so that my later samples differ only in network time.
3. As a unified-delay probe, I want persistence to work with a plain HTTP/1.1 request and no special keep-alive bytes, so that my standard client works unmodified.
4. As a unified-delay probe, I want one response per request, in order, on a reused connection, so that I can pair each timing with the response that answers it.
5. As a unified-delay probe, I want throttling to apply to every one of my roundtrips, so that the traffic limit means the same thing whether I reuse a connection or not.
6. As an RTT probe, I want a fresh connection per measurement to include the TCP handshake, so that a one-connection-per-sample probe still measures the full client-visible round trip.
7. As an RTT probe, I want the first roundtrip on a connection to see identical server behavior to later ones, so that handshake-inclusive and handshake-free samples differ only in the handshake.
8. As an RTT probe, I want `Connection: close` honored, so that I can force one-shot semantics when I want a clean close at a known point.
9. As an RTT probe, I want a connection cleanly closed when its lifetime ends (close requested, ambiguous input, or idle deadline), so that my measurement ends at a well-defined point and never hangs.
10. As an RTT probe, I want garbage, partial, or empty input to still yield exactly one 204, so that I can probe with arbitrary payloads. Input that never completes still yields its 204 when the idle deadline fires.
11. As an RTT probe, I want requests whose framing is ambiguous (a body is indicated) answered and the connection closed, so that I never experience mispaired responses.
12. As an RTT probe, I want bytes I send past a request's terminator treated as my next request, so that a pipelined burst still gets one 204 per request.
13. As an RTT probe, I want a connection that stops sending to be closed after a bounded idle wait, so that my probe never hangs and the service never accumulates stale connections.
14. As an RTT probe, I want an idle timeout with no request in flight to close without emitting anything, so that I never measure a 204 that no request asked for.
15. As a service operator, I want the traffic limit to count every emitted 204 regardless of connection, so that aggregate output stays within budget no matter how probes reuse connections.
16. As a service operator, I want idle connections bounded without new configuration, so that exposure stays predictable with the flags I already have.
17. As a service operator, I want throttled responses to still arrive as 204s (just later) on reused connections, so that throttling never corrupts samples with failures.
18. As a service operator, I want the service to keep accepting connections while others wait on budget or idle, so that one client's behavior never blocks another's.
19. As a maintainer, I want request handling to never parse requests, so that there is no request-shaped attack surface at all — persistence relies on scans for terminators and indicator tokens only.
20. As a maintainer, I want the 204 Response to remain a single fixed byte sequence, so that response immutability survives the persistence change.
21. As a maintainer, I want persistence to degrade to one-shot behavior on any ambiguity, so that no client can desynchronize request/response pairing or extract phantom 204s at the traffic limit's expense.
22. As a maintainer, I want the connection-lifetime rules recorded in an ADR, so that future readers don't "fix" persistence away as an accident.
23. As a maintainer, I want idle-deadline behavior testable without real multi-second waits, so that the suite stays fast.
24. As a maintainer, I want tests to assert only externally visible behavior over a real socket, so that internal refactors don't break the suite.
25. As a maintainer, I want the real client's behavior verified, not assumed, so that mihomo's unified-delay mode is proven against gen204 end to end.
26. As a maintainer, I want the deliberate deviations from RFC-expected behavior recorded together, so that measurement purity is documented as intent.
27. As a build engineer, I want the change stdlib-only and CGO-free as before, so that the binary stays static and auditable.

## Implementation Decisions

- The server module is modified, not extended: an accepted connection becomes a per-request cycle (drain → respond → persist or close) instead of drain → respond → close. The serve seam keeps its single context-plus-listener signature; nothing new appears on the public surface.
- Persistence rule, scan-based and never parsing: the connection stays open for the next request only if the request head ended cleanly at the request terminator and carried no body indicators (`Content-Length`, `Transfer-Encoding` — case-insensitive token scans) and no `Connection: close` token. Every other outcome — indicators present, garbage or drain-cap input, partial input, explicit close — is one-shot: respond, then close.
- The response stays one fixed byte sequence — a 204 status line and an empty line — with no `Connection` line and no `Date` header. It is sent verbatim on every request, including the one-shot fallback; `Connection: close` is never echoed even when we close.
- Bytes buffered past a request's terminator belong to the next request and are carried over within the connection's cycle; pipelined requests each get their 204, in order.
- All waiting for client bytes — the first request and between requests — is bounded by an idle deadline of about ten seconds, a constant like the existing drain cap. On expiry: a request in flight gets its 204, then the connection closes; an idle connection closes with no response. A response must never exist without a request.
- The idle deadline travels to the server the same way the traffic limit does — carried on the serve seam's context, per the throttle's precedent — so the signature stays single and tests inject a short deadline without new knobs. Production always uses the constant; no flag, no configuration.
- Throttling is unchanged: one traffic-limit slot per 204 emitted, across all roundtrips and all connections; the slot after an emission opens one interval after the emission actually happened.
- HTTP/1.0 clients are not special-cased: they close after their response, which the persistence cycle handles as an end-of-input on the next read.
- Constraints from the TCP-level-HTTP ADR stand unchanged: no `net/http`, no request parsing, no `Date` header, fixed bytes, drain-before-respond (unread socket-buffer bytes cause resets that destroy the response). The persistent-connections ADR supersedes only the close-per-request consequence and records the lifetime rules above.

## Testing Decisions

- A good test proves external behavior: bytes on a socket and connection lifecycle (clean EOF, never a reset), never internal call structure or timing internals.
- All behavior is tested through the existing serve seam over loopback TCP with an ephemeral port and a raw client. No new seams; the idle deadline is injected through the seam's context, mirroring how the traffic limit is injected today.
- Modules tested: the server package (all persistence behavior through the seam); the throttle package is unchanged and its tests stand as-is.
- Prior art: the existing raw-client exchange helper and table-driven input-variation tests; the expected response bytes are an independent literal in the tests, never derived from the server.
- New coverage: multiple roundtrips on one connection (each answered with the fixed 204); every one-shot fallback (body indicators, garbage, partial input, `Connection: close`); pipelined carryover (one 204 per request, in order); idle-deadline behavior both in flight (204 then close) and idle (silent close); throttle pacing across several roundtrips on one connection; exact fixed response bytes in every case.
- Timing assertions use real time with tolerant bounds (lower bounds that prove pacing, generous upper bounds), never tick-exact waits; a deterministic seam is the escalation if bounds prove flaky, not before — the throttle tests are the precedent.
- Manual acceptance: run mihomo's urltest with `unified-delay: true` against a local gen204 and record the config snippet and observed delays, proving the target client actually gets handshake-free samples.

## Out of Scope

- Keep-alive policy beyond the ADR's persistence rules: no negotiation, no idle-timeout flag, no per-connection request caps, no connection accounting or metrics
- TLS/HTTPS, HTTP/2, or any protocol upgrade or negotiation
- Request parsing, routing, methods, status codes other than the fixed 204
- Connection pooling, multiplexing, or any client-side connection management
- Per-client or per-IP rate limiting (the traffic limit is aggregate-only)
- Shedding/rejection modes (429s, drops) — throttling is the only overload behavior
- Metrics, logging, admin endpoints, health endpoints
- Config files or environment-variable configuration (flags only)
- Graceful shutdown beyond context cancellation of the accept loop

## Further Notes

- Deliberate deviations from RFC-expected behavior are recorded across two ADRs: the TCP-level-HTTP ADR (no `net/http`, no parsing, no `Date`, fixed bytes, drain-before-respond) and the persistent-connections ADR (connection lifetime rules, one fixed response without a `Connection` line). Do not "fix" either.
- Glossary vocabulary applies: the fixed reply is the **204 Response**; consumers are **RTT probes** and **Unified-delay probes**; the ceiling is the **traffic limit** (never "rate limit"); overload behavior is **throttling**, never shedding.
- This spec details the unified-delay feature; the service-level contract in the gen204-service spec was amended in the same session to match, and implementation is tracked as this feature's tickets 01–04. Where the two overlap, this spec is the detailed source for this feature.
- Measurement purity remains the point of the service: persistence must never add per-response variability. Every roundtrip does the same server work as every other.

## Comments

- Implemented in full on integration branch `integration/unified-delay` (tickets 01–04 resolved there, one ticket branch each with TDD; code-review fix pass on both axes merged as `85b2e37`). The spec axis found one gap — the Testing Decisions' required throttle-pacing coverage across several roundtrips on one connection — fixed in `9538150`; the standards axis raised one judgement call (duplicated clean-close test tail), also fixed there.
- Implementation notes recorded where the decisions were made: the idle deadline travels via a small `internal/idle` carrier package mirroring the throttle precedent (keeps `internal/server` exports at `Serve` alone) — see ticket 03's Answer; garbage that happens to contain the request terminator is treated as a head, the necessary consequence of the scan-only rule (one 204 per terminator chunk, pairing never desynchronizes) — see ticket 02's comments.
