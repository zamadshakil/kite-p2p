# Kite 0.2 measurements

Use hosted Linux as the primary series. Windows ran alongside other work and is descriptive. The [later-condition analysis](controls.md) separates the five conditions added after timer selection.

The practical question is whether a reader can display fresh previews, recover a final position and reconnect cheaply. These experiments measure different things. A receipt is an application acknowledgment. Arrival is the time a local receiver applied the final snapshot. The host comparison uses receipts only.

## Final delivery under interruptions

One trial sends a confirmed primer, 18 previews and one final position. A gate drops outbound encrypted UDP traffic at the start of movement and again on release. Each row below combines 15 conditions with eight repetitions per condition. Each policy has the same 450 ms observation window. The median and p95 are in milliseconds from release to application. P95 is nearest rank, sample 114 of 120 after sorting. Each host is summarized separately.

| Host and policy | Applied | Median | p95 | Extra sends |
|---|---:|---:|---:|---:|
| Windows · Kite 0.2 | 120/120 | 82.98 | 185.09 | 233 |
| Windows · 0.1 timer | 120/120 | 74.58 | 210.37 | 259 |
| Windows · QUIC stream | 120/120 | 91.22 | 239.26 | 0 |
| Windows · matched QUIC datagrams | 98/120 | — | — | 222 |
| Windows · matched WireGuard UDP | 98/120 | — | — | 229 |
| Linux · Kite 0.2 | 120/120 | 64.46 | 165.97 | 232 |
| Linux · 0.1 timer | 120/120 | 62.68 | 286.91 | 264 |
| Linux · QUIC stream | 120/120 | 87.90 | 248.94 | 0 |
| Linux · matched QUIC datagrams | 96/120 | — | — | 240 |
| Linux · matched WireGuard UDP | 96/120 | — | — | 240 |

