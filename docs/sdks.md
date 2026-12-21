# Embed Kite 0.3

Choose one object whose newest snapshot can replace an older one. A shared pointer, a slide position or a diagram selection is a good fit. A receipt confirms the receiver installed a value in memory. A new session starts from revision zero. Reconcile with an application snapshot after reconnecting.

| Capability | Go module | Rust crate |
|---|---|---|
| Generate ML-DSA-44 credentials and verify a pin | Yes | Yes |
| QUIC v1 stream, DATAGRAM and copies | Yes | Yes |
| TLS/TCP stream-only | Yes | Yes |
| Optional ticket profile | `kite.Reconnect` | `Transport::Reconnect` |
| Signed ICE and TURN adapter | `Peer.Offer` and `Peer.Answer` | `Credentials::offer`, `Credentials::answer` |

Both base implementations support the same six [record types](spec.md). Rust uses [Quinn](https://docs.rs/quinn/0.11.12/quinn/), Tokio, [rustls with AWS-LC](https://docs.rs/rustls/latest/rustls/crypto/aws_lc_rs/index.html) and the linked state crate. It runs without Go or WebAssembly. The Go receiver runs the Rust state machine using wazero. Both ship from source. No registry account or package publication is necessary.

## Establish trust once

Build from the [repository instructions](../README.md) or extract the Windows bundle. In a fresh private working directory, run `kite identity alice` and `kite-native identity bob`. Either binary can issue either identity. On separate devices generate each identity on its owner's machine. Share only `alice.crt` and `bob.crt`. Check the two printed SHA-256 fingerprints over a separate trusted channel. Keep the key files private. The examples assume both public certificates have arrived.

Test the two implementations using PowerShell. On Unix use the executable names without the Windows extension. Substitute a private address only on an approved network.

```powershell
# Reader terminal
$alice = Read-Host "Verified Alice fingerprint"
.\kite-native.exe listen -id bob -peer alice.crt -pin $alice -addr 127.0.0.1:9443

# Writer terminal
$bob = Read-Host "Verified Bob fingerprint"
.\kite.exe send -id alice -peer bob.crt -pin $bob -addr 127.0.0.1:9443
```

Type `~drag`, then `placed`, then `/quit`. Expect receipts for revisions 1 and 2 on a clean path. The reader's saved value should be `placed`. Add `-tcp` at both ends to try TLS over TCP. Swap executables to reverse which language handles incoming data.

## Go

In a consuming Go module, use `go get github.com/zamadshakil/kite-p2p@v0.3.0`. From the source checkout run `go run ./examples/pair ALICE_PIN BOB_PIN` with test identities in the working directory. This [complete example](../examples/pair/main.go) creates two connections on a local ephemeral port. The second uses a ticket if the first session supplied it. In applications keep the same peer object for the same two credentials and transport.

```go
import (
    "context"
    "net/netip"
    kite "github.com/zamadshakil/kite-p2p"
)

func publish(ctx context.Context, peer *kite.Peer, addr netip.AddrPort) error {
    w, err := peer.Dial(ctx, addr)
    if err != nil { return err }
    defer w.Close()
    _, err = w.Commit(ctx, []byte("page=4"))
    return err
}
```

Construct the sender with `kite.Load("alice", "bob.crt", bobPin, kite.QUIC)`. The receiving app loads Bob's key and Alice's pin, calls `Listen`, then `Accept(ctx)` and `Receive(ctx, callback)`. Close the listener when finished. The callback sees immutable byte strings in `Value` and `Saved`. It executes synchronously before the receipt. Queue any slow processing outside it. Choose `kite.TCP` or `kite.Reconnect` explicitly on both sides as appropriate. The SDK links the shared state engine and ICE adapter. Importing it does not link the dashboard, WebRTC control, WireGuard or gVisor.

## Rust

Use a path dependency for local changes or pin the Git tag in your application manifest.

```toml
[dependencies]
kite-net = { git = "https://github.com/zamadshakil/kite-p2p", tag = "v0.3.0" }
tokio = { version = "1", features = ["macros", "rt-multi-thread"] }
anyhow = "1"
```

Run the [publisher example](../native/examples/publish.rs) from the checkout against a listening reader.

```sh
cargo run --locked --manifest-path native/Cargo.toml --example publish -- BOB_PIN 127.0.0.1:9443
```

Load `Credentials` and use `Listener::bind(id, addr, Transport::Quic).await?` for a receiver. Call `accept().await?` and loop on `receive().await?` until it returns `None`. Inspect `snapshot()` after each change. The [native CLI](../native/src/main.rs) shows both sides. One task owns a session. Drop it on cancellation or any protocol error. The Rust endpoint loads keys as PKCS#8 PEM.

## Authorized discovery

Both executables accept these commands. For a mixed session use `kite-native` on either side. Rust selects one local IPv4 for host ICE. Its TURN socket follows the operating system route to the named server. Use a private directory accessible only to the two participants.

The application supplies a private signaling channel. The signed offer and answer discover the ephemeral port for one approved IP. They contain temporary ICE credentials. Keep them confidential. No scan or public directory is involved.

For the file adapter, use two terminals with the same private scratch directory and a new signal prefix per attempt. The endpoints create and remove their own signal files. A crash can leave expired files. A preexisting file is never overwritten by the example.

```powershell
# Reader
.\kite.exe answer -id bob -peer alice.crt -pin $alice -signal trial1 -local 127.0.0.1 -allow 127.0.0.1

# Writer
.\kite.exe offer -id alice -peer bob.crt -pin $bob -signal trial1 -local 127.0.0.1 -allow 127.0.0.1
```

For a private LAN set `-local` to the selected local IPv4 address and `-allow` to the verified peer IPv4 address. For an existing operator-approved UDP relay set `-turn` to its numeric IPv4 and port and `-allow` to the expected remote relay allocation IP. Both sides need operator-issued `KITE_TURN_USER` and `KITE_TURN_PASSWORD` environment variables. Never commit these values. Each side must share the same route type. No TURN credentials are part of the signal. A relay service and a confidential signaling channel must already be available.

To replace files, have the writer call `pending, offer, err := peer.Offer(ctx, route)`, defer `pending.Close()` and transfer the bytes privately. The reader calls `peer.Answer(ctx, route, offer, sendAnswer)`. Its callback transmits the answer before accepting the connection. The writer calls `pending.Dial(ctx, answer)` concurrently. Both calls must progress. The result is the normal reader or writer. See [the end-to-end tests](../discovery_test.go) and [extension rules](extensions.md).

## Validation and reconnects

* **Go** uses `r.ReceiveValidated(ctx, func(s kite.Snapshot) error { ... })`. A callback error rejects the candidate before installation. Test local rejection with `errors.Is(err, kite.ErrRejected)`. If the callback returns nil but the receive context is already canceled, the candidate is not installed or acknowledged, and the reader reports cancellation rather than rejection. Use `w.PublishPreview(bytes)` for a replaceable, one-slot QUIC queue. `Preview` waits for a receipt. Keep the listener open until QUIC readers finish because they share its socket.
* **Rust** uses `sub.receive_validated(|s| { ... Ok(()) }).await?`. The closure sees the proposed snapshot. The plain receive methods in both languages accept all well-formed values. Use `writer.try_preview(bytes)?` to submit a replaceable QUIC datagram without waiting for confirmation. The return value is an optional revision. For one-slot coalescing call `let mut live = writer.into_live()?;` then `live.publish_preview(bytes)?;` and `live.commit(bytes).await?;`. The queue discards unsent previews before a commit. For a shorter commit budget use `commit_with_timeout`.
* **Recovery** starts with `errors.Is(err, kite.ErrUnknownOutcome)` in Go or `err.downcast_ref::<kite_net::UnknownOutcome>()` in Rust. A dispatched commit that loses its receipt may have succeeded. Close and reconcile the full object out of band. Cancellation after dispatch is equally uncertain. Never retry a side effect based on a missing receipt.
* **Tickets** require both endpoints to choose the separate reconnect mode. Keep the same peer credentials and listener across dials. Rust CLI `-resume` runs two sessions with a single credential pair. Separate the two input groups with `/quit`. In Go, call `Resumed()` to measure actual reuse. A cache miss requires full authentication.
* **Rust discovery** starts with `let (mut pending, offer) = id.offer(route).await?;`. Transfer the bytes privately. The reader calls `id.answer(route, &offer, send_answer).await?`. Concurrently the writer calls `pending.dial(&reply).await?`. See the [CLI implementation](../native/src/main.rs).

## Failure handling

Limit each complete value to 1–900 bytes. A preview timeout permits a newer value. A commit timeout leaves the result unknown. Close, reconcile from application state and use a new session. A receipt gives no disk durability or exactly-once side effects. Never send a payment, command or partial edit through this interface. Recreate both peer configurations on identity rotation.
