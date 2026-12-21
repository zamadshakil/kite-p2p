# Test another implementation

Copy [the driver](../lab/conformance.py) and [the vectors](vectors.json) into the same relative folders. Python 3.10 or later suffices. No dependency install, keys, network or running Kite process is needed.

```sh
python lab/conformance.py
python lab/conformance.py python lab/conformance.py --reference
python lab/conformance.py ./my-adapter
```

The first command checks the vector oracle. The second checks the subprocess adapter. The last runs a program you supply and trust. It reads one UTF-8 JSON value per line on stdin and prints one answer per line on stdout. Begin a new receiver for each request. Use decimal strings for revisions, including zero, to preserve uint64 precision. Use lowercase hex for bytes. Diagnostics go to stderr.

The driver allows 30 seconds for the batch. On a timeout, nonzero exit or malformed reply it reports what failed and includes an excerpt of adapter stderr when available. Reply numbers start at 1 and match request order.

| Request | Reply |
|---|---|
| `{"decode":"010000000000000001000141"}` | `["01","1","41"]` |
| `{"decode":"00"}` | `"error"` |
| `{"transport":"quic","frames":[["420000000000000001000141","datagram"],["020000000000000001000141","stream"]]}` | `[["1","1","c2"],["1","1","82"]]` |

For a trace, return one array per input frame containing the displayed revision, committed revision and receipt kind. Use `"-"` for silence and `"error"` for terminal rejection with unchanged frontiers. The other transport is `"tcp"`. The sample trace delivers the copy first. Exactly one application callback is allowed even though the reader answers on both lanes.

## What passing means

The driver checks bytes and deterministic transitions, including revisions above JavaScript's safe-integer limit and through `2^64 - 1`. If you consume the raw vector file outside the driver, use an exact-integer JSON parser for its expected frontiers. The driver cannot establish callback behavior, TLS identity, security, correct timeouts or delivery over a network. Run the [Go tests](../vectors_test.go), [native tests](../native/src/tests.rs) and [mixed-process tests](../native_test.go) for those additional implementation checks. An independent codebase should implement the protocol from [revision 2](spec.md) without reusing the oracle as its decoder.