[Windows observations](../results/v02/recovery.csv) · [Linux observations](../results/v02/hosted/recovery.csv) · [Harness](../internal/lab/bench.go) · [Timer](extensions.md#receipt-timer)

The new timer used 58 fewer optional copies across 240 trials, a reduction of 11.1% against 523. Both timer policies and the stream-only policy delivered every final position in this sample. The new timer improved the aggregate p95 and increased the median relative to the old timer on both hosts. The 75 ms cut with 10 ms delay each way illustrates a regression. On Linux, the previous timer took 89.10 ms, the stream took 90.69 ms and Kite 0.2 took 111.12 ms. At 60 ms with 5 ms each way, the new timer took 87.19 ms and the previous timer took 108.27 ms. No policy wins every condition.

The datagram controls have no reliable original. They receive the same estimator and up to three additional application sends. Blank quantiles avoid ranking a censored population using only its successes. The dashboard shows conditional medians alongside counts within each cell. A missing arrival is recorded as −1. Extra sends count application copies, not transport retransmissions or wire bytes. No claim of less total bandwidth follows from this counter.

The tested delays per direction were 0 and 10 ms with cuts of 0, 24, 43, 75 and 110 ms. Five additional cases used 5 ms and cuts of 15, 35, 60, 90 and 140 ms. The order of the five paths rotates across trials. Policies are evaluated on fresh local connections. Both timer versions run in the current harness. The label 0.1 denotes the earlier primer-based policy. The 25 ms floor was chosen after an exploratory Windows run on the first ten conditions. The additional five cases were added afterward. These aggregates describe an equally weighted experimental mix. Changing the mix can reverse a ranking. Windows had other work running during some trials, including compilation. Treat the Linux replication separately. Eight trials per cell provide limited tail evidence.

## Full handshake and reconnect

The writer sends a 64-byte commit and waits for its first receipt. It measures time starting at dial and bidirectional UDP payload through that receipt. Each host ran 24 counterbalanced full versus resumed pairs. The benchmark establishes the prior authenticated connection separately to obtain a ticket. Priming is excluded. The signed peer identities and TLS configurations exist before timing starts. The field `resumed` must be true on both ends for a resumed sample.

| Host | Full median | Resumed median | Full UDP bytes | Resumed UDP bytes |
|---|---:|---:|---:|---:|
| [Windows](../results/v02/handshakes.csv) | 9.82 ms | 4.54 ms | 19,185.5 | 5,756 |
| [Linux](../results/v02/hosted/handshakes.csv) | 1.98 ms | 0.88 ms | 19,166.5 | 5,743.5 |

The median byte reduction rounds to 70% per host. Both connections negotiate X25519MLKEM768. The second authenticates with the existing TLS secret. Initial contact still requires full certificate authentication. These are local elapsed times. They establish neither a reduction in protocol round trips nor a WAN latency guarantee. See [ticket handling](extensions.md#reconnect-profile) and [measurement code](../internal/lab/study.go).

## Across processes, providers and kernels

One writer starts each connection, sends four unmeasured commits and then alternates 64- and 768-byte snapshot payloads for 64 measured commits. One commit is outstanding, followed by a 5 ms pause. Each median covers 32 warm receipts, in milliseconds. The Go writer measures its own monotonic elapsed time. The Rust reader uses the release build. All four rows returned 128/128 receipts.

| Environment and reader | QUIC 64 | QUIC 768 | TLS/TCP 64 | TLS/TCP 768 |
|---|---:|---:|---:|---:|
| [Windows loopback · Go](../results/v02/windows.csv) | 0.632 | 0.804 | 0.476 | 0.556 |
| [Windows loopback · native Rust](../results/v02/native.csv) | 0.726 | 0.687 | 0.557 | 0.496 |
| [Hosted Linux loopback · Go](../results/v02/linux.csv) | 0.185 | 0.209 | 0.127 | 0.151 |
| [Separate Linux guests · Go](../results/v02/guests.csv) | 2.150 | 2.626 | 1.178 | 1.445 |

These are sequential sessions. Loopback, CPU scheduling, provider choices and emulation affect them. TLS/TCP had the lower warm median in all eight comparisons. One [GitHub-hosted runner](https://docs.github.com/en/actions/reference/runners/github-hosted-runners) ran two separate QEMU guests. Each booted its own Linux kernel and one virtual NIC on an isolated [QEMU socket network](https://www.qemu.org/docs/master/system/invocation.html). There is no physical WAN, cellular, Wi-Fi or independent hardware measurement here. The [two-NAT test](../nat_test.go) uses Pion's in-process network and an authenticated test relay. It checks correctness for one 900-byte commit and contributes no performance samples.

## Reproduction and evidence

* [Hosted run 49007559202](https://github.com/zamadshakil/kite-p2p/actions/runs/49007559202) ran revision [68cfe37](https://github.com/zamadshakil/kite-p2p/commit/68cfe37) on Ubuntu. The [workflow](../.github/workflows/measure.yml) archives CSV only. [Initial pilot](../results/v02/pilot) includes the [earlier guest run](https://github.com/zamadshakil/kite-p2p/actions/runs/49006562663), initial Windows process test and a Windows run during compilation. They remain separate. The Windows recovery and reconnect data use the same 0.2 timer and harness as the hosted run. Windows process measurements use the 0.2 release sources.
* Run `kite study out-study` with a fresh directory for the two policy studies. The script `python lab/study.py` validates the published CSV files and regenerates [dashboard.json](../results/v02/dashboard.json). The [recorded live runs](../results/v02/live-24ms.json) use concurrent connections and remain separate.
* For the process test use `python lab/hosts/peers.py ./kite new.csv`. Append the native binary as a third argument to use it as reader. Run `python lab/hosts/interop.py ./kite ./kite-native` for both directions and Rust-to-Rust across transports. The [hosted checks](https://github.com/zamadshakil/kite-p2p/actions/runs/49007557100) also include race-enabled Go tests. Windows used x64, Go 1.27.5, Rust 1.98.0 and the GNU target. Dependency versions are in [go.mod](../go.mod) and [Cargo.lock](../native/Cargo.lock).
* A private device test requires the same pin exchange as [the SDK walkthrough](sdks.md). Start `kite listen` on the reader. Use `kite measure` on the writer with the exact same options as `kite send`. It sends only the bounded workload above. Use fresh sessions for each transport. Report failures, network type and versions along with timings. Keep identities, raw addresses and signal files private.
