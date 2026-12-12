const $ = (id) => document.getElementById(id);
function put(id, value) {
  if (!value) return;
  const [x, y] = value.split(",");
  $(id).style.left = x / 10 + "%";
  $(id).style.top = y / 10 + "%";
}
let busy = false,
  queued = [],
  drag = false,
  idx = 0;
function move(X, Y, Final = false, Reset = false) {
  const v = X + "," + Y;
  put("src", v);
  $("sendxy").textContent = v;
  let m = { X, Y, Final, Reset, Gap: Final && !Reset && $("gap").checked };
  if (m.Gap) $("gap").checked = false;
  if (!Final && queued.length && !queued.at(-1).Final) queued.pop();
  queued.push(m);
  pump();
}
async function pump() {
  if (busy || !queued.length) return;
  busy = true;
  let m = queued.shift();
  try {
    const r = await fetch(location.pathname, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(m),
    });
    if (!r.ok) throw Error(await r.text());
    const s = await r.json(),
      v = s.State;
    put("shown", v.Value);
    put("saved", v.Saved);
    $("saved").hidden = !v.Saved;
    $("recvxy").textContent = v.Value || "–";
    $("v").textContent = v.Shown;
    $("c").textContent = v.Confirmed;
    $("drop").textContent = s.Drops;
    $("ms").textContent = s.Ack ? (s.ElapsedUS / 1000).toFixed(2) + " ms" : "–";
    $("profile").textContent = s.Profile;
    $("status").textContent =
      (s.Ack ? (m.Final ? "Commit confirmed in memory" : "Preview received") : "Receipt missing") +
      " · revision " +
      s.Sequence +
      (m.Gap ? " · interruption applied" : "") +
      (s.Mirrored ? " · recovery sent" : "");
  } catch (e) {
    $("status").textContent = e.message;
    queued = [];
  } finally {
    busy = false;
    pump();
  }
}
function mouse(e, final) {
  const b = $("left").getBoundingClientRect(),
    clamp = (n) => Math.round(Math.max(0, Math.min(1, n)) * 1000);
  move(clamp((e.clientX - b.left) / b.width), clamp((e.clientY - b.top) / b.height), final);
}
$("left").onpointerdown = (e) => {
  drag = true;
  $("left").setPointerCapture(e.pointerId);
  mouse(e, false);
};
$("left").onpointermove = (e) => {
  if (drag) mouse(e, false);
};
$("left").onpointerup = (e) => {
  if (drag) mouse(e, true);
  drag = false;
};
$("left").onpointercancel = () => (drag = false);
$("reset").onclick = () => {
  queued = [];
  $("gap").checked = false;
  move(500, 500, true, true);
};
$("try").onclick = () => {
  const [x, y] = [
    [720, 260],
    [225, 400],
    [650, 780],
    [480, 200],
  ][idx++ % 4];
  move(x, y, true);
};

const archive = KITE_ARCHIVE;
const recorded = globalThis.kiteReplayData;
const label = [
  "Kite",
  "QUIC stream",
  "QUIC datagram",
  "WireGuard UDP",
  "QUIC · fixed retry",
  "WireGuard · fixed retry",
  "Kite base",
  "QUIC · matched",
  "WireGuard · matched",
];
const colors = ["#2b48d8", "#c04921"];
const median = (xs) => {
  const a = xs.filter((x) => x >= 0).sort((a, b) => a - b),
    n = a.length;
  return n ? (a[Math.floor(n / 2)] + a[Math.floor((n - 1) / 2)]) / 2000 : null;
};
let rounds = [],
  started = false,
  finished = false,
  anim = 0,
  total = 160;
const pretty = (x) => (x == null ? "—" : x.toFixed(1));
const display = (x) => (x == null ? "—" : pretty(x) + " ms");
const averageRows = () =>
  label.map((name, i) => {
    const r = rounds.map((t) => t.Rows[i]);
    return {
      name,
      first: median(r.map((a) => a.FirstUS)),
      last: median(r.map((a) => a.SavedUS)),
      hits: r.map((a) => a.SavedUS >= 0),
      aged: r.reduce((s, v) => s + v.Aged, 0),
      extra: r.reduce((s, v) => s + v.Extra, 0),
    };
  });
$("opp").innerHTML = label
  .slice(1)
  .map((v, i) => `<option value="${i + 1}">${v}</option>`)
  .join("");
