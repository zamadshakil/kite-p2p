# Practical prior art

These comparisons use public documentation or source. The original study exercised quic-go, wireguard-go, Go TLS and the Rust/Wasm stack. The [0.2 evaluation](evaluation.md) adds Quinn, rustls and an isolated Pion ICE/TURN test. A similarity to a project does not transfer its performance or security guarantees.

| Implementation | What already works there | Decision or test for Kite |
|---|---|---|
| [Valve GameNetworkingSockets](https://github.com/ValveSoftware/GameNetworkingSockets) | Reliable and unreliable messages, priority and lanes for real-time games. | Closest product-level precedent. Compare a reliable checkpoint plus replaceable move policy with the same workload. |
| [Pion WebRTC](https://github.com/pion/webrtc) | Implementable DataChannels with established signaling and traversal options. | Use unordered channels for previews and a reliable channel for commits in a future browser control. Measure ICE setup separately. |
| [iroh](https://github.com/n0-computer/iroh) | QUIC-based peer identity and relay/direct routing. | Test its connection API as an embedding boundary. Check identity compatibility before reuse. |
| [Tailscale DERP](https://tailscale.com/kb/1232/derp-servers) | Relays can carry encrypted packets when a direct path is unavailable. | Measure relay delay, operator exposure and bandwidth cost separately. Never silently weaken identity checks. |
| [rust-libp2p](https://github.com/libp2p/rust-libp2p) | Composable transports, peer identifiers and discovery behavior. | Start with explicit invitations. Prototype a locator adapter without trusting a returned address. |
| [Hyperswarm](https://github.com/holepunchto/hyperswarm) | Topic-based peer discovery. | Evaluate unintended participation and query visibility before opening a rendezvous topic. |
| [moq](https://github.com/moq-dev/moq) | Objects and streams for live publication and subscriptions. | Compare expiration and relay semantics for multiple readers. One reader does not need a distribution tree. |
| [Quinn](https://github.com/quinn-rs/quinn) and [quiche](https://github.com/cloudflare/quiche) | Rust QUIC APIs offer a path to a native second transport implementation. | Verify DATAGRAM, pinned client certificates, hybrid group and TLS signature support end to end. [rustls group availability](https://docs.rs/rustls/latest/rustls/crypto/aws_lc_rs/kx_group/index.html) alone cannot demonstrate interoperability. |
| [quic-go](https://github.com/quic-go/quic-go) | Stream and DATAGRAM APIs over a Go TLS integration. | Used in the reference implementation and all QUIC controls. A common transport isolates much of the policy comparison. |
| [wireguard-go](https://git.zx2c4.com/wireguard-go/) | A userspace WireGuard device accepts a custom packet interface. | Two real devices and isolated in-process IP stacks. Prime its lazy handshake for the timer comparison. This is not a kernel tunnel benchmark. |
| [Go 1.27](https://go.dev/doc/go1.27), [Rust Wasm](https://doc.rust-lang.org/rustc/platform-support/wasm32-unknown-unknown.html) and [wazero](https://wazero.io/) | Provider-managed cryptography, a portable target and an in-process Wasm runtime. | Rust owns bounded parsing and the state transition. Go owns peer I/O, authentication, copy policy and measurement. Measure runtime crossing overhead separately before claiming native Rust speed. |

## Research decisions

- [P06–P12](papers.md) make implementation and endpoint conditions important. Record the versions and expose the raw observations. Include both a classical secure QUIC control and a matching hybrid control.
- [P13–P26](papers.md) motivate a freshness objective. Minion, partial reliability and age-sensitive scheduling are precedents. Do not claim to have invented mixed reliability.
- [P27–P35](papers.md) make cold discovery, churn and traversal separate experiments. The [DCUtR study](https://arxiv.org/abs/2604.12484) is deployment-specific. No Internet success percentage was transferred to Kite.
- Recent preprints on [PQ QUIC profiling](https://arxiv.org/abs/2612.10400) and [transport-induced thresholds](https://arxiv.org/abs/2612.12600) motivate measuring bytes through first confirmation and investigating path MTU and validation limits. The [QUIC 3× bound](https://www.rfc-editor.org/rfc/rfc9000.html#section-8.1) applies to a server before address validation. An aggregate bidirectional byte total cannot show whether that budget was exhausted.
- [P36–P56](papers.md) separate protocol proofs from operational deployment and anonymity. Formal models of other protocols cannot certify this composition.

The [catalogue](papers.csv) and [query log](queries.csv) are reusable search inputs. To extend them, retain a stable ID, link to the primary work, identify the relevant assumption and state a measurable consequence. Record conflicting studies and negative outcomes.
