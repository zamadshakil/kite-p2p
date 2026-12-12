# When does a second delivery lane help?

> Historical 0.1 experiment. The 24 ms difference against the matched datagram controls changed direction on repetition. At 110 ms their fixed retry budget could expire inside the cut. The 0/12 count reflects that policy. It does not compare the underlying transports' maximum reliability. Use the [matched stream experiment](controls.md) for the newer clock, control and paired estimates.

**Version 0.1 archive.** Check out tag `v0.1.0` to use the original timer. See [version 0.2 measurements](evaluation.md) for the updated policy, native Rust and hosted results.

**12 December 2026 · Windows x64 · One machine · Experimental**
[Raw latency](../results/baseline/latency.csv) / [Gap trials](../results/baseline/interruption.csv) / [Summary](../results/baseline/summary.json) / [Duration sweep](../results/duration/breakdown.csv) / [Build](../results/build.txt)

At 10 ms of added delay per direction and a 24 ms interruption, Kite’s median final installation took **38.18 ms**. The stream-only control took **78.68 ms**. QUIC datagrams and UDP inside WireGuard with the same application retry budget were close to Kite at **38.36 and 39.27 ms**. A 110 ms interruption exhausted those two controls’ copies. The reliable stream still recovered in all 12 Kite trials. A 75 ms interruption favored the plain stream by about 2 ms on final installation.

## 1. What we measured

A single Windows 11 Pro Insider Preview build 26340 workstation with an Intel Core i7-1185G7, four physical cores, eight logical processors and 16 GB of memory hosted both endpoints. All outer sockets bound to IPv4 loopback. GOMAXPROCS and scheduling were left to the runtime. No CPU isolation or power control. [Build metadata](../results/build.txt) fixes the Go dependency versions. Rust 1.98.0 compiled a Wasm transition function hosted by wazero. QUIC controls used quic-go. WireGuard used wireguard-go and gVisor with a single-packet userspace bind. No OS tunnel or routes were installed. This is a user-space application experiment, not kernel or WAN performance.

**Independent variable.** Map complete snapshots to a stream, datagrams or both. Compare fresh movement and final installation separately. Keep the authentication profile, endpoint implementation and record lengths equal where possible. WireGuard uses its own protocol with no extra PSK. The same credentials are not available across these families.

