---
title: Replication of Replaceable Snapshots over Authenticated Transports
abbrev: Kite State
docname: draft-kite-state-00
category: exp
ipr: trust200902
stand_alone: yes
submissiontype: independent
author:
  - name: Kite contributors
date: 2026-12-13
---

# Abstract

This document describes an experiment in delivering complete snapshots from one writer to one reader. A preview can be superseded. A commit requests confirmation of installation in volatile memory. Separate frontiers preserve a newer display when an older commit arrives. An optional datagram copy can deliver a commit while its reliable original is waiting for retransmission.

**Working text for technical review.** No submission, endorsement, allocation or independent author review has occurred. The [implementation profile](spec.md) and [test vectors](vectors.json) carry the revision 2 details. This text identifies the proposed boundaries for an Internet-Draft. Named authors must agree to any submission and validate the generated document against [IETF author guidance](https://authors.ietf.org/).

# 1. Requirements and scope

The words MUST, MUST NOT, SHOULD and MAY have the meaning defined by [BCP 14](https://www.rfc-editor.org/info/bcp14) when capitalized. A session has one authenticated writer, one authenticated reader and one application-selected replaceable object. The application provisions the encoding, schema, identity pair, roles and authoritative restart value before opening a session. Updates MUST be complete. Any operation whose safety depends on executing every preceding update is outside this contract.

# 2. Core semantics

A record consists of one type octet, an unsigned 64-bit revision, an unsigned 16-bit payload length and exactly that many payload octets. Integers use network byte order. Revisions start above zero and MUST increase for each original. A sender MUST close before exhausting the counter. The maximum payload is 900 octets in this experiment. Data MUST be nonempty. Receipts MUST be empty. Reject unknown types and malformed frames.

| Data | Meaning | Receipt | QUIC lane |
|---|---|---|---|
| 01 | Preview | 81 | DATAGRAM |
| 02 | Commit | 82 | Stream |
| 42 | Exact commit copy | c2 | DATAGRAM |

Values are hexadecimal. The writer MUST send the original commit first, keep its reliable transmission active and await one matching receipt before the next commit. A mirror MUST contain the same revision and bytes. A copy receipt is valid only after a copy was sent. The writer MAY coalesce pending previews. A sender cannot infer installation from a transport acknowledgment.

Initialize displayed D, committed C, stream original S and latest installed mirror M to zero. Evaluate records serially. Apply these rules to a candidate state.

1. Ignore a preview at or below D. A newer one advances only D.
2. A stream original MUST exceed S. Stage S at this revision. A copy leaves S unchanged.
3. A commit or copy at or below C is invalid on the TCP binding. On QUIC reject an original beyond M in this branch. If the revision equals C, require byte equality with the saved value and repeat the appropriate receipt. Otherwise discard the permitted obsolete copy silently.
4. For a new commit or copy, reject a revision equal to D. Advance C and its value. Advance M for a mirror. Advance D only if the new revision exceeds it.
5. The application MUST validate a changed candidate before installing it. Rejection or a protocol error MUST leave the prior application state intact, send no success receipt and terminate the session. After installation, return the receipt on the same lane. Receipt transmission failure cannot undo an accepted change.

**Invariant.** Initially C ≤ D. A preview only increases D. A new save sets D to the larger of D and the new C. A duplicate changes neither frontier. Therefore C ≤ D holds after every accepted step. The stream counter and copy history permit bounded duplicate checking. No rule proves exactly-once execution across sessions. A missing receipt leaves the outcome unknown.

# 3. QUIC and TCP bindings

Use [QUIC v1](https://www.rfc-editor.org/rfc/rfc9000.html) and [QUIC DATAGRAM](https://www.rfc-editor.org/rfc/rfc9221.html). The writer opens bidirectional stream 0. Carry concatenated length-delimited records on it. Each datagram carries exactly one frame. A receiver MUST allow cross-lane reordering and reject a record on an invalid lane. Both peers MUST negotiate datagram support. A local size limit MUST NOT cancel the reliable original. Suppress optional copies that cannot fit. All traffic remains subject to transport congestion control. The [experimental timer](extensions.md#receipt-timer) is a local policy.

The explicit TCP binding uses the same records on a single TLS stream. Only 01, 02, 81 and 82 are permitted. A partial header or body is an error on either stream binding. Clean close requires a record boundary. The [local error codes](spec.md#closure-and-versioning) provide diagnostics only.

# 4. Authentication and extensions

The current security profile requires mutually authenticated [TLS 1.3](https://www.rfc-editor.org/rfc/rfc8446.html), [QUIC TLS](https://www.rfc-editor.org/rfc/rfc9001.html) for QUIC, X25519MLKEM768 and pinned ML-DSA-44 leaves. The full authentication checks, SNI, certificate fields and negotiated parameters appear in [establishment](spec.md#3-establishment). Reject early data, automatic fallback and incompatible profiles. The local ALPN is `kite-lab/2`.

The optional [reconnect profile](extensions.md#reconnect-profile) uses `kite-lab/2r`, a single-use ticket, a nonrenewable two-minute server deadline and fresh hybrid key agreement. Both profiles start with empty object state. The optional [reachability profile](extensions.md#signed-ice-signaling) exchanges signed short-lived ICE information through a confidential channel. Route selection cannot authorize a new peer. It uses the full QUIC profile.

# 5. Security and privacy considerations

Traffic analysis remains possible. Observers can associate addresses, sizes, timings and ticket handles. A relay sees traffic metadata. An authorized peer can send misleading content, delay replies or consume resources. Use explicit admission limits, payload bounds, timeouts, independent pin verification, application validation and key rotation. A new session requires application reconciliation. No identity hiding, persistence, group consistency, post-compromise healing or universal delivery guarantee is claimed. See the [threat model](security.md).

# 6. IANA considerations

This working text requests no allocation. The experimental ALPN strings and code points are local conventions. Before requesting registration, check the [ALPN registry](https://www.iana.org/assignments/tls-extensiontype-values/) and document collision handling, interoperability and change control. An incompatible binding MUST use a distinct identifier and explicit operator agreement.

# 7. Evidence needed before submission

Obtain an implementation from another team working only from the specification. Run the [portable suite](conformance.md), negative handshake tests and mixed sessions. Compare independent application policies on measured physical paths and under competing traffic. Record failure rates, queue behavior, extra bytes and CPU costs. Seek application and transport review before deciding whether semantics alone justify standardization. Track unresolved matters in [the review record](review.md).
