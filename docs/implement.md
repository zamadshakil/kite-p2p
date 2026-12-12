# Integrating Kite

For version 0.3 start with the [Go and Rust SDKs](sdks.md). Both implement the default protocol. The independent stream writer and the state-only dependency below are useful when testing your own implementation.

Choose a bounded, replaceable value such as a shared pointer. Define an encoding, authorize one writer, decide what counts as a commit and decide how to reconcile after a disconnect. If a missing event changes the meaning of the next one, keep those events on a reliable ordered channel.

## 1. Bring up two processes

Build the [repository](../README.md) or unpack the Windows release. Run these commands in a **new private scratch directory** with the executable. Use two terminals in that directory. Each printed SHA-256 value covers the DER leaf. Hashing the PEM text gives the wrong digest.

```powershell
.\kite.exe identity reader
.\kite.exe identity writer
```

Copy the writer digest into the reader terminal and the reader digest into the writer terminal. On separate machines transfer only the public certificates and authenticate both digests through a trusted channel. Keep each private key on its own device. This same-computer exercise checks framing and mutual TLS.

```powershell
# Terminal A
$writerHash = Read-Host 'Verified writer digest'
.\kite.exe listen -addr 127.0.0.1:9443 -id reader -peer writer.crt -pin $writerHash
```

```powershell
# Terminal B, within 60 seconds
$readerHash = Read-Host 'Verified reader digest'
@('~moving','placed','/quit') | .\kite.exe send -addr 127.0.0.1:9443 -id writer -peer reader.crt -pin $readerHash
```

Look for `X25519MLKEM768`, `ML-DSA-44` and `kite-lab/2` on both sides. The receiver should finish at displayed revision 2 and committed revision 2 with value `placed`. The initial preview is expendable. Use `-tcp` on both commands to test the stream-only profile. If pin verification fails, stop and recheck the trusted material. Never disable chain validation.

## 2. Embed a writer or receiver

**Rust.** Use `cargo run --locked --example state` to see revision 9 displayed while revision 8 is committed. [The complete example](../examples/state.rs) links the crate natively without Wasm. For a local checkout, add this dependency to the application manifest.

```toml
[dependencies]
kite-state = { path = "../kite-p2p" }
```

For a pinned build use `kite-state = { git = "https://github.com/zamadshakil/kite-p2p", tag = "v0.3.0" }`. Pass each frame to `session::Session::stage`. The result contains a proposed session, the display/save decision and an optional receipt kind. Validate the candidate, install it, then send its receipt. An ignored duplicate can need a receipt. See [the full receiver](../src/session.rs) and [the native networking crate](../native/src/lib.rs). The lower-level `Receiver::accept` alone has no duplicate history.

**Go.** The [independent writer](../examples/tlswriter/writer.go) uses only the Go standard library. It constructs and checks raw headers independently of the server and Rust core. Build it from the repository, then run it from the scratch directory against the reader above started with `-tcp`.

```powershell
# Build in the repository, placing the executable in your scratch directory
go build -trimpath -o writer-example.exe ./examples/send
# In the directory with the writer identity and the built executable
.\writer-example.exe 127.0.0.1:9443 writer reader.crt $readerHash
```

For software integration call `tlswriter.Push(ctx, addr, prefix, peerPath, pin, preview, commit)`. Its example contract sends one pair then closes. [The interop test](../interop_test.go) rejects a bad pin and exercises the valid path against the reference server. The example and Go SDK share Go TLS. The networked Rust SDK uses Quinn with rustls and AWS-LC. Both SDKs share Rust transition logic. An external implementation written independently from this specification remains open.

## 3. Implement from another language

Start with the [offline conformance driver](conformance.md). Use its subprocess interface to compare an independent decoder before opening a socket.

- Follow [the six wire types and transition rules](spec.md). Obtain a TLS backend supporting every required group, certificate and TLS signature. Check negotiated properties after handshake. A compatible classical-only build must fail this profile.
- Test [vectors.json](vectors.json) without networking first. All byte fields are hex. Large revision numbers are decimal strings to avoid JavaScript precision loss. Each trace row gives kind, revision, payload, expected displayed revision, expected committed revision and expected receipt. A dash means silence. The trace describes arrival order, so a mirror can precede its original.
- Start with the stream-only option, then require DATAGRAM negotiation, route 01/42 and 81/c2 over it and use the single stream for 02/82. Preserve record boundaries. Reject a second writer. Never process an unauthenticated snapshot.
- Repeat missing receipt, duplicate mirror, reordered preview, stream truncation, expired certificate and reset cases. Record versions, settings and failures. Run `go test -run "TestPublishedVectors|TestIndependentTCPWriter|TestRecoveryReceipt" ./...` to compare reference behavior.
- Prefer a test-only environment until identity storage, authorization, timeout policy, admission limits and schema negotiation have an owner. See [deployment gates](adoption.md).
