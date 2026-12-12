# Evidence index

## 0.3 control studies

[Method and interpretation](../docs/controls.md) · [Summaries](v03/summary.csv) · [Paired estimates](v03/paired.csv) · [Held-out timer rows](v03/held-out.csv) · [Recompute](../lab/controls.py)

Hosted Linux is primary. Windows is secondary. Only the [HTTPS timings](v03/wifi-https.csv) traverse a physical wireless path. All 0.3 protocol trials use controlled local endpoints.

- [Version 0.2](v02) contains Windows and hosted Linux observations, the receiver comparison, QEMU results and the dashboard input. [Study method and provenance](../docs/evaluation.md) explains the columns, versions and caveats. The entries below belong to 0.1.

- [baseline](baseline) contains 168 cold starts, 13,440 warm exchanges and 216 two-cut trials. [duration](duration) contains 648 additional trials. Analyze with [analyze.py](../lab/analyze.py) and [sweep.py](../lab/sweep.py).
- [Live samples](live-24ms.json) are exports of three concurrent rounds. Filenames identify the chosen cut. Each row records actual arrival times, copies, estimated timer and the negotiated profile. These traces are not pooled into the batch results.
- [Build information](build.txt), [Go test log](tests.txt), [ten shuffled runs](repeat.txt), [Rust test log](rust-tests.txt), [independent processes and UI](smoke.txt).
- CSV times use the unit in the header. Negative elapsed event fields indicate no observation. The final-state column represents the last confirmed revision at the measurement deadline. UDP byte counters stop at the first receipt. In the interruption tables, extra_send is a count of additional application copies and candidate_timer_us is the policy interval, even when a control does not use that timer. See [method and caveats](../docs/benchmarks.md).
