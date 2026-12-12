# Kite

**A live experiment in reliable peer-to-peer state delivery.** Drag a point. Intermediate positions can be replaced. The final position matters. Kite tests whether a receiver can keep moving through loss and still confirm where the point landed.

[Download the lab](https://github.com/zamadshakil/kite-p2p/releases/latest) · [Implement the protocol](docs/implement.md) · [Read the draft](docs/spec.md) · [Inspect the data](docs/benchmarks.md) · [Run the demo](showcase/demo.md)

![Kite comparing delivery using an actual three-round trace](showcase/dashboard.png)

**Software 0.3.0 · Wire revision 2 · Experimental**

[Review findings and fixes](docs/review.md) · [Run the compatibility tests](docs/conformance.md) · [Reproduce the comparison](docs/controls.md)

## What changed in 0.3

* **Check before confirming.** Go `ReceiveValidated` and Rust `receive_validated` let your application reject an invalid update. The previous snapshot stays intact. A failed commit can leave the writer unsure what arrived.
* **Use either implementation.** Go and Rust can both exchange signed ICE invitations, use an approved UDP TURN relay and opt into short-lived QUIC session tickets. [Mixed-language tests](native_test.go) check actual TLS reuse and application behavior after a missing receipt.
* **Import the SDK on its own.** The Go package no longer imports the lab, its charts, WireGuard or gVisor. Start with the [SDK guide](docs/sdks.md).

## What the data supports

In the [0.3 loopback study](docs/controls.md), Kite delivered earlier than QUIC with a separate stream for each update in **32 of 40 pairs** across five interruption settings on hosted Linux. Both delivered all 40 by 450 ms. Kite used 96 extra application copies. Under longer simulated delays, Kite and both matched datagram controls each delivered **23/24**. A separate [WebRTC data-channel experiment](docs/controls.md#webrtc-data-channels) counted 40/40 Kite releases and 24/40 Pion WebRTC releases within 450 ms across the five cuts. A release can arrive after the cutoff. Physical two-peer WAN and cellular results remain open.

In the [0.2 controlled study](docs/evaluation.md), reconnecting replaced the large ML-DSA certificate exchange with a TLS pre-shared key and fresh hybrid key exchange. The median UDP payload through the first receipt fell by about 70% on each host. **The round-trip count stays the same.** First contact still uses mutual certificates. No early data is permitted.

The adaptive timer used fewer copies and improved pooled p95 in that study. Its pooled median was slower on both hosts. Treat hosted Linux as the primary series. See the [earlier Windows experiment](docs/benchmarks.md) for its specific workload, controls and timing limitations. No result establishes universal superiority or production safety.

![Recorded reconnect distributions with a live test control](showcase/reconnect.png)

## Run it

Download the Windows x64 ZIP from [Releases](https://github.com/zamadshakil/kite-p2p/releases/latest) and extract it. Run `kite.exe demo` in a terminal in the extracted directory, then open the private address it prints on that computer. The demo runs three short rounds automatically. Press Ctrl+C in the terminal to stop. No administrator privileges, VPN driver, cloud service or real network target required.

For a recorded classroom backup, open `showcase/replay.html` from a downloaded checkout. It replays actual observations offline. GitHub's file viewer displays the source. See [presentation](showcase/index.html) and [speaker guide](showcase/demo.md).

### Build from source

Go 1.27.5 and the checked-in Rust Wasm artifact are sufficient for the main binary. Use Rust 1.98.0 with a native linker to rebuild the state engine. Python 3.11 runs the analyses without external packages. Use a clean Git checkout. Commands below use PowerShell. For Unix, use `-o kite` and `./kite`.

```powershell
rustup target add wasm32-unknown-unknown
cargo test --locked
cargo run --locked --example state
cargo build --locked --release --target wasm32-unknown-unknown
python lab/verify_wasm.py target/wasm32-unknown-unknown/release/kite_state.wasm
go mod verify
go vet ./...
go test ./...
go build -trimpath -buildvcs=false -o kite.exe ./cmd/kite
.\kite.exe demo
```

For native Rust networking, build the separate crate with a working C toolchain for AWS-LC. The release binary goes under `native/target/release` with the default Cargo target directory.

```sh
cargo test --manifest-path native/Cargo.toml --locked
cargo build --manifest-path native/Cargo.toml --release --locked
```

The Go host runs the shared Rust state transition via wazero. Native Rust links it directly. The [independent writer](examples/tlswriter/writer.go) implements the TCP profile without the reference codec.

### Reproduce the measurements

```powershell
python lab/analyze.py
python lab/sweep.py
python lab/study.py
python lab/controls.py
python lab/conformance.py
.\kite.exe controls out-controls
.\kite.exe channels out-channels
.\kite.exe study out-study
.\kite.exe bench out-bench
python lab/analyze.py out-bench
.\kite.exe sweep out-sweep
python lab/sweep.py out-sweep
```

Choose fresh output directory names. The batch commands run on loopback. The standalone script validates and rebuilds the checked-in dashboard data. Timing depends on machine load and software versions. Keep new observations separate from the original measurements.

## How it works

1. Verify a peer certificate fingerprint through a trusted channel. Establish mutual TLS 1.3 with X25519MLKEM768 key agreement and ML-DSA-44 authentication. The local lab creates temporary identities in memory.
2. For each replaceable preview, send a complete value with a new revision over QUIC DATAGRAM. Put commitments on an ordered stream. If a receipt is late, send up to three copies over the datagram lane. QUIC handles stream recovery.
3. Accept newer positions. A late commitment can advance saved state without rolling back the display. A receipt means applied in memory. Losing all feedback leaves the writer unsure.

This is an experimental application protocol over QUIC with an explicit TLS/TCP alternative. It is limited to one writer, one reader and a prearranged private route. It does not provide public discovery, durable storage, anonymous routing or a production security guarantee.

## Verify a release

Download the archive and checksum file from the [release page](https://github.com/zamadshakil/kite-p2p/releases). From that folder, use the GitHub CLI to verify the signed build provenance against the exact tag.

```sh
gh attestation verify Kite-windows-x64.zip --repo zamadshakil/kite-p2p --source-ref refs/tags/v0.3.0
```

The provenance covers the ZIP. The executables do not carry Authenticode signatures. See [GitHub's verification guide](https://docs.github.com/en/actions/how-tos/secure-your-work/use-artifact-attestations/use-artifact-attestations).

## Documentation

| For | Start here |
|---|---|
| Application developers | [SDKs and invitations](docs/sdks.md) · [Optional profiles](docs/extensions.md) · [Go example](examples/pair/main.go) · [Rust example](native/examples/publish.rs) |
| Engineering teams | [Specification](docs/spec.md) · [Integration guide](docs/implement.md) · [Wire vectors](docs/vectors.json) · [Threat model](docs/security.md) |
| Research | [First principles](docs/principles.md) · [Protocol matrix](docs/matrix.md) · [56 annotated works](docs/papers.md) · [Practical projects](docs/projects.md) |
| Review | [Evidence index](results/README.md) · [Benchmarks](docs/benchmarks.md) · [Deployment and open problems](docs/adoption.md) |
| Presenters | [Speaker guide](showcase/demo.md) · [Editable slides](showcase/index.html) · [Recorded playback](showcase/replay.html) |
| Contributors | [Governance](GOVERNANCE.md) · [Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [Change log](CHANGELOG.md) |

[MIT](LICENSE) for original project material. The bundled [Manrope font](lab/fonts/OFL.txt) retains its own license. See [third-party notices](THIRD_PARTY.md). The cited papers and project names belong to their respective authors.
