# Release history

## v0.1.0 · 12 December 2026

First public lab release. Experimental application protocol revision 2. Includes a Rust state processor and Go host, explicit TLS/TCP profile, QUIC delivery with bounded copies, an independent stream-only writer, randomized local experiments, three-round live comparison and guided presentation. The earlier internal profile lacks the mirror types and is incompatible.

The implementation supports a single writer, a single reader and in-memory state. There is no public rendezvous service, anonymous routing, durable confirmation, cross-vendor QUIC compatibility guarantee or production security review.
