# Kite

**A live experiment in reliable peer-to-peer state delivery.** Drag a point. Intermediate positions can be replaced. The final position matters. Kite tests whether a receiver can keep moving through loss and still confirm where the point landed.

[Download the lab](https://github.com/zamadshakil/kite-p2p/releases/latest) · [Implement the protocol](docs/implement.md) · [Read the draft](docs/spec.md) · [Inspect the data](docs/benchmarks.md) · [Run the demo](showcase/demo.md)

![Kite comparing delivery using an actual three-round trace](showcase/dashboard.png)

## What changed in 0.2

* **Two implementations.** The [Rust client and server](native/src) exchange snapshots directly with the [Go SDK](sdk.go) over QUIC and TLS/TCP. They use different TLS providers. See the [integration walkthrough](docs/sdks.md).
* **Reconnect measurements.** In 24 pairs per host, the optional Go ticket profile cut median UDP payload through the first confirmed snapshot by about 70% on Windows and hosted Linux. The first contact still requires full mutual authentication.
* **Recovery tradeoff.** Across 240 scripted trials per policy, the current and previous timers both applied every final position within 450 ms. The new one sent 465 extra copies against 523 and improved p95 on both hosts. The pooled median on each host was slower. See the [methods, raw samples and limitations](docs/evaluation.md).
* **Access by invitation.** Go supports signed ICE offers on an approved private route or a provisioned TURN relay. The [virtual NAT test](nat_test.go) runs without external servers.

![Recorded reconnect distributions with a live test control](showcase/reconnect.png)

## Original 0.1 experiment

In one Windows loopback study with **10 ms added each way**, a **24 ms** outbound interruption and 12 rounds per condition, these were the median receiver arrival times. A separate sweep used a **110 ms** interruption.

| Policy | First fresh move, 24 ms cut | Final position, 24 ms cut | Saved within 450 ms, 110 ms cut |
|---|---:|---:|---:|
| Kite | 37.6 ms | 38.2 ms | 12/12 |
| One QUIC stream | 59.7 ms | 78.7 ms | 12/12 |
| QUIC datagrams with matched retries | 38.2 ms | 38.4 ms | 0/12 |
| UDP inside WireGuard with matched retries | 38.3 ms | 39.3 ms | 0/12 |

**Where it loses.** The plain stream delivered the final position sooner in the 75 ms cut. WireGuard had the smaller and faster cold exchange. Unreliable paths matched much of the movement benefit. The results compare application policies on one machine. [Methods, uncertainty and all nine controls and variants](docs/benchmarks.md).

## Run it

Download the Windows x64 ZIP from [Releases](https://github.com/zamadshakil/kite-p2p/releases/latest) and extract it. Run `kite.exe demo` in a terminal in the extracted directory, then open the private address it prints on that computer. The demo runs three short rounds automatically. Press Ctrl+C in the terminal to stop. No administrator privileges, VPN driver, cloud service or real network target required.

For a recorded classroom backup, open `showcase/replay.html` from a downloaded checkout. It replays actual observations offline. GitHub's file viewer displays the source. See [presentation](showcase/index.html) and [speaker guide](showcase/demo.md).

### Build from source

Go 1.27.5 and the checked-in Rust Wasm artifact are sufficient for the main binary. Use Rust 1.98.0 with a native linker to rebuild the state engine. Python 3.11 runs the analyses without external packages. Use a clean Git checkout. Commands below use PowerShell. On Unix use `cp` and `./kite`.

```powershell
rustup target add wasm32-unknown-unknown
cargo test --locked
cargo run --locked --example state
cargo build --locked --release --target wasm32-unknown-unknown
Copy-Item target/wasm32-unknown-unknown/release/kite_state.wasm lab/kite_state.wasm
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
.\kite.exe study out-study
.\kite.exe bench out-bench
python lab/analyze.py out-bench
.\kite.exe sweep out-sweep
python lab/sweep.py out-sweep
```

Choose fresh output directory names. The three batch commands run on loopback. The standalone script validates and rebuilds the checked-in dashboard data. Timing depends on machine load and software versions. Keep new observations separate from the original measurements.

## How it works

1. Verify a peer certificate fingerprint through a trusted channel. Establish mutual TLS 1.3 with X25519MLKEM768 key agreement and ML-DSA-44 authentication. The local lab creates temporary identities in memory.
2. For each replaceable preview, send a complete value with a new revision over QUIC DATAGRAM. Put commitments on an ordered stream. If a receipt is late, send up to three copies over the datagram lane. QUIC handles stream recovery.
3. Accept newer positions. A late commitment can advance saved state without rolling back the display. A receipt means applied in memory. Losing all feedback leaves the writer unsure.

This is an experimental application protocol over QUIC with an explicit TLS/TCP alternative. It is limited to one writer, one reader and a prearranged private route. It does not provide public discovery, durable storage, anonymous routing or a production security guarantee.

## Documentation

| For | Start here |
|---|---|
| Application developers | [SDKs and invitations](docs/sdks.md) · [Optional profiles](docs/extensions.md) · [Go example](examples/pair/main.go) · [Rust example](native/examples/publish.rs) |
| Engineering teams | [Specification](docs/spec.md) · [Integration guide](docs/implement.md) · [Wire vectors](docs/vectors.json) · [Threat model](docs/security.md) |
| Research | [First principles](docs/principles.md) · [Protocol matrix](docs/matrix.md) · [56 annotated works](docs/papers.md) · [Practical projects](docs/projects.md) |
| Review | [Evidence index](results/README.md) · [Benchmarks](docs/benchmarks.md) · [Deployment and open problems](docs/adoption.md) |
| Presenters | [Speaker guide](showcase/demo.md) · [Editable slides](showcase/index.html) · [Recorded playback](showcase/replay.html) |
| Contributors | [Contributing](CONTRIBUTING.md) · [Security policy](SECURITY.md) · [Change log](CHANGELOG.md) |

[MIT](LICENSE) for original project material. The bundled [Manrope font](lab/fonts/OFL.txt) retains its own license. See [third-party notices](THIRD_PARTY.md). The cited papers and project names belong to their respective authors.
