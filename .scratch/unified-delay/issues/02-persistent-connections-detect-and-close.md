# 02: Persistent connections with detect-and-close fallback

**What to build:** A unified-delay probe runs multiple sequential request→response roundtrips on one connection and measures handshake-free samples. A request head that ends cleanly at the terminator and carries no body indicators (`Content-Length`, `Transfer-Encoding`) and no `Connection: close` gets its 204 and the connection stays open for the next request. Anything ambiguous — body indicators, garbage or drain-cap input, partial input, explicit close — gets its 204 followed by a clean close: today's one-shot semantics, so request/response pairing can never desynchronize and no client can extract phantom 204s. Bytes past a request's terminator are the next request, so a pipelined burst gets one 204 per request, in order. Persistence scans terminators and indicator tokens only — requests are never parsed (per the TCP-level-HTTP ADR and the persistent-connections ADR).

**Blocked by:** 01

**Status:** ready-for-agent

- [ ] A clean bodyless request head (terminator hit, no body indicators, no `Connection: close`) gets its 204 and the connection stays open for the next request
- [ ] Sequential roundtrips on one connection each get the same fixed 204 Response — a unified-delay probe measures later roundtrips without the TCP handshake
- [ ] A head with body indicators, garbage or drain-cap input, partial input, or `Connection: close` gets its 204 followed by a clean close (one-shot fallback, never a desync)
- [ ] Bytes past a request's terminator are carried over as the next request; a pipelined burst gets one 204 per request, in order
- [ ] Persistence relies only on terminator and indicator scans — no request parsing anywhere
- [ ] Raw-socket tests through the serve seam cover multi-roundtrip on one connection, every one-shot fallback, pipelined carryover, and the exact fixed response bytes in every case
