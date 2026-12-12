# Project decisions and release policy

Kite is an experimental, maintainer-led project. The repository owner is responsible for merging, publishing releases and responding to disclosure requests. Anyone may propose an improvement. An unresolved technical objection should be recorded with its supporting evidence and the reason for the decision. Use the [code of conduct](CODE_OF_CONDUCT.md) and [security policy](SECURITY.md).

## Compatibility

The software, SDK and frame protocol have separate versions. Pre-1.0 minor releases may change SDK APIs. Patch releases target compatible corrections. A breaking change to bytes, semantics, negotiation or trust requires a distinct application protocol identifier, a migration plan and new vectors. Optional policies must preserve base behavior. Only the latest tagged release is targeted for fixes. Older tags are historical research artifacts. There is no long-term support commitment.

## Review and distribution

* Document the expected result and add a regression test. For a wire change, include both receiver traces and negative cases.
* Keep release measurements tied to a specific commit. Preserve raw unsuccessful observations. Separate exploratory, later-condition and physical results.
* Run the [hosted checks](.github/workflows/check.yml). Inspect dependency warnings, platform tests, mixed-language exchanges, package contents and license notices before recommending a release.
* The [tag workflow](.github/workflows/release.yml) builds the Windows bundle, signs build provenance and verifies it against the tag before publishing. A provenance statement identifies the build. It cannot certify that the software is secure or provide a Windows Authenticode signature.
* If a release is faulty, document the affected version, publish a correction and link users to the replacement. Preserve old tag identities.

Report suspected security issues privately. A release, an implementation review and a standards decision are separate events. Kite has no IETF allocation or standards status.
