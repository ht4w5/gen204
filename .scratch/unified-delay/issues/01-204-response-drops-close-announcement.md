# 01: 204 Response drops its close announcement

**What to build:** The fixed 204 Response becomes a 204 status line followed by an empty line — no `Connection` line, no `Date` header — sent verbatim on every connection. Behavior is otherwise unchanged: request bytes drained, one response, then a clean close. This is the prefactor that makes persistence possible without ever varying the response: later tickets only change when the close happens, never what is sent. The raw-client test helper learns to drive one request→response roundtrip without reading until close, so later tickets can reuse a socket.

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] The response is exactly a 204 status line and an empty line — no `Connection` line, no `Date` — byte-identical on every connection
- [ ] Existing behavior stands: client bytes drained before responding, one response per connection, then a clean close (no reset)
- [ ] Tests assert the response bytes via an independent literal in the test code, never derived from the server
- [ ] The raw-client test helper can perform a single roundtrip on an open socket and read exactly one response, leaving the connection reusable for follow-up requests in later tickets
