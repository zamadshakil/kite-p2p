// The recorded arrays contain timing and counters only. No peer addresses.
(() => {
  const data = KITE_RESULTS;
  let page = "setup",
    live = null,
    csv = [];
  const med = (a) => {
    const s = a.slice().sort((x, y) => x - y),
      n = s.length;
    return n ? (s[(n - 1) >> 1] + s[n >> 1]) / 2 : null;
  };
  const fmt = (x) => (x === null ? "—" : x.toFixed(x < 1 ? 3 : 2));
  const title = (label, value, sub, note, heading, method) => {
    for (let [id, v] of Object.entries({
      studyLabel: label,
      studyValue: value,
      studySub: sub,
      studyNote: note,
      studyTitle: heading,
      studyMethod: method,
    }))
      $(id).textContent = v;
  };
  const options = (el, items, selected) => {
    el.replaceChildren(...items.map(([k, v]) => new Option(v, k)));
    if (items.some(([k]) => k === selected)) el.value = selected;
  };
  function chartRows(rows, last, log = false) {
    const values = rows.flatMap((x) => x.samples);
    const max = Math.max(1, ...values);
    let step = Math.pow(10, Math.floor(Math.log10(max / 4)));
    step = [1, 2, 2.5, 5, 10].map((x) => x * step).find((x) => x * 4 >= max) ?? max / 4;
    const lo = log ? Math.floor(Math.log10(Math.max(0.000001, Math.min(...values)))) : 0;
    const hi = log ? Math.ceil(Math.log10(max)) : 4 * step;
    const pos = (x) =>
      Math.max(0, Math.min(100, (100 * ((log ? Math.log10(x) : x) - lo)) / (hi - lo)));
    const ticks = log
      ? Array.from({ length: hi - lo + 1 }, (_, i) => 10 ** (i + lo))
      : [0, step, step * 2, step * 3, step * 4];
    const axis = ticks
      .map((t) => `<span style="left:${pos(t)}%">${Number(t.toPrecision(4))}</span>`)
      .join("");
    let out = `<div class="benchline axes"><span>Path</span><div class="benchplot">${axis}</div><span>Median</span><span>${last}</span></div>`;
    rows.forEach(({ name, samples, caption, end }, i) => {
      const midpoint = med(samples);
      const grid = ticks.map((t) => `<i class="division" style="left:${pos(t)}%"></i>`).join("");
      const offsets = [0, 1, -1, 2, -2, 3, -3];
      const dots = samples
        .map(
          (v, j) =>
            `<i class="sample" title="${fmt(v)} ms" style="left:${pos(v)}%;top:calc(50% + ${offsets[j % 7] * 5}px)"></i>`,
        )
        .join("");
      const mark =
        midpoint === null
          ? "<em>No arrival</em>"
          : `<i class="mid" style="left:${pos(midpoint)}%"></i>`;
      out += `<div class="benchline tone${i % 2}"><div><b>${name}</b><small>${caption}</small></div>
    <div class="benchplot" aria-hidden="true">${grid}${dots}${mark}</div>
    <b>${fmt(midpoint)}${midpoint === null ? "" : " ms"}</b><span>${end}</span></div>`;
    });
    $("samples").innerHTML = out;
  }
  const sources = {
    windows: "Windows · recorded",
    linux: "Linux · recorded",
    local: "This computer · live",
  };
  function render() {
    const archive = page === "archive",
      setup = page === "setup",
      peers = page === "peers";
    $("archive").hidden = !archive;
    $("evidence").hidden = archive;
    if (archive) return;
    $("machineLabel").hidden = peers;
    $("bytesLabel").hidden = !peers;
    $("lagLabel").hidden = $("gapLabel").hidden = page !== "recovery";
    $("runSetup").hidden = !setup || Boolean(recorded);
    const host = $("machine").value,
      group = data.studies[host];
    $("studyNotice").textContent = "";
    if (setup) {
      const batch = host === "local" ? live : group.setup;
      const m = (k) => med(batch[k].map((x) => x[0] / 1e6)),
        b = (k) => med(batch[k].map((x) => x[1]));
      const change = 100 * (1 - b("resume") / b("full"));
      $("studyNotice").textContent =
        `${batch.full.length} pairs · ${host === "local" ? "Measured just now on loopback" : "Recorded on loopback"}`;
      title(
        "UDP payload through first receipt",
        Math.abs(change).toFixed(1) + "% " + (change >= 0 ? "less" : "more"),
        "on a resumed connection",
        `The first confirmed 64-byte snapshot took ${fmt(m("full"))} ms with full authentication and ${fmt(m("resume"))} ms on reconnect. Both paths used fresh X25519MLKEM768 key agreement.`,
        "First receipt · ms",
        "Each pair starts one fresh connection and one reconnect. A separate setup primes the reconnect ticket. Its cost is excluded. Bytes include QUIC traffic in both directions through the first receipt. Early data is disabled.",
      );
      csv = [["profile", "pair", "first_receipt_ns", "udp_payload_bytes"]];
      chartRows(
        ["full", "resume"].map((k, i) => {
          batch[k].forEach((x, n) => csv.push([k, n + 1, ...x]));
          return {
            name: i ? "Resumed" : "Full handshake",
            caption: i ? "Single-use ticket" : "Mutual ML-DSA-44",
            samples: batch[k].map((x) => x[0] / 1e6),
            end: b(k).toLocaleString("en-US") + " B",
          };
        }),
        "Median bytes",
      );
    } else if (peers) {
      const bytes = $("payload").value;
      const hostnames = {
        windows: "Windows · Go",
        native: "Windows · Rust",
        linux: "Linux runner",
        guests: "Two Linux guests",
      };
      const systems = Object.keys(hostnames);
      const total = systems.flatMap((h) =>
        ["quic", "tcp"].flatMap((t) => data.peers[h][t + bytes]),
      ).length;
      title(
        "Measured receipts",
        String(total),
        "with " + bytes + "-byte snapshots",
        "Two QEMU guests used separate Linux kernels and one private virtual link. The other tests ran two processes on one host. These timings include local scheduling and virtualization.",
        "Warm round trip · ms",
        "Logarithmic time axis. Each row contains 32 samples. P95 is the nearest-rank 95th percentile. The writer used Go throughout. Windows labels identify the reader. Both Linux tests used Go on each side.",
      );
      csv = [["host", "transport", "payload_bytes", "sample", "receipt_ns"]];
      chartRows(
        systems.flatMap((h) =>
          ["quic", "tcp"].map((t) => {
            const ns = data.peers[h][t + bytes];
            ns.forEach((v, i) => csv.push([h, t, bytes, i + 1, v]));
            const vals = ns.map((v) => v / 1e6);
            return {
              name: hostnames[h],
              caption: t === "quic" ? "Kite / QUIC" : "Kite / TLS over TCP",
              samples: vals,
              end: fmt(vals.slice().sort((x, y) => x - y)[Math.ceil(0.95 * ns.length) - 1]) + " ms",
            };
          }),
        ),
        "P95",
        true,
      );
    } else {
      const lag = $("studyLag").value;
      const scenarios = group.recovery[lag];
      options(
        $("studyGap"),
        Object.keys(scenarios).map((k) => [k, k + " ms"]),
        $("studyGap").value || "24",
      );
      const gap = $("studyGap").value,
        block = scenarios[gap];
      const names = ["Kite", "Kite 0.1", "QUIC stream", "QUIC matched", "WG matched"];
      const samples = (k) => block[k].filter((x) => x[0] >= 0).map((x) => x[0] / 1000);
      const a = med(samples("Kite")),
        b = med(samples("Kite 0.1"));
      const delta = a === null || b === null ? null : a - b;
      const copies = (k) => block[k].reduce((s, x) => s + x[1], 0);
      title(
        "Median final position",
        delta === null ? "—" : fmt(Math.abs(delta)) + " ms",
        delta === null
          ? "No paired medians"
          : delta === 0
            ? "Same median as 0.1"
            : (delta < 0 ? "earlier" : "later") + " than the 0.1 timer",
        `Kite sent ${copies("Kite")} extra copies across eight trials. The previous timer sent ${copies("Kite 0.1")}. Each path faced two ${gap} ms cuts with ${lag} ms added each way.`,
        "Time to apply · ms",
        "Each path ran eight times. Missing receipts and application are different events. Counts show the final position applied within 450 ms. Medians use only observed arrivals. Matched datagrams use the new timer and the same three-copy limit.",
      );
      csv = [["mode", "pair", "delay_ms", "cut_ms", "applied_us", "copies"]];
      chartRows(
        names.map((k, i) => {
          block[k].forEach((x, n) => csv.push([k, n + 1, lag, gap, ...x]));
          return {
            name: i === 0 ? "Kite 0.2" : k,
            caption: copies(k) + " extra sends",
            samples: samples(k),
            end: samples(k).length + " / 8",
          };
        }),
        "Applied",
      );
    }
  }
  function syncSources(preferred) {
    const items = Object.keys(data.studies).map((k) => [k, sources[k]]);
    if (page === "setup" && live) items.push(["local", sources.local]);
    options($("machine"), items, preferred);
  }
  for (const btn of document.querySelectorAll("[data-study]")) {
    btn.onclick = () => {
      page = btn.dataset.study;
      document
        .querySelectorAll("[data-study]")
        .forEach((b) => b.setAttribute("aria-pressed", b === btn));
      syncSources($("machine").value);
      render();
    };
  }
  for (const id of ["machine", "studyLag", "studyGap", "payload"]) $(id).onchange = render;
  $("saveSamples").onclick = () => {
    const a = document.createElement("a");
    a.href = URL.createObjectURL(
      new Blob([csv.map((x) => x.join(",")).join("\n") + "\n"], { type: "text/csv" }),
    );
    a.download = "kite-" + page + "-" + Date.now() + ".csv";
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  };
  $("runSetup").onclick = async () => {
    const button = $("runSetup");
    button.disabled = true;
    $("studyNotice").textContent = "Testing six local pairs…";
    try {
      const res = await fetch(location.pathname, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ Setup: true }),
      });
      if (!res.ok) throw Error(await res.text());
      const raw = await res.json(),
        batch = { full: [], resume: [] };
      for (const [, profile, resumed, ns, bytes] of raw) {
        if ((profile === "kite-lab/2r") !== (resumed === "true"))
          throw Error("A ticket was not accepted. Run again.");
        batch[resumed === "true" ? "resume" : "full"].push([+ns, +bytes]);
      }
      if (batch.full.length !== 6 || batch.resume.length !== 6)
        throw Error("Incomplete test. Run again.");
      live = batch;
      if (page === "setup") {
        syncSources("local");
        render();
      }
    } catch (e) {
      if (page === "setup") $("studyNotice").textContent = e.message;
    } finally {
      button.disabled = false;
    }
  };
  syncSources("windows");
  render();
})();
