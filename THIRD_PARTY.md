# Third-party material

The MIT license covers original Kite source and documentation. Dependency terms remain in force. Exact Go versions and checksums appear in [go.mod](go.mod), [go.sum](go.sum) and the [build record](results/build.txt).

- Go standard library and Go subrepositories are distributed under their respective BSD-style licenses. See [Go license](https://go.dev/LICENSE).
- [quic-go](https://github.com/quic-go/quic-go), [wireguard-go](https://git.zx2c4.com/wireguard-go/), [wazero](https://github.com/tetratelabs/wazero), [gVisor](https://github.com/google/gvisor), [Wintun Go bindings](https://git.zx2c4.com/wintun-go/) and [btree](https://github.com/google/btree) retain their own licenses. WireGuard userspace code carries copyright notices from WireGuard LLC and its contributors.
- The checked-in Wasm is built from [the Rust crate](src/lib.rs) using Rust 1.98.0. See [Rust licensing and notices](https://github.com/rust-lang/rust/blob/master/COPYRIGHT). The Windows archive includes Rust library notices and the build dependency licenses.
- Manrope Latin variable font, copyright 2018 The Manrope Project Authors. Unmodified [Google Fonts file](https://fonts.gstatic.com/s/manrope/v23/xn7gYHE41ni1AdIRggexSg.woff2) under the [SIL Open Font License](lab/fonts/OFL.txt). The font is embedded for offline viewing.
- The reading list links to third-party sources. The bibliography does not distribute the papers. All reported experiments were performed using the software and fixtures described here.
