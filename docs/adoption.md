# Deployment and open problems

## Adoption path

**Now, private integration.** Use the [Rust crate and writer example](implement.md). Run the explicit QUIC v1 profile on approved networks. When an operator permits direct TCP only, both parties can select the same pinned TLS/TCP mode. TCP retains ordered blocking. Networks requiring a proxy, captive authentication or specific ALPN can reject both. Return an actionable error. [RFC 9308](https://www.rfc-editor.org/rfc/rfc9308.html) discusses QUIC application constraints.

**Operator-approved reachability.** The [Go and Rust adapters](extensions.md) exchange short-lived signed candidates for a known peer. The host and relay profiles require a private signaling channel. A deployment must supply an approved TURN service for the relay profile. The [virtual topology](../nat_test.go) establishes one route under a controlled address translation policy. Open work includes real access networks, IPv6, independent relay operators, credential renewal and failure recovery.

**Integrate into existing products.** Offer a transport-independent interface for publishing a snapshot, committing a revision, processing a receipt and observing an unknown outcome. Align terminology with [TAPS architecture](https://www.rfc-editor.org/rfc/rfc9621.html) and [API](https://www.rfc-editor.org/rfc/rfc9622.html). A browser implementation could investigate [WebTransport over HTTP/3](https://datatracker.ietf.org/doc/draft-ietf-webtrans-http3/) or WebRTC. Browser server trust, identity and relay boundaries differ. An adapter must explicitly document any changed guarantee.

## Standards work

The [working draft](draft-kite-state-00.md) separates snapshot semantics, the transport binding, the security profile and optional extensions. It has no IETF status.

1. Publish a versioned description, implementation, test vectors, measurement method and negative results. Freeze no private ALPN in external products. Track the [IANA TLS registries](https://www.iana.org/assignments/tls-extensiontype-values/tls-extensiontype-values.xhtml).
2. Request independent review of application semantics, code and privacy. The [Rust and Go stacks](sdks.md) use different TLS providers and share state logic. Seek a third-party implementation from the specification alone. Evaluate existing solutions including [Media over QUIC](https://datatracker.ietf.org/doc/draft-ietf-moq-transport/). If an existing API captures the semantics, publish an implementation profile there.
3. If a gap remains, prepare an individual [Internet-Draft](https://www.ietf.org/standards/ids/) with explicit applicability, requirements language, wire format, state diagrams, congestion cost, privacy and security considerations and a proposed IANA section. Seek routing advice from the relevant IETF area and the [QUIC group](https://datatracker.ietf.org/wg/quic/about/) for transport questions. No change to QUIC is required here.
4. Seek review, implementer participation and appropriate working group adoption. Respond to deployment evidence and community review. [BCP 9](https://datatracker.ietf.org/doc/bcp9/) and [RFC 7282](https://www.rfc-editor.org/rfc/rfc7282.html) describe process and consensus. A draft, repository or successful demo cannot guarantee adoption.

## Experiments that could change the recommendation

| Question | Next controlled test | Decision criterion |
|---|---|---|
| Does the win survive new conditions? | Two independent machines, Wi-Fi and wired links, several access rates and asymmetric loss, randomize unseen gaps. | Publish matched per-run intervals and failures. Drop the policy if it raises latency or congestion without enough reliability gain. |
| Can another design match it more simply? | Extend the [stream comparison](controls.md) with independent SCTP tuning, an independently implemented retry schedule and application acknowledgments over a WireGuard tunnel. | Prefer the simplest design meeting the endpoint’s reliability and latency budget. |
| Is redundant traffic fair? | Record outer bytes, CPU, energy, queue occupancy and competing flow goodput, including reverse-path loss. | Gate duplication on measured costs. The current cap is a bound, not a fairness proof. |
| Is the profile deployable? | Test independent signing providers, certificate rollover, MTU variation, consented dual-stack connectivity and relay availability. | Refuse production claims until a second implementation and failure matrix exist. |
| Can users recover after a crash? | Design a durable versioned journal, idempotency IDs and reconciliation tests across reconnects. | Never present a volatile receipt as persistent storage. |
| Can it serve teams or hide contacts? | Model membership, metadata and trust before evaluating MLS or anonymity services. | Separate these profiles. Do not reuse the two-party proof for groups. |

## Release gates

This lab release requires passing test vectors, cross-transport exchange, published raw data, no credentials and documented limitations. A public network service would additionally need independent review, bounded admission, key lifecycle management, safe idle timeouts, interoperability and measurements on real networks. Those gates remain open.
