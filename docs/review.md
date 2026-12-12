# Response to the two implementation reviews

**13 December 2026 · Software 0.3.0 · Protocol revision 2**

The reviews concern earlier snapshots, including [0.2.0](https://github.com/zamadshakil/kite-p2p/tree/v0.2.0). This is the maintainers' remediation record. Passing the checks below establishes specific implementation behavior. No reviewer, standards body or security auditor has certified this release.

## Engineering findings

| ID | Change and verification | Remaining boundary |
|---|---|---|
| KITE-001 | [Go framing](../internal/session/frame.go) and [Rust reader](../native/src/net.rs) distinguish a partial header or payload from boundary EOF. Exhaustive short-read tests include the zero-body-bytes case. | A disconnect cannot establish that a commit succeeded. |
| KITE-002 | [Go validation](../sdk.go) and [Rust validation](../native/src/lib.rs) run before installing and acknowledging a candidate. Tests check rejection, no receipt, rollback and terminal failure. | Plain receive methods deliberately accept well-formed snapshots. The application must supply its schema. |
| KITE-003 | [Go operation budget](../internal/session/repair.go) covers admission, write, optional copies and receipt. Rust applies an absolute deadline from dispatch. [Blocked pipe tests](../audit_test.go) and [native cancellation tests](../native/src/tests.rs) cover terminal outcomes. | A callback that never returns can block its owner. Neither SDK preempts user code. |
| KITE-004 | Go `PublishPreview` and Rust [`LivePublisher`](../native/src/live.rs) each expose one replaceable preview slot. Tests cover overwrite and commit. | The transport may already hold earlier datagrams. The synchronous APIs still wait for explicit receipts. |
| KITE-005 | Both require QUIC v1 and DATAGRAM negotiation. Current capacity is enforced on send. Rust no longer rejects a connection merely because it cannot currently carry 911 bytes. | No guarantee of delivery for a particular datagram size. The Go provider reports excessive size at send time. |
| KITE-006 | Optional copy or fast receipt capacity failures preserve stream recovery. [Go fallback test](../audit_test.go) and [Go/Rust delayed-original test](../native_test.go) check recovery. | A fatal connection error still ends the operation. |
| KITE-007 | [Go ticket vault](../internal/session/tickets.go) and [Rust store](../native/src/tickets.rs) scope inherited expiry to one handshake. Single-use, expired, overlapping and mixed-provider handshakes are tested. | Explicit opt-in, one in-memory entry per pair, no early data. A cache miss costs a full handshake. |
| KITE-008 | [Go](../internal/session/identity.go) and [Rust](../native/src/identity.rs) check pinned ML-DSA-44 leaves, self-signatures, validity, unique DNS name, signing use, both TLS roles and non-CA status. Rust generators now set random serials and explicit CA false. | Provider parsers may differ for exotic certificates. No claim of exhaustive X.509 equivalence. |
| KITE-009 | Both TCP readers have a 60-second read policy. Incomplete inbound authentication has bounded time and concurrency. [CLI checks](../lab/hosts/interop.py) include an abandoned TCP connection. | Go bounds each frame read. Rust renews its idle interval on progress. No public-service admission guarantee. |
| KITE-010 | Base QUIC admits one writer-opened bidirectional stream 0, disables application unidirectional streams and prevents the writer from accepting reader-initiated streams. The separate reset control has a distinct ALPN. | The experiment does not multiplex objects. |
| KITE-011 | [Error conventions](spec.md#closure-and-versioning) distinguish normal close, generic abort, bad state and application rejection. Go exposes matchable errors. Rust provides typed rejection and unknown outcome. | Transport loss can obscure a close code. A remote rejection does not prove the outcome to the writer. |
| KITE-012 | Both key generators use exclusive creation, private permissions and cleanup of newly created files on failure. The [Windows creator](../internal/session/private_windows.go) sets a protected DACL before writing. | A power loss between writes can leave one file. Use a private directory. This is not a transactional filesystem or hardware key store. |
| KITE-013 | Context cancellation while queued returns before dispatch. A dispatched Go commit without receipt wraps its cause in `ErrUnknownOutcome`. Rust uses a drop guard. Cancellation terminates a partially processed session. | If the caller drops a future it receives no result. Treat a dispatched commit as uncertain. |
| KITE-014 | [Invitation rules](extensions.md#signed-ice-signaling) define unique case-sensitive fields, exact signed bytes, size limits and expiry. Both implementations verify before claiming an offer, reject trailing objects and allow 30 seconds of positive skew. | The replay cache is local and volatile. Invitations contain temporary credentials and need a private channel. |

## Other re-audit items

| Earlier IDs | Evidence |
|---|---|
| H1–H3, M4–M6 | Removed the old headline table. [Archive caveats](benchmarks.md) explain the exhausted retry budget and reversed close result. Preview timestamps and cuts use the same monotonic counter as final delivery. [Matched controls](controls.md) separate Linux, Windows, the five later conditions and missed deadlines. |
| M1 | [`kite_state::session::Session`](../src/session.rs) stages the full duplicate policy. [Bounded enumeration](../native/src/tests.rs) covers three revision numbers, three kinds and prefixes through depth five. This is finite model checking of those examples only. |
| M2 | Listeners continue after handshake failures. QUIC v1, restricted signature advertisement and negative identity tests cover the native profile. Blank CLI lines, a bare preview marker and oversized messages are skipped. |
| M3, M7 | [Hosted checks](../.github/workflows/check.yml) compare the rebuilt module byte for byte, check Windows, run all Go race tests on Linux, Go and Rust fuzz smoke tests, formatting, Clippy and dependency advisories. [Release workflow](../.github/workflows/release.yml) builds and attests the Windows archive by tag. |
| M8 | [Lab code](../internal/lab) and [session code](../internal/session) are separate. CI rejects the heavy lab dependencies in `go list -deps .`. The SDK retains the Wasm transition engine. The old CLI dispatch helper moved inside the lab package. |
| L1, L5, L6 | Demo commit failures discard the pair. Reader termination closes or aborts its link even when run in a goroutine. The benchmark has two error slots. A queued receipt takes priority at the deadline. |
| L2, L7 | [Shared cases](vectors.json), [portable adapter](conformance.md), [Go](../vectors_test.go) and [Rust](../native/src/tests.rs) cover TCP, D/C/S conflicts, reorder and lane errors. [SDK guide](sdks.md) documents error matching, preview choices, listener lifetime and cleanup. |
| L3, L4, L9 | Windows key permissions, TCP deadlines, [governance](../GOVERNANCE.md), [conduct](../CODE_OF_CONDUCT.md), [issue templates](../.github/ISSUE_TEMPLATE) and [pull request checklist](../.github/pull_request_template.md) are included. |

## Dependency and assurance notes

The Go check initially reported six advisories through Pion DTLS 3.1.9. The [updated dependency graph](../go.mod) uses 3.1.16. See the [Go advisory database](https://pkg.go.dev/vuln/GO-2026-7040) and [successful hosted rerun](https://github.com/zamadshakil/kite-p2p/actions/runs/49016996746). The [follow-up run](https://github.com/zamadshakil/kite-p2p/actions/runs/49018209832) includes the WebRTC dependencies. A clean reachability result cannot rule out defects. The hosted mixed-process checks also reported a lower UDP receive-buffer ceiling than quic-go requested. We did not modify host settings. These small-message tests do not establish throughput. Cargo audit also reports [RUSTSEC-2026-0441](https://rustsec.org/advisories/RUSTSEC-2026-0441.html), a maintenance warning for `pin-utils` through the non-Windows dependency `webrtc-util → nix`. It remains visible in CI. Revisit when the upstream constraint changes.

## What still requires separate evidence

* Field measurements need two authorized endpoints and identified physical routes. The laptop and hosted runners establish the [documented limits](controls.md). No cellular, roaming or physical peer-to-peer WAN result is claimed.
* Go and Rust use different networking and TLS providers. They share state logic and project authorship. Neither is an independent external implementation. The [conformance kit](conformance.md) is intended to make one feasible.
* The [working text](draft-kite-state-00.md) has no IETF status. External security review, publication by named authors and standards-community feedback are outstanding.
* Broader comparisons still need browser WebTransport, independently optimized recovery, cross-traffic fairness, energy measurements and long-duration deployment data. The fixed retry budget and short observation window materially affect rankings.
