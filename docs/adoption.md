# Deployment and open problems

## Adoption path

**Now, private integration.** Use the [Rust crate and writer example](implement.md). Run the explicit QUIC v1 profile on approved networks. When an operator permits direct TCP only, both parties can select the same pinned TLS/TCP mode. TCP retains ordered blocking. Networks requiring a proxy, captive authentication or specific ALPN can reject both. Return an actionable error. [RFC 9308](https://www.rfc-editor.org/rfc/rfc9308.html) discusses QUIC application constraints.

**Next, operator-approved reachability.** An authenticated invitation service could return a short-lived peer locator set bound to the verified peer identity. It would learn rendezvous timing. A candidate implementation could evaluate [ICE](https://www.rfc-editor.org/rfc/rfc8445.html), [STUN](https://www.rfc-editor.org/rfc/rfc8489.html) and a consented [TURN](https://www.rfc-editor.org/rfc/rfc8656.html) relay while preserving end-to-end authentication. Keep relays unable to terminate peer TLS. Bind the allowed transport list and contact identity to invitations, expire them, and obtain operator approval. If no path is permitted, fail closed. No traversal machinery or public relay ships in this version.

**Integrate into existing products.** Offer a transport-independent interface for publishing a snapshot, committing a revision, processing a receipt and observing an unknown outcome. Align terminology with [TAPS architecture](https://www.rfc-editor.org/rfc/rfc9621.html) and [API](https://www.rfc-editor.org/rfc/rfc9622.html). A browser implementation could investigate [WebTransport over HTTP/3](https://datatracker.ietf.org/doc/draft-ietf-webtrans-http3/) or WebRTC. Browser server trust, identity and relay boundaries differ. An adapter must explicitly document any changed guarantee.

## Standards work

1. Publish a versioned description, implementation, test vectors, measurement method and negative results. Freeze no private ALPN in external products. Track the [IANA TLS registries](https://www.iana.org/assignments/tls-extensiontype-values/tls-extensiontype-values.xhtml).
2. Request independent review of application semantics, code and privacy. Demonstrate a second implementation with a different provider. Evaluate existing solutions including [Media over QUIC](https://datatracker.ietf.org/doc/draft-ietf-moq-transport/). If an existing API captures the semantics, publish an implementation profile there.
3. If a gap remains, prepare an individual [Internet-Draft](https://www.ietf.org/standards/ids/) with explicit applicability, requirements language, wire format, state diagrams, congestion cost, privacy and security considerations and a proposed IANA section. Seek routing advice from the relevant IETF area and the [QUIC group](https://datatracker.ietf.org/wg/quic/about/) for transport questions. No change to QUIC is required here.
4. Seek review, implementer participation and appropriate working group adoption. Respond to deployment evidence and community review. [BCP 9](https://datatracker.ietf.org/doc/bcp9/) and [RFC 7282](https://www.rfc-editor.org/rfc/rfc7282.html) describe process and consensus. A draft, repository or successful demo cannot guarantee adoption.

## Experiments that could change the recommendation

| Question | Next controlled test | Decision criterion |
|---|---|---|
| Does the win survive new conditions? | Two independent machines, Wi-Fi and wired links, several access rates and asymmetric loss, randomize unseen gaps. | Publish matched per-run intervals and failures. Drop the policy if it raises latency or congestion without enough reliability gain. |
| Can another design match it more simply? | Compare per-update streams, SCTP partial reliability, an independently implemented retry schedule and application acknowledgments over a WireGuard tunnel. | Prefer the simplest design meeting the endpoint’s reliability and latency budget. |
| Is redundant traffic fair? | Record outer bytes, CPU, energy, queue occupancy and competing flow goodput, including reverse-path loss. | Gate duplication on measured costs. The current cap is a bound, not a fairness proof. |
| Is the profile deployable? | Test independent signing providers, certificate rollover, MTU variation, consented dual-stack connectivity and relay availability. | Refuse production claims until a second implementation and failure matrix exist. |
| Can users recover after a crash? | Design a durable versioned journal, idempotency IDs and reconciliation tests across reconnects. | Never present a volatile receipt as persistent storage. |
| Can it serve teams or hide contacts? | Model membership, metadata and trust before evaluating MLS or anonymity services. | Separate these profiles. Do not reuse the two-party proof for groups. |

## Release gates

This lab release requires passing test vectors, cross-transport exchange, published raw data, no credentials and documented limitations. A public network service would additionally need independent review, bounded admission, key lifecycle management, safe idle timeouts, interoperability and measurements on real networks. Those gates remain open.