function table(id, heads, rows) {
  $(id).innerHTML =
    `<table><thead><tr>${heads.map((h) => '<th scope="col">' + h + "</th>").join("")}</tr></thead><tbody>${rows
      .map(
        (r) =>
          '<tr class="' +
          r[0] +
          '">' +
          r
            .slice(1)
            .map((x) => "<td>" + x + "</td>")
            .join("") +
          "</tr>",
      )
      .join("")}</tbody></table>`;
}
function results() {
  const rows = averageRows(),
    n = rounds.length,
    b = +$("opp").value,
    r = rows[b],
    k = rows[0],
    field = finished ? "last" : "first",
    a = k[field],
    z = r[field];
  if (!n) return;
  const title = finished ? "final position" : "fresh move";
  $("pairscore").innerHTML = [k, r]
    .map(
      (o, i) =>
        `<div><span><i class="mark ${i ? "other" : ""}"></i>${o.name}</span><b>${display(o[field])}</b></div>`,
    )
    .join("");
  let big, explanation;
  if (a == null || z == null) {
    big = a == null && z == null ? "No arrival" : pretty(a ?? z) + "<small> ms</small>";
    explanation =
      a == null && z == null
        ? "Neither receiver saw a " + title + "."
        : (a == null ? "Only " + r.name : "Only Kite") + " observed a " + title + ".";
  } else {
    const delta = z - a;
    big = `${Math.abs(delta) < 0.05 ? "≈ 0" : pretty(Math.abs(delta))}<small> ms</small>`;
    explanation =
      Math.abs(delta) < 0.05
        ? "The median times were within 0.1 ms."
        : `${delta >= 0 ? "earlier" : "later"} for Kite’s ${finished ? "final position" : "first fresh move"} across ${n} ${n === 1 ? "round" : "rounds"}.`;
  }
  $("lead").innerHTML = big;
  $("why").textContent = explanation;
  $("caption").textContent =
    `${rounds[0].GapMS} ms cut, ${rounds[0].LagMS} ms each way. Medians of arrivals over ${n} ${n === 1 ? "round" : "rounds"}. Select a path to compare.`;
  table(
    "tracks",
    ["Path", "Fresh move", "Final time", "Saved", "Aged moves", "Extra sends"],
    [0, b, ...[1, 2, 3, 4, 5, 6, 7, 8].filter((i) => i !== b)].map((i) => {
      const v = rows[i];
      return [
        i === 0 ? "hl" : i === b ? "sel" : "",
        i === 0
          ? "Kite"
          : `<button data-target="${i}" aria-label="Compare ${v.name} with Kite">${v.name}</button>`,
        display(v.first),
        display(v.last),
        `${v.hits.filter(Boolean).length} / ${n}<span class="dots" aria-hidden="true">${v.hits.map((x) => '<i class="' + (x ? "hit" : "") + '"></i>').join("")}</span>`,
        v.aged,
        v.extra,
      ];
    }),
  );
}
function chart() {
  const round = rounds[+$("round").value],
    plot = $("plot");
  if (!round || !plot.clientWidth) return;
  const curves = [round.Rows[0], round.Rows[+$("opp").value]],
    w = plot.clientWidth,
    h = plot.clientHeight,
    l = w < 480 ? 28 : 39,
    b = h - 29,
    t = 31,
    limit = w - 18,
    span = limit - l;
  const x = (ms) => l + (span * ms) / total,
    y = (rev) => b - ((rev - 1) / 18) * (b - t);
  const now = +$("time").value;
  const line = (x, y, X, Y, c, style = "") =>
    `<line x1="${x}" y1="${y}" x2="${X}" y2="${Y}" stroke="${c}" ${style}/>`;
  const note = (x, y, s, a = "start", style = "") =>
    `<text x="${x}" y="${y}" text-anchor="${a}" style="${style}">${s}</text>`;
  let svg = `<svg viewBox="0 0 ${w} ${h}" xmlns="http://www.w3.org/2000/svg"><defs><pattern id="shade" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(36)"><rect width="7" height="7" fill="#f1f3f7"/><line y2="7" stroke="#c9d0dc" stroke-width="2"/></pattern><clipPath id="clip"><rect x="${l - 2}" y="0" width="${x(now) - l + 3}" height="${h}"/></clipPath></defs>`;
  if (round.GapMS)
    svg += `<rect x="${l}" y="${t - 6}" width="${x(round.GapMS) - l}" height="${b - t + 6}" fill="url(#shade)"/>`;
  svg += note(
    l,
    13,
    (finished ? "Final position" : "Move number") +
      (round.GapMS ? "   /   Shaded area = link cut" : ""),
  );
  for (let i = 0; i <= 4; i++) {
    const xx = x((i * total) / 4);
    svg +=
      line(xx, t - 6, xx, b, "#e4e7ec") +
      note(
        xx,
        h - 6,
        (i * total) / 4 + (i === 4 ? " ms" : ""),
        i === 4 ? "end" : i === 0 ? "start" : "middle",
      );
  }
  if (!finished) {
    for (let r of [1, 7, 13, 19])
      svg += line(l, y(r), limit, y(r), "#dce2eb") + note(l - 9, y(r) + 4, r - 1, "end");
  }
  const points = [];
  for (let i of [0, 1]) {
    const row = curves[i],
      marks = row.Points || [],
      color = colors[i];
    if (finished) {
      const yy = t + (b - t) * (i ? 0.74 : 0.32),
        ms = row.SavedUS / 1000;
      svg += note(
        l + 1,
        yy - 19,
        i ? label[+$("opp").value] : "Kite",
        "start",
        "fill:" + color + ";font-weight:800",
      );
      svg += line(l, yy, limit, yy, "#ebeff4", 'stroke-width="9"');
      const px = x(Math.min(now, ms < 0 ? 450 : ms));
      svg += line(
        l,
        yy,
        px,
        yy,
        color,
        ms < 0 ? 'stroke-dasharray="4 6" stroke-width="2"' : 'stroke-width="9"',
      );
      if (now >= ms && ms >= 0)
        svg += note(
          px,
          yy + 24,
          pretty(ms) + " ms",
          px > limit - 43 ? "end" : px < l + 42 ? "start" : "middle",
          "fill:" + color,
        );
      else if (ms < 0 && now >= 450)
        svg += note(limit, yy + 24, "Missing at 450 ms", "end", "fill:" + color);
      if (ms >= 0) points.push([px, yy, i]);
      continue;
    }
    let d = `M${l} ${b}`,
      v = 1;
    for (let m of marks) {
      if (m.SeenUS > total * 1000) continue;
      d += " H" + x(m.SeenUS / 1000) + " V" + y(m.Revision);
      if (m.SeenUS <= now * 1000) v = m.Revision;
    }
    d += " H" + limit;
    svg += `<path d="${d}" fill="none" stroke="${color}" stroke-width="${i ? 2.4 : 3.6}" stroke-linejoin="round" ${i ? 'stroke-dasharray="7 3"' : ""} clip-path="url(#clip)"/>`;
    points.push([x(now), y(v), i]);
  }
  if (now < total) svg += line(x(now), t - 8, x(now), b + 6, "#8190a3", 'stroke-dasharray="4 3"');
  for (let [xx, yy, i] of points)
    svg += i
      ? `<rect x="${xx - 5}" y="${yy - 5}" width="10" height="10" fill="${colors[i]}" stroke="white" stroke-width="1.6"/>`
      : `<circle cx="${xx}" cy="${yy}" r="5.5" fill="${colors[i]}" stroke="white" stroke-width="1.6"/>`;
  plot.innerHTML = svg + "</svg>";
  $("cursor").textContent = pretty(now) + " ms";
}
function stop() {
  cancelAnimationFrame(anim);
  anim = 0;
  $("play").innerHTML =
    '<svg width="14" height="15" viewBox="0 0 14 15"><path fill="currentColor" d="M2 1 13 7.5 2 14Z"/></svg>';
  $("play").setAttribute("aria-label", "Replay measured trace");
}
function replay() {
  if (anim) {
    stop();
    return;
  }
  if (!rounds.length) return;
  const s = performance.now();
  $("play").innerHTML =
    '<svg width="14" height="15"><path stroke="currentColor" stroke-width="4" d="M4 1v13M11 1v13"/></svg>';
  $("play").setAttribute("aria-label", "Pause");
  const start = +$("time").value >= total ? 0 : +$("time").value;
  function frame(t) {
    const n = Math.min(total, start + (total * (t - s)) / 3400);
    $("time").value = n;
    chart();
    if (n < total) anim = requestAnimationFrame(frame);
    else stop();
  }
  anim = requestAnimationFrame(frame);
}
function paint() {
  stop();
  const row = rounds[+$("round").value];
  const sel = +$("opp").value;
  total = finished
    ? Math.max(160, ...[0, sel].map((i) => Math.ceil((row?.Rows[i].SavedUS || 0) / 40000) * 40))
    : 160;
  if (finished && [0, sel].some((i) => row?.Rows[i].SavedUS < 0)) total = 450;
  $("time").max = total;
  $("time").value = total;
  $("moveTab").setAttribute("aria-pressed", !finished);
  $("finalTab").setAttribute("aria-pressed", finished);
  results();
  chart();
}
$("time").oninput = () => {
  stop();
  chart();
};
$("play").onclick = replay;
$("moveTab").onclick = () => {
  finished = false;
  paint();
};
$("finalTab").onclick = () => {
  finished = true;
  paint();
};
$("round").onchange = $("opp").onchange = paint;
$("tracks").onclick = (e) => {
  const btn = e.target.closest("button");
  if (!btn) return;
  $("opp").value = btn.dataset.target;
  paint();
  $("opp").focus();
  window.scrollTo(0, 0);
};
window.addEventListener("resize", chart);

