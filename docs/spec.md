# Kite state delivery, revision 2

**Experimental implementation specification · 12 December 2026 · ALPN `kite-lab/2`**
This is a project draft. It has no IETF status, assigned port, registered ALPN or security certification. Normative terms follow [BCP 14](https://www.rfc-editor.org/rfc/rfc8174.html) when capitalized. See [integration](implement.md), [vectors](vectors.json) and [threat model](security.md).

## 1. Contract

One authenticated connection carries one bounded object from one writer to one reader. A preview is replaceable. A commit requests installation of a complete value in the reader’s volatile state. A mirror is an optional copy of that same commit. A receiving application maintains separate **displayed** and **committed** values. Every data record MUST stand alone. No deltas, multi-writer operations, durable side effects, counters or payments.

A receiver MAY lose previews. Commit progress requires a live connection and an application willing to accept the snapshot. A missing receipt leaves the outcome unknown. Session restart clears both values and the revision history. Durability requires a different application contract.

## 2. Discovery, identity and routing

Before dialing, both parties provision the remote public certificate and verify its 32-byte SHA-256 digest over the certificate's DER via an independent authenticated channel. The local profile uses lowercase hex in provisioning records, without separators. A provisioning record contains the profile version, transport choice, numeric IP, port, role, certificate, verified digest and an agreed object meaning. This is provisioning data, never a packet on the channel. A locator grants no authority. Use a known peer on an authorized network. Direct CLI endpoints use private or loopback addresses. With `-turn`, use an explicitly authorized numeric UDP server and approved remote relay IP. Neither grants identity.

The default writer dials the reader directly. Only these two principals can send state or receipts. Both implementations support a [signed ICE route and a distinct reconnect profile](extensions.md). Neither is required for base interoperability. Rotate or revoke by stopping sessions and replacing both trust configurations out of band.

## 3. Establishment

1. Each side generates its own unique ML-DSA-44 signing key. The supplied certificate generator uses a self-signed X.509 leaf, one subjectAltName `peer.kite.invalid`, digitalSignature, clientAuth and serverAuth, a random serial, a five-minute clock allowance at issue and 30 days of future validity. Exchange the leaf only. [FIPS 204](https://csrc.nist.gov/pubs/fips/204/final) and [RFC 9881](https://www.rfc-editor.org/rfc/rfc9881.html) define the signature and certificate encoding.
2. The default transport MUST use [QUIC v1](https://www.rfc-editor.org/rfc/rfc9000.html) with [RFC 9001](https://www.rfc-editor.org/rfc/rfc9001.html) and [RFC 9221 DATAGRAM](https://www.rfc-editor.org/rfc/rfc9221.html). Both endpoints MUST negotiate the extension. Capacity varies during a connection. A sender MUST skip any optional copy that does not fit the current DATAGRAM limit and continue waiting for the reliable receipt. Never fragment a record. A preview may remain unconfirmed. The explicit stream-only profile uses TLS over TCP with identical identity and suite checks. Do not probe other transports after an identity error.
3. Use full [TLS 1.3](https://www.rfc-editor.org/rfc/rfc8446.html), ALPN `kite-lab/2`, SNI `peer.kite.invalid` and exclusively X25519MLKEM768 as specified by [RFC 10024](https://www.rfc-editor.org/rfc/rfc10024.html). The TLS provider constructs and combines the X25519 and [ML-KEM-768](https://csrc.nist.gov/pubs/fips/203/final) shares and authenticates the transcript. Use provider-supported TLS 1.3 AEADs. Both peers MUST implement TLS_AES_128_GCM_SHA256. ML-DSA in TLS follows the implementation available in [Go 1.27](https://go.dev/doc/go1.27) and the [TLS draft](https://datatracker.ietf.org/doc/draft-ietf-tls-mldsa/06/). Confirm compatibility before mixing providers. Only the key exchange is hybrid. No private combiner.
4. These full-handshake requirements apply to `kite-lab/2`. For the explicitly negotiated `kite-lab/2r` exception, follow [reconnect](extensions.md#reconnect-profile). Require CertificateRequest, both certificate chains containing exactly one pinned leaf each, proof of possession and Finished authentication. Validate leaf self-signature, key type, validity period and intended usage. The writer validates the reader DNS name. Reject a reused local public key, invalid chain, digest mismatch, unrequested profile, resumed session, missing DATAGRAM negotiation on QUIC or handshake failure. Normal verification remains enabled. Use no tickets, PSK resumption, 0-RTT or application data before authenticated transport readiness.
5. The writer opens the first bidirectional stream, QUIC stream ID 0. No application unidirectional streams or further streams are defined. A peer can receive a DATAGRAM before seeing stream bytes. Send receipts back on the originating lane. Never depend on cross-lane ordering.

A normal full TLS handshake can let an initiator send application traffic after one network round trip over QUIC given sufficient bytes and no retries. Verification, anti-amplification restrictions, extra flights, loss and the receipt each have their own costs. TCP establishment is additional. The benchmark measures the actual time through the receipt.

## 4. Octet layout

All integers are unsigned, most significant octet first. One frame per DATAGRAM. On a stream, read exactly 11 header octets, verify the length bound, then read exactly that many payload octets. The next octet begins the next header. No padding or implicit terminator. Maximum frame length is 911 octets.

| Offset | Size | Field | Rule |
|---|---:|---|---|
| 0 | 1 | Kind | One of the six codes below |
| 1 | 8 | Revision | 1 through 2^64 − 1 |
| 9 | 2 | Payload length | 1–900 for data, zero for receipts |
| 11 | length | Snapshot | Opaque bytes in an agreed application schema |

| Kind in hex | Direction | QUIC lane | Meaning |
|---|---|---|---|
| 01 | Writer → reader | DATAGRAM | Preview a complete snapshot |
| 02 | Writer → reader | Stream | Commit a complete snapshot |
| 42 | Writer → reader | DATAGRAM | Mirror of 02, identical revision and payload |
| 81 | Reader → writer | DATAGRAM | Preview displayed in memory |
| 82 | Reader → writer | Stream | Commit applied, or original matched the saved mirror |
| c2 | Reader → writer | DATAGRAM | Mirror applied or matched current commit |

TCP carries only 01, 02, 81 and 82 on its single ordered byte stream. A local DATAGRAM size error fails that send. There is no application fragmentation. The application MUST validate its object schema before acknowledging. For the CLI each nonempty line is an opaque snapshot after removing the preview prefix. The graphical demo uses ASCII decimal x,y in 0–1000.

## 5. Writer

Assign a new strictly increasing revision to each original preview or commit within this connection. Never wrap. Do not wait on a preview for correctness. Coalesce replaceable previews when queuing. A writer MUST send 02 before its mirrors and MUST wait for a matching 82 or c2 before starting the next commit. This last rule permits bounded deduplication. Send no mirrors on TCP.

The 0.3 reference writers use the [per-path timer](extensions.md#receipt-timer). If a commit lacks a receipt at the next interval, send at most one 42 and stop after three copies total. Keep the stream active and use only congestion-controlled DATAGRAMs on the same authenticated connection. Timer constants are experimental policy. A conforming sender MAY omit every copy. The 0.1 archive used the last round trip plus 25% with a 16 ms floor.

Accept only an empty response matching expected lane, revision and kind. A c2 presupposes a mirror send. Discard late receipts for earlier revisions. The CLI waits 200 ms for a preview, the demo 150 ms. The commit receipt deadline is three seconds. On expiry, report **unknown**, end the session and reconcile at the application before a retry. The experimental batch harness measures a different 450 ms receiver window.

## 6. Reader and duplicate rules

Initialize D (displayed), C (committed), S (highest original on stream) and M (highest installed mirror) to zero. Keep the two current values separately. Process both lanes serially. Validate framing, direction and lane first. An error MUST leave application values unchanged and terminate processing.

1. For preview n ≤ D, discard without receipt. Otherwise replace displayed with n and send 81.
2. On a stream commit require n > S. Stage S = n and install it only if all checks pass. A mirror never updates S.
3. For QUIC commit or mirror n ≤ C, reject a stream original beyond M or any n = C with different contents. For n = C with matching contents, reissue its lane receipt without applying again. Silently discard an older permitted copy. TCP has no mirror exception and rejects repeated commits.
4. For a new commit or mirror reject n = D, which would reuse a preview revision. Store C = n and the payload. If this was a mirror, set M = n. Replace the display only if n > D. Emit 82 or c2 after installation.
5. Release state on close. Unknown types, zero revisions, nonempty receipts, impossible lengths, truncated frames, conflicting current contents or wrong lanes are errors. The reference closes at the application boundary. Do not depend on an error string or a specific QUIC close code.

**Safety sketch.** Initially D ≥ C = 0. A preview can only increase D. A new commit strictly increases C and sets D to max(D,n). A duplicate cannot change either. By induction D ≥ C and neither falls. Since the writer admits only one unconfirmed commit and stream originals remain ordered, a late original for a mirrored commit needs no new write. The reader remembers only the current payloads. It cannot audit a malicious writer's entire history.

### Acceptance and session failure

Validate a candidate against the application schema before installing it or advancing stream state. On rejection discard the candidate, send no receipt and abort. A successful receipt means acceptance in volatile memory. On a partial header or payload the receiver MUST report truncation even after transport close. Only a record boundary admits a clean close. An error terminates processing. A commit budget includes admission, write, repairs and receipt. An outcome is unknown after dispatch without confirmation. Reconnect starts with a new full snapshot agreed by the application.

### Closure and versioning

| QUIC code | Local meaning |
|---:|---|
| 0 | Normal session end at a record boundary |
| 1 | Aborted session, cancellation, transport failure or unspecified error |
| 2 | Detected invalid state transition or malformed record |
| 3 | Application rejected a proposed snapshot |

These application codes are local conventions. Transport errors, resets and races can hide them. A peer MUST NOT infer acceptance or rejection from connection closure. TCP has no application error packet. Never send a diagnostic containing payloads or credentials.

The 900-byte cap leaves space for framing and transport overhead on ordinary paths. Negotiation alone does not guarantee capacity. Reject unknown kinds and unsupported profiles, including unexpected extensions. Do not reinterpret a frame in a different profile. Deploy a new identifier for incompatible changes. Bind a single object, encoding, allowed writer, schema revision and maximum size in the authenticated provisioning record. This version has no on-wire schema negotiation or cross-session deduplication. After reconnect, choose authoritative state outside Kite and send a full commit before relying on new previews.

## 7. Conformance and change control

A version change requires a distinct application protocol identifier and shared review. The current identifier is local and experimental. Start with [machine-readable vectors](vectors.json), test both lanes including out-of-order delivery, test incorrect identity and an expired certificate, then exercise a complete exchange with the [independent writer](../examples/tlswriter/writer.go). Source anchors are [identity](../internal/session/identity.go), [transport](../internal/session/link.go), [copy policy](../internal/session/repair.go), [Rust core](../src/lib.rs) and [host](../internal/session/engine.go). The Rust `session::Session` stages duplicate handling and receipt decisions. The lower-level `Receiver` and WebAssembly export expect the host to filter duplicates first.
