# Release history

## v0.2.0 · 12 December 2026

* Added a native Rust client and server, the Go application API and a cross-language test for both transports. Build the Go CLI with `go build ./cmd/kite`. The module root is now importable.
* Replaced the single-sample copy timer with smoothed receipt timing. Kept the 0.1 timer as an experimental control. The base wire format stays at revision 2.
* Added separate opt-in QUIC reconnects in Go, signed one-peer ICE signaling, an explicit TURN mode and tests with two virtual NATs.
* Added a six-pair live reconnect comparison, host and recovery distributions, CSV export, raw observations and reproducible hosted tests. See the [evaluation](docs/evaluation.md).

## v0.1.0 · 12 December 2026

First public lab release. Experimental application protocol revision 2. Includes a Rust state processor and Go host, explicit TLS/TCP profile, QUIC delivery with bounded copies, an independent stream-only writer, randomized local experiments, three-round live comparison and guided presentation. The earlier internal profile lacks the mirror types and is incompatible.

The implementation supports a single writer, a single reader and in-memory state. There is no public rendezvous service, anonymous routing, durable confirmation, cross-vendor QUIC compatibility guarantee or production security review.
