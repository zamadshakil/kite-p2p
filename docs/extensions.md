# Optional profiles and recovery rules

The [revision 2 specification](spec.md) defines the base exchange. A conforming base peer may omit all optional copies, tickets and discovery. The following choices describe the 0.2 reference implementation.

## Receipt timer

Use a fresh estimator per connection. Measure local elapsed time from sending an original to its matching receipt. Ignore repaired exchanges because a late receipt can be ambiguous. Ignore nonpositive samples and samples over 60 seconds. The first sample x sets mean S to x and deviation V to x/2. Subsequent samples use the old S in both updates.

```text
V = (3 V + abs(S - x)) / 4
S = (7 S + x) / 8
d = max(25 ms, S + max(S / 4, 2 V))
intervals = [d, d, d + d / 4]
```

Round down to integer nanoseconds at each division. Without an observation use d = 100 ms. Intervals start after the preceding send. The third interval is longer to spread the last available copy. Skip a copy if the planned send plus S cannot fit before the receipt deadline. Stop at a receipt, failure, expiry or three extra sends. Let QUIC handle congestion and retransmit stream data throughout. The matched datagram controls use their own observed times. The batch harness feeds the primer and received previews before the final send. It never passes the cut duration into a timer.

The smoothing weights come from [RFC 9002 $5.3](https://www.rfc-editor.org/rfc/rfc9002.html#section-5.3). These are application measurements. The floor, deviation multiplier and intervals are experimental parameters. The [Go](../recovery/timer.go) and [Rust](../native/src/timer.rs) implementations include the same test schedule. A timer can send an unnecessary copy when an acknowledgment is delayed.

## Reconnect profile

Both SDKs implement `kite-lab/2r`. Offer exactly this ALPN over QUIC when both operators select `kite.Reconnect` or Rust `Transport::Reconnect`. The initial handshake uses the same two pinned ML-DSA-44 identities and exclusive X25519MLKEM768 group as revision 2. A later connection may authenticate via the resumption PSK and a fresh hybrid exchange. Do not send early application data. Every session has new revision counters. See [TLS 1.3 $4.6.1](https://www.rfc-editor.org/rfc/rfc8446.html#section-4.6.1), [QUIC TLS](https://www.rfc-editor.org/rfc/rfc9001.html) and [Go TLS configuration](https://pkg.go.dev/crypto/tls@go1.27.5#Config).

The client uses a private one-entry session cache. The server keeps one opaque 32-byte random handle per provisioned pair. It consumes the matching handle once, under a mutex, even if a later binder check fails. Never serialize TLS state into a plaintext ticket. The two-minute window starts with the ticket from the full exchange. Renewal after resumption cannot extend that window. Reject early data. Verify the cached verified chain, exact leaf bytes, certificate dates, ALPN and negotiated group on every connection. Missing, superseded or expired state requires a full handshake. Recreate the profile on rotation.

This pays for one full handshake up front. Resumption uses proof of the shared secret in place of fresh certificate signatures. Compromise of that state or replay of a visible ticket affects security or availability. An observed handle may allow linking sessions. There is no claimed round-trip reduction on the wire. The study measures fewer bytes and lower elapsed time on the tested systems. See [implementation](../internal/session/tickets.go) and [lifetime tests](../internal/lab/tickets_test.go).

## Signed ICE signaling

This optional adapter is separate from application frames. It carries revision 2 QUIC over a single nominated [ICE](https://www.rfc-editor.org/rfc/rfc8445.html) UDP/IPv4 pair. Either permit one private or loopback host candidate each or require an explicitly provisioned [TURN](https://www.rfc-editor.org/rfc/rfc8656.html) relay candidate each. No automatic mode change, external default, address enumeration or mDNS is used for finding peers. Pion enumerates local interfaces to filter for the requested address. A TURN server learns addressing, traffic volume and timing. All payloads still use end-to-end peer TLS.

The application authenticates the two certificate digests in advance. A private channel transfers a binary envelope up to 8,192 bytes. Bytes 0–2419 are an ML-DSA-44 signature over the remaining exact UTF-8 JSON bytes with context `kite-lab/2 ice invitation v1`. Verify before decoding. Require a single UTF-8 JSON object with exactly the seven case-sensitive names below, each once. All values except Expires are strings. Reject duplicate, unknown, null or missing fields, fractional timestamps and trailing values. Verify the answer and its binding before consuming the offer. Abandon pending state after 120 seconds.

| Field | Value |
|---|---|
| From, To | Lowercase SHA-256 hex of sender and recipient certificate DER |
| Challenge | Empty string for the offer. For the answer, lowercase SHA-256 hex of the complete signed offer |
| Expires | Integer Unix seconds, valid for at most 120 seconds at issuance. Accept only now < Expires ≤ now + 150 to allow 30 seconds of positive clock skew |
| User, Password | Fresh ICE username fragment and password, lengths 4–256 and 22–256 bytes |
| Candidate | One [Pion candidate](https://pkg.go.dev/github.com/pion/ice/v4@v4.4.10) attribute value, maximum 512 bytes, UDP4 component 1 and a nonzero port |

The writer offers and controls ICE. The reader verifies recipient, role, freshness, exact allowed address and candidate type before connectivity checks. It remembers up to 64 unexpired offer digests per peer instance and rejects duplicates and excess offers. This cache does not survive a process restart. The answer binds the selected credentials to the original offer. Consume the pending offer once. Allow at most 12 seconds for ICE checks within the remote signal lifetime. Require the selected remote IP and port to match the signed candidate. Any subsequent peer change requires a new session. Only then establish ordinary pinned QUIC. A valid invitation alone grants no access to object state.

[Real loopback relay test](../discovery_test.go) · [Two virtual NATs](../nat_test.go) · [Implementation](../discovery.go) · [CLI example](sdks.md#authorized-discovery)
