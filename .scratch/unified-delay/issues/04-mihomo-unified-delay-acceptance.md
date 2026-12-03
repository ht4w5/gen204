# 04: mihomo unified-delay acceptance run

**What to build:** Proof that the target client actually benefits: run mihomo's urltest with `unified-delay: true` against a local gen204 and observe a stable delay that excludes the TCP handshake. The run is the end-to-end acceptance of this feature — the wire behavior is covered by tickets 01–03's suites; this ticket verifies the real unified-delay probe, not an assumption about it.

**Blocked by:** 02

**Status:** resolved

- [x] mihomo urltest with `unified-delay: true` runs against local gen204 and reports a stable delay across repeated runs
- [x] The reported delay excludes the TCP handshake — verified against a handshake-inclusive baseline (one connection per sample) showing the expected setup-time difference
- [x] The mihomo config snippet and the observed numbers are recorded in this ticket's comments

## Comments

- (record the config snippet and observed delay numbers here after the run)
- Acceptance run (mihomo Meta v1.19.34 against local gen204 `build/gen204 -listen 127.0.0.1:20480`). To make the handshake measurable on loopback, everything ran inside a user+net namespace (`unshare -rn`) with loopback shaped `tc qdisc add dev lo root netem delay 20ms`: a round trip is then exactly 40ms and the TCP handshake costs exactly one round trip (40ms) more.
- mihomo config snippet (the only knob that varies between the two arms is `unified-delay`):

  ```yaml
  mode: global
  unified-delay: true        # baseline arm: false
  external-controller: 127.0.0.1:19090
  log-level: info
  proxies:
    - name: probe
      type: direct
  proxy-groups:
    - name: urltest
      type: url-test
      url: http://127.0.0.1:20480/gen204
      interval: 2
      lazy: false
      proxies:
        - probe
  ```

- Observed delays (url-test health check, 6 checks per run, 3 runs per arm; forced `GET /group/urltest/delay` agreed on every run):

  | arm | run 1 | run 2 | run 3 |
  | --- | --- | --- | --- |
  | `unified-delay: true` | 40, 40, 40, 40, 40, 40 ms | 40, 40, 40, 40, 40, 40 ms | 40, 40, 40, 40, 40, 40 ms |
  | `unified-delay: false` | 80, 80, 80, 80, 80, 80 ms | 80, 80, 80, 80, 80, 80 ms | 80, 80, 80, 80, 80, 80 ms |

- The reported delay excludes the TCP handshake: 40ms is exactly the pure round trip, and the handshake-inclusive baseline reports 80ms — the expected setup-time difference of one round trip. Packet capture (`tcpdump -i lo port 20480`) shows the mechanism, not just the numbers: with `unified-delay: true` every health check runs **two `HEAD` roundtrips on one connection** (mihomo's Go client reuses the connection gen204 kept open) and times the later one; with `unified-delay: false` every check is **one roundtrip on a fresh connection**, so the sample carries the handshake. Every response on the wire is the fixed `HTTP/1.1 204 No Content\r\n\r\n`, identical across all roundtrips.
- Operational notes for re-running: mihomo's url-test checker is lazy by default ("Skip once health check because we are lazy") — `lazy: false` makes the group probe on every interval; delay history lives on the child proxy (`GET /proxies/probe`), not the group; `GET /group/urltest/delay` forces one measurement. Harness and captures were throwaway, kept outside the repo under `../gen204-worktrees/ticket-04-run/`.

## Answer

Resolved on integration branch `integration/unified-delay` (acceptance run only — no code changes; wire behavior is covered by tickets 01–03's suites). All acceptance boxes checked and verified against the real client: mihomo urltest with `unified-delay: true` reports a stable handshake-free delay (40ms = shaped RTT) across 18/18 checks in 3 runs, and the handshake-inclusive baseline (`unified-delay: false`, one connection per sample) reports 80ms — the expected one-RTT setup-time difference. Captures confirm two roundtrips per connection in unified mode vs one per connection in the baseline; the config snippet and full numbers are in this ticket's comments.
