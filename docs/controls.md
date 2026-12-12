# What happens when QUIC cancels old updates?

**Kite reached the final position earlier than the reset policy in 32 of 40 paired trials on hosted Linux.** Both policies delivered all 40 releases within 450 ms. The median within-pair difference was 32.14 ms in Kite's favor. The policies reached their first fresh move at similar times among the trials with one. This experiment measures one way to deliver state over QUIC.

[Measurement run](https://github.com/zamadshakil/kite-p2p/actions/runs/49016461601) · [Source at measurement](https://github.com/zamadshakil/kite-p2p/tree/5dd12e24ab28c46d32336648147910f915e4d1ae) · [Linux rows](../results/v03/linux.csv) · [Windows rows](../results/v03/windows.csv) · [Recompute](../lab/controls.py)

## Five later conditions

The fixed one-way delay was 5 ms. Both outbound cuts lasted 15, 35, 60, 90 or 140 ms. Each policy ran eight times per condition. Hosted Linux is the primary environment. The Windows laptop ran other tasks during this study, so its numbers are secondary.

| Delivery policy | Delivered by 450 ms | Median final | p95 final | Usable fresh moves | Median fresh | Extra application sends |
|---|---:|---:|---:|---:|---:|---:|
| Kite | 40/40 | 87.37 ms | 167.17 ms | 26/40 | 42.40 ms | 96 |
| QUIC stream per update with reset | 40/40 | 159.39 ms | 294.85 ms | 24/40 | 42.13 ms | 0 |
| One QUIC stream | 40/40 | 157.01 ms | 252.31 ms | 29/40 | 53.75 ms | 0 |
| QUIC DATAGRAM with matched copies | 24/40 | 55.89 ms | 87.42 ms | 25/40 | 42.20 ms | 96 |
| UDP over WireGuard with matched copies | 24/40 | 55.93 ms | 88.57 ms | 24/40 | 41.83 ms | 96 |

Times describe successful observations only. A control that misses the hardest trials can have a low median. A fresh move exists only if a preview sent after the first cut arrives during the observation window. Late cuts may outlast the entire preview burst. A negative time in the raw file means no observation. The two datagram-only controls have no reliable fallback. Exhaustion of their shared three-copy budget explains their long-cut misses. This experiment does not estimate maximum performance of an independently tuned competitor.

## Longer delays derived from a Wi-Fi connection

Twelve ordinary HTTPS downloads of this project's [published vectors](https://raw.githubusercontent.com/zamadshakil/kite-p2p/v0.2.0/docs/vectors.json) over an active 802.11 interface returned HTTP 200. We recorded curl's cumulative timing fields on fresh IPv4 connections. Subtract name lookup from connect time to get the approximate TCP connection interval. Its median was **134.172 ms**. Use half each observed interval, rounded to microseconds, as a symmetric synthetic delay. This approach omits much of the real path, including jitter within a connection, asymmetric queues, radio transitions and cross traffic.

[Timing data without addresses](../results/v03/wifi-https.csv) · [curl timing definitions](https://curl.se/docs/manpage.html#-w) · [Exact schedule](../internal/lab/controls.go)

For each of those twelve delays we ran one uncut and one 75 ms cut trial per policy on each host. On Linux, Kite and both matched datagram policies delivered **23/24**. The reset control delivered **19/24** and the one-stream control **17/24**. The median for successful Kite observations was 110.54 ms, against 70.33 ms for the reset control. The policies have different miss rates. Among the 23 pairs that completed on Kite and matched QUIC the median difference was +0.082 ms, with a descriptive interval spanning zero. There is no clear timing advantage here. On Windows the corresponding delivery counts for Kite, reset and one stream were 24, 21 and 17 of 24.

**All Kite trials here ran over loopback.** The HTTPS route was physically measured. We did not send Kite through that web service. Physical two-device Wi-Fi, cellular, WAN, roaming and competing-flow behavior remain unmeasured.

## WebRTC data channels

[Hosted job](https://github.com/zamadshakil/kite-p2p/actions/runs/49018213260) · [Linux data](../results/v03/channels-linux.csv) · [Windows data](../results/v03/channels-windows.csv) · [Fixture](../internal/lab/channels.go)

We ran 128 more trials per host at revision `9ab197b`. Each condition alternated two policies. [Pion WebRTC v4.2.29](https://pkg.go.dev/github.com/pion/webrtc/v4@v4.2.29) used in-memory signaling, loopback ICE, DTLS and SCTP. One negotiated channel was unordered with zero retransmissions for previews. Another was ordered and reliable for commits. Both channels opened before measurement. Both receivers used the same application state logic and returned receipts on their originating channel. These [RFC 8831](https://www.rfc-editor.org/rfc/rfc8831.html) options test one native stack. They do not establish browser performance or equivalent authentication.

| Hosted Linux, separate runs | Kite by deadline | WebRTC by deadline | Median Kite arrival on successes | Median WebRTC arrival on successes |
|---|---:|---:|---:|---:|
| Five later conditions | 40/40 | 24/40 | 87.90 ms | 322.31 ms |
| Twelve delays, two cuts | 23/24 | 12/24 | 111.08 ms | 67.75 ms |

The first sixteen WebRTC misses occurred during the 90 and 140 ms cuts. In the longer-delay series, WebRTC met the deadline on the twelve uncut trials and missed it on the twelve 75 ms cuts. Across the twelve jointly completed trials, the median within-pair difference was 0.072 ms. A miss means installation was not observed by 450 ms. Reliable transport may still deliver later. Kite sent 96 and 11 extra application copies respectively. WebRTC relied on transport recovery. These tests omit independently tuned SCTP parameters and total network overhead.

A local ICE mux reported a closed pipe while retiring a pair. All rows and primer receipts were present. The subsequent teardown fix stops both producers before closing either mux. It does not change the measurement window. The archive retains the original results.

## How to interpret the difference

Each fresh pair completes the handshake before shaping. A confirmed primer estimates application round-trip time. The writer issues eighteen 245-byte previews at nominal 5 ms intervals and one final snapshot after a quiet period. The [gate](../internal/lab/harness.go) drops outbound ciphertext during the first cut and again at release. Return packets receive the same delay and no deliberate cut. All receivers use the same installation logic. The clock starts at each release and ends at volatile installation. No disk write or return receipt is timed. We rotate policy order within each workload. The [reset control](../internal/lab/reset.go) opens a unidirectional QUIC stream for each message, cancels superseded preview streams with RESET_STREAM and keeps commits and replies reliable. It has its own ALPN and the same pinned identity policy. It is one specific implementation of [QUIC stream cancellation](https://www.rfc-editor.org/rfc/rfc9000.html#section-3.5).

We report medians, nearest-rank p95 and [paired differences](../results/v03/paired.csv). The median of the paired differences can differ from the difference of the separate medians. A negative difference favors Kite. The descriptive 95% interval for Kite minus reset was **−33.35 to −30.55 ms**. The script resamples complete pairs with replacement within each cut length 5,000 times with seed 301. These intervals describe variation inside the sampled workloads. They do not include uncertainty across devices, networks or policy choices. The [full summary](../results/v03/summary.csv) retains both hosts, denominators and misses. The new samples use a monotonic clock for preview and final arrivals and the cut gate.

## Earlier timer evaluation

The 25 ms floor was selected using the first ten conditions. We [separated the five later conditions](../results/v03/held-out.csv) from the 0.2 archive. On Linux both timers delivered 40/40. The adaptive timer's median was 87.19 ms and p95 was 167.91 ms with 96 copies. The earlier timer's median was 100.91 ms and p95 was 291.98 ms with 104 copies. These conditions were held out of initial tuning. Their analysis is retrospective. The new control study repeats known conditions. A prospective field trial is still needed.

## Reproduce

```sh
go build -trimpath -o kite-host ./cmd/kite
./kite-host controls out-controls
./kite-host channels out-channels
python lab/controls.py
```

The first command builds the fixed loopback harness. The second writes fresh measurements to a new folder. The script checks the published files and regenerates their summaries. Compare a new run in a separate checkout to preserve the archive. See the [hosted workflow](../.github/workflows/controls.yml). Never infer one-way WAN latency from the HTTPS interval alone.