async function compare() {
  if (recorded) {
    rounds = recorded[+$("off").value];
    $("lag").value = rounds[0].LagMS;
    $("lag").disabled = true;
    $("progress").textContent = "Recorded rounds";
    $("round").innerHTML =
      '<option value="0">1</option><option value="1">2</option><option selected value="2">3</option>';
    $("export").disabled = $("play").disabled = false;
    finished = rounds[0].GapMS === 110;
    paint();
    return;
  }
  const ids = ["racebtn", "off", "lag", "export", "play", "round", "time"];
  ids.forEach((id) => ($(id).disabled = true));
  stop();
  $("racebtn").lastElementChild.textContent = "Running…";
  $("progress").textContent = "Round 1 of 3";
  rounds = [];
  $("plot").innerHTML = "";
  $("tracks").innerHTML = "";
  $("pairscore").textContent = "";
  $("caption").textContent = "Each path sends 18 moves followed by a final position.";
  $("lead").textContent = "Measuring…";
  $("why").textContent = "Starting nine local pairs.";
  try {
    const res = await fetch(location.pathname, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ Compare: true, LagMS: +$("lag").value, GapMS: +$("off").value }),
    });
    if (!res.ok) throw Error(await res.text());
    const reader = res.body.pipeThrough(new TextDecoderStream()).getReader();
    let buf = "";
    while (true) {
      let { value, done } = await reader.read();
      if (done) break;
      buf += value;
      const lines = buf.split("\n");
      buf = lines.pop();
      for (let line of lines) {
        const r = JSON.parse(line);
        if (r.Error) throw Error(r.Error);
        rounds.push(r);
        $("progress").textContent =
          r.Round === 3 ? "3 rounds complete" : "Round " + (r.Round + 1) + " of 3";
        $("round").innerHTML = rounds
          .map((v, i) => `<option value="${i}">${i + 1}</option>`)
          .join("");
        $("round").value = rounds.length - 1;
        paint();
      }
    }
    if (rounds.length !== 3) throw Error("A round is missing.");
  } catch (e) {
    $("progress").textContent = "Stopped";
    $("caption").textContent = e.message + " Run again when ready.";
    if (!rounds.length) {
      $("lead").textContent = "Stopped";
      $("why").textContent = "Check whether another tab is running a trial.";
    }
  } finally {
    ids.forEach((id) => ($(id).disabled = false));
    $("racebtn").lastElementChild.textContent = "Run again";
    for (let id of ["play", "export", "time", "round"]) $(id).disabled = !rounds.length;
  }
}
$("racebtn").onclick = compare;
$("export").onclick = () => {
  let a = document.createElement("a");
  a.href = URL.createObjectURL(
    new Blob([JSON.stringify(rounds, null, 2)], { type: "application/json" }),
  );
  a.download = "kite-" + Date.now() + ".json";
  a.click();
  setTimeout(() => URL.revokeObjectURL(a.href), 1000);
};
for (let id of ["lag", "off"])
  $(id).onchange = () => {
    $("progress").textContent = "Showing last run";
    $("racebtn").lastElementChild.textContent = "Run test";
  };
