# 01: 204 Response drops its close announcement

**What to build:** The fixed 204 Response becomes a 204 status line followed by an empty line — no `Connection` line, no `Date` header — sent verbatim on every connection. Behavior is otherwise unchanged: request bytes drained, one response, then a clean close. This is the prefactor that makes persistence possible without ever varying the response: later tickets only change when the close happens, never what is sent. The raw-client test helper learns to drive one request→response roundtrip without reading until close, so later tickets can reuse a socket.

**Blocked by:** None (can start immediately)

**Status:** resolved

- [x] The response is exactly a 204 status line and an empty line — no `Connection` line, no `Date` — byte-identical on every connection
- [x] Existing behavior stands: client bytes drained before responding, one response per connection, then a clean close (no reset)
- [x] Tests assert the response bytes via an independent literal in the test code, never derived from the server
- [x] The raw-client test helper can perform a single roundtrip on an open socket and read exactly one response, leaving the connection reusable for follow-up requests in later tickets

## Comments

- Implemented on `ticket/01-204-response-drops-close-announcement` (TDD: red on the new independent response literal, green on the fixed bytes). The raw-client helper is now `roundTrip` (one request→response on an open socket, exactly one response read, socket left reusable) with `exchange` rebuilt as roundTrip + read-to-clean-EOF, so every existing test also proves nothing extra is sent and the close is clean.

## Answer

Resolved on integration branch `integration/unified-delay` (merge `5a32b90`, feature commit `0965a6e` "feat(server): 204 Response drops its close announcement"). The 204 Response is exactly `HTTP/1.1 204 No Content\r\n\r\n` — no `Connection` line, no `Date` — asserted via the independent `want204Response` literal; behavior otherwise unchanged (drain-then-respond, one response, clean close); `roundTrip`/`readUntilClose` test helpers ready for persistence in ticket 02.
