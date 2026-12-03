# Persistent connections for unified-delay probes

Some RTT probes — notably mihomo's "unified-delay" mode — measure latency by running more than one roundtrip on a single connection so the TCP handshake is excluded from the sample. gen204 previously closed after one response, making that impossible (ADR-0001 explicitly deferred this: "don't add keep-alive without revisiting what probes measure" — this ADR is that revisit). We adopt HTTP/1.1-style default persistence, still with no `net/http` and no request parsing: after a request head that ends cleanly at the terminator and carries no body indicators (`Content-Length`/`Transfer-Encoding`) and no `Connection: close` token, the connection stays open for the next request. Anything else falls back to the original one-shot respond-and-close. The 204 Response drops its `Connection: close` line and remains one fixed byte sequence, sent verbatim.

## Considered Options

- **Persistence only when the request says `Connection: keep-alive`.** Rejected: HTTP/1.1 clients (Go `net/http`, mihomo) rely on implicit persistence and never send that token — the feature would exist but the target client couldn't use it.
- **Parse `Content-Length` and skip the body.** Rejected: crosses ADR-0001's never-parse line, and doesn't cover `Transfer-Encoding: chunked` anyway.
- **Trust every request to be bodyless; keep scanning only for the terminator.** Rejected: a body would desync the request stream, silently mispairing every later response on the connection and letting one client extract phantom 204s at the traffic limit's expense. Detect-and-close makes desync impossible by construction.
- **Two response variants (echo `Connection: close` when closing).** Rejected: the 204 Response must stay byte-identical every time.

## Consequences worth remembering

- ADR-0001's "connections close per request" consequence is superseded. Its other decisions stand: no `net/http`, no request parsing, no `Date` header, fixed bytes, drain-before-respond.
- Handshake-inclusive measurement is now the probe's choice: one connection per sample. Probes that reuse a connection get handshake-free samples — that is the point of the feature.
- Connection lifetime is bounded by an idle deadline while waiting for client bytes (first request included), never by a request count; the traffic limit already bounds emission volume. A client that holds its write side open gets its 204 when the deadline fires — this resolves the issue-03 stall at the cost of a fixed delay floor for such probes. An idle timeout with no request in flight closes without emitting a 204 (a response must never exist without a request).
- Bytes buffered past a request's terminator belong to the next request and are carried over; pipelined requests each get their 204 in order.
- Throttling is unchanged: one traffic-limit slot per 204 emitted, however many roundtrips the connection carries.
- HTTP/1.0 clients are not special-cased: they close after their response, which our persistence handles as an EOF on the next read.
