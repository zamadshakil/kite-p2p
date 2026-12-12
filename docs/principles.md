# Which delay can we remove?

Suppose a design team drags a point from A to B. Revision 15 is a complete location. If revision 14 is lost, waiting for it before showing 15 is an application choice. The last release is different. Without a later move to replace it, losing the release can leave the receiver at the wrong location.

## Hard limits

| Constraint | Argument | Implication |
|---|---|---|
| Propagation | For one-way path length d, RTT ≥ 2d/c for equal return distance. With [c = 299,792,458 m/s](https://www.bipm.org/en/measurement-units/si-defining-constants), two 1,000 km legs take at least 6.67 ms in vacuum. Real paths add medium, routing and queue costs. | Eliminate avoidable waits. No transport can guarantee sub-millisecond confirmation across that path. |
| Channel capacity | For an ideal band-limited additive white Gaussian noise channel, C = B log₂(1 + S/N) bits/s. At 1 MHz and a linear ratio of 15 the bound is 4 Mbit/s. For L bits the ideal transmission time is at least L/C. [Shannon, P01](papers.md) | Keep full snapshots small. Internet goodput cannot be derived from RTT or this illustrative example. |
| Observation | Compare two executions. In one the final frame disappears. In the other it is applied and every receipt disappears. The writer has identical evidence at timeout. [P02, P04](papers.md) | Report unknown. Link acknowledgment cannot prove a durable user action. |
| Agreement | [Fischer, Lynch and Paterson](https://groups.csail.mit.edu/tds/papers/Lynch/jacm85.pdf) rule out guaranteed deterministic consensus termination in a fully asynchronous model with a possible crash. | Avoid multiwriter agreement in this profile. FLP is not a bound on ordinary two-peer latency. |
| Partition | During complete disconnection, no new sender bit can change the remote state through the failed link. Redundant traffic uses some capacity even if discarded downstream. | Offer measurable recovery after a gap. A deadline can still expire. |
| Privacy | [P05, P51–P56](papers.md) analyze different anonymity adversaries and costs. A direct packet necessarily exposes the remote address to the participating network stacks. | Location hiding requires a different path or trust model. Traffic analysis persists even with payload encryption. |

## Design choices with alternatives

The objective is to minimize the age of useful displayed state while meeting a final-installation deadline, under bounded retransmission and trusted identity requirements. Age at time t is t minus the generation time of the newest displayed sample. This work measures time to the first fresh sample and counts aged samples as simpler proxies. It does not estimate a full age integral. See [P20–P25](papers.md).

1. **Ordering.** TCP and a single QUIC stream preserve a predecessor even when the next full snapshot supersedes it. QUIC DATAGRAM can drop the obsolete copy. Independent QUIC streams, partially reliable SCTP and object expiry are meaningful alternative controls. [Matrix](matrix.md), [RFC 9221](https://www.rfc-editor.org/rfc/rfc9221.html).
2. **Recovery.** A fixed repeat only works if an attempt lands outside the outage. The stream keeps transport recovery active when bounded application copies fail. A missing receipt can trigger redundant work. QUIC still controls congestion and loss recovery [RFC 9002](https://www.rfc-editor.org/rfc/rfc9002.html).
3. **Handshake.** Zero round-trip startup would require prior state and replay semantics. We spend a full handshake and pay for larger authentication material. [P36 and P44–P49](papers.md) motivate measuring bytes and latency separately.
4. **Reachability.** DHT lookups and relays expand reach but add observability and dependencies. Provisioned private endpoints let us test delivery independently of connectivity. The [deployment plan](adoption.md) treats reachability as an unproven requirement.
5. **State.** A checkpoint may arrive behind a newer preview. Saving it without moving the display backwards needs two revision numbers. A single last-seen number would either discard a valid checkpoint or regress the display. [Executable example](../examples/state.rs).

## Contribution and limits

Reliable and unreliable channels already coexist in deployed projects. Kite contributes a concrete, testable combination of a full-snapshot contract, two separately advancing values, a receipt-triggered cross-lane copy with bounded memory and an experiment that varies gap duration. A receiver chooses the newest usable value even when the writer loses feedback. The [project comparison](projects.md) defines the prior art. No priority, novelty or universal superiority claim follows from this search.
