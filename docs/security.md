# Threat model and assurance limits

**Scope.** Two live peers, a trusted verification ceremony and one object. An observer can record, delay, reorder, drop or substitute network packets. A stranger may present an unrelated key. One endpoint might disconnect. We consider a future adversary able to break classical public-key algorithms. The host OS, randomness, TLS provider, compiler, control browser and both application endpoints are trusted for honest execution.

| Goal or threat | Control and evidence | Residual exposure |
|---|---|---|
| Peer substitution | Pin exact DER and use normal mutual certificate verification. See [identity.go](../internal/session/identity.go) and [negative handshake tests](../validation_test.go). | An attacker controlling both invitation and verification channels can substitute an identity. |
| Record now, decrypt later | [Hybrid exchange](https://www.rfc-editor.org/rfc/rfc10024.html) combines classical and PQ components. [FIPS 204](https://csrc.nist.gov/pubs/fips/204/final) signatures authenticate peers. | Security depends on provider correctness, hardness, key handling and TLS composition. ML-DSA alone signs. No formal proof of this implementation. |
| Replay, reordering, stale state | No [early data](https://www.rfc-editor.org/rfc/rfc8446.html#section-8). One connection per revision space. [Rust invariants](../src/lib.rs) and [copy tests](../internal/lab/repair_test.go). | An authorized writer can lie or repeat semantic content in a new session. No durable deduplication. |
| Missing final receipt | Ordered delivery plus bounded copies. A matching receipt confirms installation in RAM. | A reader may apply state before its receipt disappears. Timeout is indeterminate. |
| Availability | Maximum 911-byte record, bounded delivery queue, limited QUIC streams, connection and window settings in [link.go](../internal/session/link.go). | The single-peer listener can be occupied. TCP has a 60-second read budget. Go applies it per frame and Rust per idle interval. Incoming TLS work is bounded to four active handshakes per listener or Rust accept call. No availability guarantee under overload, a partition or a hostile peer. |
| Privacy | Encrypted payload, fixed certificate name, no public lookup. | Endpoints, packet sizes, timing and possible identifiers remain visible. Local CLI output includes payload text. No Tor-level location protection. |
| Endpoint compromise | Ephemeral handshake keys, short-lived pinned leaf, manual rotation. | An exposed private key needs replacement. A live compromise can expose messages. No ratchet-based recovery. |
| Browser control | Loopback, random session path, Host and Origin checks, bounded JSON and no third-party requests. See [demo.go](../internal/lab/demo.go). | Local HTTP belongs to the trusted workstation. Anyone with equivalent local access may inspect the demo. Do not publish the live URL. |
| Runtime boundaries | Fixed Rust scratch buffer serialized under a mutex, bounded Wasm memory, no WASI imports. [Differential tests](../engine_test.go) compare a Go model. | A common design error could affect both. Concurrent receivers share a lock. No throughput or side-channel evaluation. |

## Operator controls

The [optional Go profiles](extensions.md) add two trust boundaries. A reconnect authenticates via a TLS resumption secret established under the original mutual handshake. Keep that memory private and discard both profiles on rotation. A signed invitation exposes temporary ICE credentials to the signaling channel. Restrict that channel to the intended peers. TURN sees addressing, timing and sizes. Use only an approved service and short-lived accounts. The example uses TURN over UDP and supplies no relay service.

Keep keys outside source control on a private volume. The Go generator creates a protected owner-only Windows DACL. The Rust generator limits access to the current SID before writing the PEM. Use a trusted directory and check permissions after copying files. Keep the entire signaling folder private too. On Unix the file mode is 0600 at creation. Reissue the identity and reverify pins after exposure, expiry or uncertain custody. Avoid sensitive content. Stop the demo after use. Use network policy approved by the operator. No public listener, system VPN, sustained traffic test or third-party security test is needed for any result.

## Evidence boundary

[Go tests](../results/tests.txt), [Rust tests](../results/rust-tests.txt), [repeat run](../results/repeat.txt) and [browser checks](../results/smoke.txt) are implementation evidence. No independent security audit or Daybreak scan is claimed. Neither FIPS algorithm selection nor successful negotiation establishes FIPS module validation. [Open questions](adoption.md) must be resolved before public deployment.
