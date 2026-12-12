# Contributing

Open an issue describing the user-visible behavior, the condition where it fails and the smallest test that distinguishes the change. Keep comparisons on loopback or explicitly authorized private test devices. Never upload certificates, keys, session URLs, packet captures with private contents or student identifiers.

1. Follow the [build guide](README.md). Submit Rust and Go tests for state and wire changes. Rebuild the Wasm file with Rust 1.98.0. Explain changes to [the profile](docs/spec.md) and update vectors in the same patch.
2. Run `cargo test --locked`, `go vet ./...`, `go test ./...` and both Python analyses. UI changes should keep keyboard controls, small screens and projector legibility. Inspect actual running pages.
3. Use new directories for experiments. Label timing units, missing samples, machines, code revisions and selection criteria. Include regressions. Do not compare cold setup to warm delivery.
4. Submit a focused pull request, describe the tradeoff and link the evidence. Contributions to the project are under MIT. Retain third-party notices.
