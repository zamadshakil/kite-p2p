# Contributing

Follow the [code of conduct](CODE_OF_CONDUCT.md) and [review policy](GOVERNANCE.md). If you want a self-contained task, implement a reader from [the specification](docs/spec.md) in another language and run the [offline adapter](docs/conformance.md). For measurement work see the [paired controls](docs/controls.md).

Open an issue describing the user-visible behavior, the condition where it fails and the smallest test that distinguishes the change. Keep comparisons on loopback or explicitly authorized private test devices. Never upload certificates, keys, session URLs, packet captures with private contents or student identifiers.

1. Follow the [build guide](README.md). Submit Rust and Go tests for state and wire changes. Rebuild the Wasm file with Rust 1.98.0. Explain changes to [the profile](docs/spec.md) and update vectors in the same patch.
2. Run `cargo test --locked`, `cargo test --locked --manifest-path native/Cargo.toml`, `go vet ./...`, `go test ./...` and the analyses in [CI](.github/workflows/check.yml). Verify cross-language changes with [the interoperability exercise](docs/evaluation.md#reproduction-and-evidence). UI changes should keep keyboard controls, small screens and projector legibility. Inspect actual running pages.
3. Use new directories for experiments. Label timing units, missing samples, machines, code revisions and selection criteria. Include regressions. Do not compare cold setup to warm delivery.
4. For the optional browser check, install Playwright for Python in a local development environment and its Chromium browser. Run `python lab/check_ui.py ./kite.exe qa-output` with a fresh output directory. Set `KITE_CHROME` to an existing Chrome executable to use that browser. The check uses loopback, including port 19443, creates temporary identities and writes screenshots and trace exports only to the chosen directory. Use `python lab/replay.py` to rebuild the offline viewer from the published JSON. The viewer and the running demo use the same chart code.
5. Submit a focused pull request, describe the tradeoff and link the evidence. Contributions to the project are under MIT. Retain third-party notices.