**Timer.** Request/receipt samples use [QueryPerformanceCounter](https://learn.microsoft.com/en-us/windows/win32/sysinfo/acquiring-high-resolution-time-stamps) on Windows. An earlier coarse-clock pilot produced zero-duration observations and was excluded. Gap times use process-local Go monotonic elapsed time in microseconds. Timed sleeps and queues can overshoot. The timer’s output unit does not imply measurement accuracy at that granularity.

## 2. Connection and steady state

12 shuffled blocks per size and path. Listeners, userspace devices, Wasm initialization and credentials were ready before timing. Cold starts just before dialing or first payload for the lazy WireGuard handshake and ends at the first application receipt. The byte column counts both directions of outer UDP payloads observed by that point, including application traffic and protocol overhead. It excludes IP/UDP headers. TCP has no equivalent counter. Fractional medians arise from an even sample count.

Each connection omitted eight settling exchanges then made 80 closed-loop requests with one outstanding record and an 11-byte reply. Each row contains 12 cold and 960 warm observations. Warm p95 is nearest rank. Range shows the smallest and largest per-round warm medians. Request sizes include the 11-byte header. Raw controls return the header with a reply bit and zero body length. Kite also validates, installs and replies through Rust and its host. This is a minimum processing control. The no-loss microbenchmark sends each request once, without application recovery scheduling.

| Path | Bytes | Cold ms | UDP bytes | Warm µs | p95 µs | Block range µs |
|---|---:|---:|---:|---:|---:|---:|
| Kite TCP | 64 | 6.474 | — | 115.40 | 205.60 | 103.8–142.0 |
| Kite commit | 64 | 8.382 | 19167.5 | 240.75 | 471.30 | 201.9–338.0 |
| Kite preview | 64 | 8.441 | 19166.5 | 206.20 | 437.20 | 192.1–244.4 |
| QUIC classical | 64 | 3.338 | 4126.5 | 229.35 | 391.80 | 186.6–273.4 |
| QUIC datagram | 64 | 7.808 | 19188.5 | 198.40 | 378.80 | 178.3–226.7 |
| QUIC stream | 64 | 7.705 | 19185 | 231.45 | 443.60 | 206.6–299.1 |
| WG UDP | 64 | 3.273 | 448 | 248.60 | 432.00 | 216.2–292.1 |
| Kite TCP | 768 | 6.481 | — | 132.75 | 229.20 | 91.7–153.6 |
| Kite commit | 768 | 8.057 | 19872 | 237.45 | 376.90 | 161.7–268.9 |
| Kite preview | 768 | 7.339 | 19867 | 214.60 | 364.50 | 180.2–238.5 |
| QUIC classical | 768 | 3.615 | 4831 | 243.20 | 448.60 | 210.0–301.7 |
| QUIC datagram | 768 | 7.508 | 19893 | 214.45 | 440.80 | 182.8–245.7 |
| QUIC stream | 768 | 7.081 | 19875 | 228.45 | 363.80 | 179.4–257.9 |
| WG UDP | 768 | 3.178 | 1152 | 269.30 | 556.20 | 219.1–312.3 |

Raw QUIC DATAGRAM beat Kite preview at 64 bytes. WireGuard started faster and transferred fewer cold bytes. The classical QUIC path changes both identity and key agreement, so its difference cannot be attributed to ML-KEM alone. Kite TCP had the lowest warm median for 64 bytes. These outcomes prohibit a blanket speed or security ranking.

## 3. Two cuts per trial

Use [bench.go](../internal/lab/bench.go) with [harness.go](../internal/lab/harness.go). A warm QUIC connection or primed WireGuard tunnel gets an optional FIFO delay in both directions. A 256-byte primer and receipt supplies an application RTT sample. After 24 ms, the sender discards outbound encrypted UDP for 24 ms while emitting revisions 2–19 at a requested 5 ms interval. After a 100 ms settling interval, a second cut coincides with release revision 20. Return packets are delayed but never deliberately dropped. The receiver observes the release for up to 450 ms. The gate is local, with no traffic target option.

- **Fresh** runs from the start of the first cut to display of the first move generated at or after its end. All rows below saw a fresh move in all 12 trials. **Final** runs from release to successful volatile installation. A dash denotes no observed arrival. It never means zero. Median times exclude missing events.
- **Saved** counts installations by deadline. **Shown** is the median number of moves displayed before release. **Aged** totals observed moves whose elapsed time exceeded the configured one-way delay plus 15 ms. This is an experimental threshold, not a human-perception claim.
- **Kite base** disables copies. **Kite** uses the reliable original plus at most three datagram copies while a receipt is absent. One interval is the greater of 16 ms and 1.25 times the primer RTT. The two **matched** controls use that interval and copy budget, with all data on datagrams. **+repeat** sends a second copy at a requested 55 ms even on a clean link. Duplicate copies never count as new state. All interruption paths use the same state transitions with the appropriate lane adapter. Their encryption and packet overhead can differ.

| Path | Delay ms | Fresh ms | Final ms | Saved | Shown | Aged |
|---|---:|---:|---:|---:|---:|---:|
| Kite | 0 | 27.10 | 33.23 | 12/12 | 13 | 0 |
| Kite base | 0 | 27.74 | 32.68 | 12/12 | 13 | 0 |
| QUIC datagram | 0 | 26.95 | — | 0/12 | 13 | 0 |
| QUIC datagram +repeat | 0 | 27.30 | 55.66 | 12/12 | 13 | 0 |
| QUIC matched | 0 | 27.58 | 33.45 | 12/12 | 13 | 0 |
| QUIC stream | 0 | 28.07 | 32.70 | 12/12 | 18 | 36 |
| WG UDP | 0 | 27.76 | — | 0/12 | 13 | 0 |
| WG UDP +repeat | 0 | 28.08 | 56.06 | 12/12 | 13 | 0 |
| WG matched | 0 | 27.95 | 33.64 | 12/12 | 13 | 0 |
| Kite | 10 | 37.61 | 38.18 | 12/12 | 13 | 0 |
| Kite base | 10 | 38.19 | 90.46 | 12/12 | 13 | 0 |
| QUIC datagram | 10 | 38.37 | — | 0/12 | 13 | 0 |
| QUIC datagram +repeat | 10 | 38.11 | 66.41 | 12/12 | 13 | 0 |
| QUIC matched | 10 | 38.21 | 38.36 | 12/12 | 13 | 0 |
| QUIC stream | 10 | 59.72 | 78.68 | 12/12 | 18 | 84 |
| WG UDP | 10 | 38.29 | — | 0/12 | 13 | 0 |
| WG UDP +repeat | 10 | 38.38 | 66.32 | 12/12 | 13 | 0 |
| WG matched | 10 | 38.32 | 39.27 | 12/12 | 13 | 0 |

## 4. Uncertainty and sensitivity

For each shuffled round subtract Kite time from stream time. Positive values favor Kite. Each pair shares a round number and a condition, not identical packets or CPU scheduling. The median paired difference need not equal the difference of marginal medians. Percentile intervals resample 12 whole pairs with replacement 10,000 times, seed 311. Treat them as descriptive within-machine variation. Neighboring runs may be correlated. No correction for multiple comparisons or independent deployment replication is claimed.

| Delay each way, ms | Outcome | Kite earlier | Median Δ ms | Bootstrap 95% interval, ms |
|---:|---|---:|---:|---:|
| 0 | Fresh move | 11/12 | 1.06 | 0.43 to 1.37 |
| 0 | Final position | 4/12 | -0.75 | -3.09 to 1.97 |
| 10 | Fresh move | 12/12 | 21.42 | 20.25 to 22.74 |
| 10 | Final position | 12/12 | 40.13 | 37.62 to 42.05 |

**Separate sensitivity study.** [648 rows](../results/duration/sweep.csv) vary the common duration of both cuts while keeping 10 ms delay each way. Each entry gives median final installation among successes and the number saved in parentheses out of 12. All nine paths are in the [full table](../results/duration/breakdown.csv). At 110 ms the burst can finish before the cut ends. A fresh move may not exist.

| Cut ms | Kite | QUIC stream | QUIC matched | WG matched | WG +repeat |
|---:|---:|---:|---:|---:|---:|
| 0 | 11.0 ms (12) | 10.7 ms (12) | 11.0 ms (12) | 11.0 ms (12) | 11.1 ms (12) |
| 12 | 39.0 ms (12) | 76.5 ms (12) | 38.4 ms (12) | 38.4 ms (12) | 66.9 ms (12) |
| 24 | 38.5 ms (12) | 79.8 ms (12) | 38.4 ms (12) | 38.7 ms (12) | 66.4 ms (12) |
| 43 | 67.0 ms (12) | 87.7 ms (12) | 66.3 ms (12) | 66.6 ms (12) | 67.0 ms (12) |
| 75 | 93.1 ms (12) | 90.9 ms (12) | 92.6 ms (12) | 93.9 ms (12) | — (0) |
| 110 | 163.1 ms (12) | 238.2 ms (12) | — (0) | — (0) | — (0) |

**Costs.** The 75 ms and 110 ms Kite conditions used 36 extra application sends per 12 releases. A reliable stream has its own retransmissions. In the zero-cut sweep Kite used zero extra copies. This observation does not bound bandwidth in a different application. At 110 ms Kite delivered after the gap through reliable recovery. A receiver arrival does not prove that a sender got its receipt.

## 5. Interpretation and reproducibility

The test evolved after observing earlier results. An initial stream-only commit was slow under the 24 ms cut. A one-copy pilot improved that case and regressed at longer gaps. The final policy uses up to three copies. A separate pilot incorrectly let the WireGuard timer include lazy setup. The published matched controls prime the tunnel first. These are exploratory measurements on selected workloads. A held-out, multi-machine trial is necessary.

See [run instructions](../README.md). [Analysis](../lab/analyze.py) regenerates all baseline numbers. [Sweep analysis](../lab/sweep.py) checks per-cell coverage. The interactive lab runs nine pairs concurrently, reports three rounds and permits different conditions. Its output is deliberately separate from the batch evidence. No conclusion here extends to throughput, CPU efficiency, battery, anonymity, deployment success or arbitrary fault tolerance.
