# Release history

## v0.3.0 · 13 December 2026

* Keep the six revision 2 records. Both SDKs now cover signed ICE, an operator-provisioned TURN relay and the optional two-minute reconnect profile. No early data.
* Stage proposed snapshots, validate before acknowledging, preserve the reliable original on optional capacity failure and classify truncated reads. Add typed uncertain outcomes and bounded latest-value publishers.
* Restrict native QUIC versions and signature advertisement. Limit inbound handshakes, protect new key files and enforce an idle policy. Update the DTLS dependency used by Pion.
* Extract the private lab package. Applications should use the peer SDK. The old CLI dispatcher moved out of the public package. Go Close methods now return errors. Code that implements a custom interface or stores a method value may need to change.
* Add a full staged Rust receiver and [portable conformance driver](docs/conformance.md). Publish [paired controls](docs/controls.md) and the [review record](docs/review.md). Release builds include signed provenance.

## v0.2.0 · 12 December 2026

* Added a native Rust client and server, the Go application API and a cross-language test for both transports. Build the Go CLI with `go build ./cmd/kite`. The module root is now importable.
* Replaced the single-sample copy timer with smoothed receipt timing. Kept the 0.1 timer as an experimental control. The base wire format stays at revision 2.
* Added separate opt-in QUIC reconnects in Go, signed one-peer ICE signaling, an explicit TURN mode and tests with two virtual NATs.
* Added a six-pair live reconnect comparison, host and recovery distributions, CSV export, raw observations and reproducible hosted tests. See the [evaluation](docs/evaluation.md).

## v0.1.0 · 12 December 2026

First public lab release. Experimental application protocol revision 2. Includes a Rust state processor and Go host, explicit TLS/TCP profile, QUIC delivery with bounded copies, an independent stream-only writer, randomized local experiments, three-round live comparison and guided presentation. The earlier internal profile lacks the mirror types and is incompatible.

The implementation supports a single writer, a single reader and in-memory state. There is no public rendezvous service, anonymous routing, durable confirmation, cross-vendor QUIC compatibility guarantee or production security review.
