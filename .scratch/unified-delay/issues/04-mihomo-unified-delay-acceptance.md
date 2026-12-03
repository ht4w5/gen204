# 04: mihomo unified-delay acceptance run

**What to build:** Proof that the target client actually benefits: run mihomo's urltest with `unified-delay: true` against a local gen204 and observe a stable delay that excludes the TCP handshake. The run is the end-to-end acceptance of this feature — the wire behavior is covered by tickets 01–03's suites; this ticket verifies the real unified-delay probe, not an assumption about it.

**Blocked by:** 02

**Status:** ready-for-agent

- [ ] mihomo urltest with `unified-delay: true` runs against local gen204 and reports a stable delay across repeated runs
- [ ] The reported delay excludes the TCP handshake — verified against a handshake-inclusive baseline (one connection per sample) showing the expected setup-time difference
- [ ] The mihomo config snippet and the observed numbers are recorded in this ticket's comments

## Comments

- (record the config snippet and observed delay numbers here after the run)
