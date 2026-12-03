# 02: Persistent connections with detect-and-close fallback

**What to build:** A unified-delay probe runs multiple sequential request→response roundtrips on one connection and measures handshake-free samples. A request head that ends cleanly at the terminator and carries no body indicators (`Content-Length`, `Transfer-Encoding`) and no `Connection: close` gets its 204 and the connection stays open for the next request. Anything ambiguous — body indicators, garbage or drain-cap input, partial input, explicit close — gets its 204 followed by a clean close: today's one-shot semantics, so request/response pairing can never desynchronize and no client can extract phantom 204s. Bytes past a request's terminator are the next request, so a pipelined burst gets one 204 per request, in order. Persistence scans terminators and indicator tokens only — requests are never parsed (per the TCP-level-HTTP ADR and the persistent-connections ADR).

**Blocked by:** 01

**Status:** resolved

- [x] A clean bodyless request head (terminator hit, no body indicators, no `Connection: close`) gets its 204 and the connection stays open for the next request
- [x] Sequential roundtrips on one connection each get the same fixed 204 Response — a unified-delay probe measures later roundtrips without the TCP handshake
- [x] A head with body indicators, garbage or drain-cap input, partial input, or `Connection: close` gets its 204 followed by a clean close (one-shot fallback, never a desync)
- [x] Bytes past a request's terminator are carried over as the next request; a pipelined burst gets one 204 per request, in order
- [x] Persistence relies only on terminator and indicator scans — no request parsing anywhere
- [x] Raw-socket tests through the serve seam cover multi-roundtrip on one connection, every one-shot fallback, pipelined carryover, and the exact fixed response bytes in every case

## Comments

- Implemented on `ticket/02-persistent-connections-detect-and-close` (TDD: red on multi-roundtrip and pipelined carryover, green on the per-request cycle). `serveConn` runs a drain→respond→persist-or-close cycle over `readRequest` (terminator/cap/end-of-input, carryover returned to the cycle) and `hasIndicators` (case-insensitive token scan for `Content-Length`/`Transfer-Encoding`/`Connection: close`, spaces ignored, erring toward one-shot). End of input between requests closes silently; the empty first input still gets its one 204 (story 10). Throttle tests: `sendProbeRequest` now finishes its send (one-sample-per-connection probe mechanics); pacing assertions untouched. Note: garbage/partial one-shot cases end at the client's end-of-input here; the held-write-side variant arrives with ticket 03's idle deadline.

## Answer

Resolved on integration branch `integration/unified-delay` (merge `b675716`, feature commit `bbbe7d7` "feat(server): persistent connections with detect-and-close fallback"). All acceptance boxes checked and verified over loopback TCP through the unchanged serve seam: sequential roundtrips each answered with the fixed 204 Response; every one-shot fallback (body indicators, `Connection: close` in any case, garbage, drain-cap, partial input) answered once then cleanly closed with the client's write side held open; pipelined carryover one 204 per request in order; an ambiguous request never answers pipelined bytes behind it; scans only, never parsing.
