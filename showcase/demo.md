# Presenter guide

**Opening line.** “If a network drops your mouse movements, which one has to get through? We let the old positions go and make the final position count.”

## Before the room opens

Unpack the Windows release. Start `kite.exe demo` in a terminal. Open the printed local address, wait for three complete rounds and keep the terminal open. Use full-screen mode. Keep the slide PDF and recorded replay available. Open the downloaded `index.html` for the talk. Arrow keys move through slides, N reveals speaker notes and F enters full screen. Use the numbered routes below for a four-person, eight-minute presentation.

| Speaker | Time | Lead |
|---|---|---|
| 1 | 0:00–1:30 | Introduce the lost release problem. Ask the room to predict which state can be forgotten. |
| 2 | 1:30–3:15 | Explain the two values, certificate pins, hybrid key exchange and the receipt rule. |
| 3 | 3:15–5:45 | Run the three live experiments below. Ask someone else to choose an interruption. |
| 4 | 5:45–8:00 | Compare cold costs, discuss the 75 ms counterexample, then show the integration test and open questions. |

## Live experiments

1. **Understand the state.** Open Peer link. Hold a drag halfway. The solid point moves and the dashed ring stays. Release and watch both meet. Check the 65 ms interruption, use the sample point and read the dropped packet count and receipt. The browser supplies coordinates to two local encrypted peers. The displayed time runs from application send to receipt.
2. **Measure recovery.** Open Compare. Set 10 ms each way, 24 ms cut and QUIC stream. Run again. In Movement press play and pause near 45 ms. Explain the first fresh movement. Switch to Final position. The trace is one measured round. The large difference uses medians across rounds. Export JSON to preserve the actual classroom run.
3. **Challenge the design.** Select WireGuard matched and 110 ms. Run again and choose Final position. The fixed move burst can end before this gap closes, so do not promise a fresh move. The stream can still deliver the final position after the copies are exhausted. Repeat at 75 ms against QUIC stream, then try a clean link. Report whatever occurs. Live timings can disagree with the archive.
4. **Test a reconnect.** In Benchmarks choose Reconnect, then Test six pairs. Explain that the second connection needs the first one to issue a ticket. Report both timing and bytes. Click Recovery to see a tradeoff at 10 ms each way and a 75 ms cut. Hosts separates Windows, hosted Linux and private guests. The signal and relay tests appear in the [developer guide](../docs/sdks.md).

Slides 8 to 11 use the archived 0.1 study. Slides 12 and 13 cover 0.2. Slides 14 and 15 compare 0.3 with a stream-per-update control and matched datagram policies. Slide 16 adds the WebRTC comparison. Slide 17 covers interoperability. Use the recorded replay if the local demonstration is unavailable. All 18 slides include presenter notes.

If the control page stops responding, restart the executable and use the new URL. If the room prevents loopback use, open the explicitly labeled recorded replay and select the saved cuts. If a graph has no arrival, inspect Saved and the JSON. A missing event has a negative timestamp. The replay cannot collect a new trial.

## The 0.3 comparison

Open [the analysis](../docs/controls.md) for the denominators. On the five later conditions, Kite finished earlier than QUIC with resets in 32 of 40 pairs. All 40 releases arrived on both policies. In the longer-delay test, the matched datagram policies tied Kite at 23/24. The first experiment cost 96 extra application copies. The second uses a synthetic delay from a measured HTTPS route. No physical Kite WAN test was performed.

## Questions from the panel

**Did you beat QUIC?** We run on QUIC. Our comparison is against specific ways to deliver updates. At 24 ms, the matched datagram strategies also recovered quickly. At 110 ms their retry budget expired.

**Why compare a VPN?** WireGuard carries an inner UDP application. Our measurements include that application and two isolated user-space network stacks. A VPN has different duties from a state channel.

**What is original?** The contribution is an explicit two-value contract, duplicate handling and measured policy comparisons. Reliable and unreliable lanes have substantial prior art. We do not claim priority.

**Why keep an older commit?** A preview can overtake its predecessor. The user still needs a known saved position without the visible point jumping backwards.

**Could a peer forge a receipt?** A malicious authenticated endpoint can lie. The protocol protects the channel. It supplies no proof of permanent storage or human observation.

**What makes it post-quantum?** The provider combines X25519 and ML-KEM-768 in TLS and signs with ML-DSA-44. Authentication is single-algorithm, and the TLS signature specification is evolving. No claim of invulnerability is made.

**How can another team use it?** Open the [integration guide](../docs/implement.md). Run the Rust example or point the independently encoded TCP writer at the reference reader. The next interoperability test needs an independent QUIC stack.

**What would invalidate the recommendation?** If typical traffic does not show interruption recovery benefits, or the copies materially hurt competing flows, prefer the simpler policy.