function tables() {
  table(
    "speed",
    ["Path", "Cold · ms", "Warm · µs", "Warm p95 · µs", "Cold UDP bytes"],
    archive.latency
      .filter((x) => x.size == $("size").value)
      .map((x) => [
        x.path.startsWith("Kite") ? "hl" : "",
        x.path,
        x.cold_ms.toFixed(2),
        pretty(x.warm_us),
        pretty(x.p95_us),
        x.bytes?.toLocaleString("en-US") ?? "—",
      ]),
  );
  table(
    "loss",
    ["Path", "Fresh · ms", "Final · ms", "Saved", "Aged moves"],
    archive.loss
      .filter((x) => x.lag == $("delay").value)
      .map((x) => [
        x.path === "Kite" ? "hl" : "",
        x.path,
        pretty(x.fresh_ms),
        pretty(x.release_ms),
        x.success + " / 12",
        x.aged,
      ]),
  );
}
$("size").onchange = $("delay").onchange = tables;
const tabs = [...document.querySelectorAll("nav button")];
for (let b of tabs)
  b.onclick = () => {
    stop();
    for (let btn of tabs) {
      btn.setAttribute("aria-pressed", btn === b);
      $(btn.dataset.page).hidden = btn !== b;
    }
    if (b.dataset.page === "peer" && !started) {
      move(500, 500, true, true);
      started = true;
    }
    chart();
  };
if (recorded) {
  $("racebtn").hidden = true;
  document.querySelector("[data-page=peer]").hidden = true;
  $("off").onchange = compare;
}
tables();
compare();
