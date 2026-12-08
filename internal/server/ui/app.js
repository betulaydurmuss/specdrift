/* specdrift panel: routing, data and the pages of the paper. */
(function () {
  "use strict";

  const P = window.Press;
  const esc = P.esc;
  const $ = (s, r) => (r || document).querySelector(s);
  const pageEl = $("#page");

  const PAGES = {
    front: { render: frontPage },
    archive: { render: archivePage },
    index: { render: indexPage },
    op: { render: featurePage },
    wire: { render: wirePage },
    corrections: { render: correctionsPage },
  };

  const state = { meta: null, editions: [], route: null, seq: 0, wire: [], sent: {} };

  /* ---------- token and API ---------- */
  const params = new URLSearchParams(location.search);
  let token = "";
  try {
    if (params.get("token")) sessionStorage.setItem("specdrift-token", params.get("token"));
    token = sessionStorage.getItem("specdrift-token") || "";
  } catch (e) {
    token = params.get("token") || "";
  }
  const auth = () => (token ? { Authorization: "Bearer " + token } : {});

  async function api(path) {
    const res = await fetch(path, { headers: auth() });
    if (!res.ok) {
      let msg = res.status + " " + res.statusText;
      try { msg = (await res.json()).error || msg; } catch (e) { /* not JSON */ }
      throw new Error(msg);
    }
    return res.json();
  }

  /* ---------- helpers ---------- */
  const opLink = (edition, method, path) => `#/op/${edition}/${method}/${encodeURIComponent(path)}`;
  const LEVEL_WORD = { breaking: "Breaking", warning: "Caution", info: "Notice" };
  function edName(i) {
    const e = state.editions[i];
    return e ? (e.version || e.source || "#" + (i + 1)) : "#" + (i + 1);
  }
  function splitOp(op) {
    const i = op.indexOf(" ");
    return i < 0 ? ["", op] : [op.slice(0, i), op.slice(i + 1)];
  }
  function capital(s) { return s ? s[0].toUpperCase() + s.slice(1) : s; }
  function rowLinks(root) {
    root.querySelectorAll("tr[data-href]").forEach((tr) => {
      tr.tabIndex = 0;
      tr.addEventListener("click", () => { location.hash = tr.dataset.href; });
      tr.addEventListener("keydown", (e) => { if (e.key === "Enter") location.hash = tr.dataset.href; });
    });
  }

  /* ---------- masthead ---------- */
  async function masthead() {
    state.editions = await api("/api/editions");
    const last = state.editions[state.editions.length - 1];
    if (!last) return;
    $("#ear-left").innerHTML = `<small>This edition</small><b>${esc(last.version || "-")}</b><span>${P.plural(last.operations, "operation", "operations")}</span>`;
    $("#folio-vol").textContent = `Vol. ${P.roman(state.editions.length)} · No. ${state.editions.length}`;
    $("#folio-date").textContent = P.longDate(Date.now());
    $("#folio-api").textContent = last.title || last.source;
    document.title = (last.title || "specdrift") + " · The Specdrift Record";
    let br = 0, wa = 0;
    if (state.editions.length > 1) {
      try {
        const s = await api("/api/surface");
        const p = s[s.length - 1];
        br = p.breaking; wa = p.warnings;
      } catch (e) { /* the ear stays plain */ }
    }
    const ear = $("#ear-right");
    ear.classList.toggle("storm", br > 0);
    if (state.editions.length < 2) ear.innerHTML = `<small>Forecast</small><b>Calm</b><span>one edition on file</span>`;
    else if (br) ear.innerHTML = `<small>Forecast</small><b>Stormy</b><span>${P.plural(br, "breaking change", "breaking changes")}</span>`;
    else if (wa) ear.innerHTML = `<small>Forecast</small><b>Unsettled</b><span>${P.plural(wa, "warning", "warnings")}</span>`;
    else ear.innerHTML = `<small>Forecast</small><b>Fair</b><span>nothing breaks</span>`;
  }

  /* ---------- live updates ---------- */
  function connect() {
    const es = new EventSource("/api/stream" + (token ? "?token=" + encodeURIComponent(token) : ""));
    const press = $("#press");
    es.addEventListener("hello", () => { press.classList.add("on"); press.querySelector("em").textContent = "presses running"; });
    es.addEventListener("edition", async (e) => {
      const i = JSON.parse(e.data).index;
      await masthead();
      $("#extra-msg").textContent = `${state.editions[i] ? state.editions[i].source : "A description"} was revised and the paper reset.`;
      $("#extra").hidden = false;
    });
    es.addEventListener("wire", (e) => {
      const entry = JSON.parse(e.data);
      state.wire.unshift(entry);
      state.wire.length = Math.min(state.wire.length, 300);
      if (state.route && state.route.name === "wire") addTape(entry, true);
    });
    es.onerror = () => { press.classList.remove("on"); press.querySelector("em").textContent = "presses stopped"; };
    $("#extra-read").addEventListener("click", () => { $("#extra").hidden = true; render(); });
  }

  /* ---------- router ---------- */
  function parse() {
    const h = location.hash.replace(/^#\/?/, "");
    const parts = h.split("/");
    const name = PAGES[parts[0]] ? parts[0] : "front";
    return { name, args: parts.slice(1).map((p) => decodeURIComponent(p)) };
  }

  async function render() {
    const route = parse();
    state.route = route;
    const seq = ++state.seq;
    document.querySelectorAll(".sections a").forEach((a) => {
      a.classList.toggle("on", a.dataset.page === route.name || (route.name === "op" && a.dataset.page === "index"));
    });
    pageEl.innerHTML = `<p class="loading">Setting type</p>`;
    try {
      const out = await PAGES[route.name].render(route.args);
      if (seq !== state.seq) return;
      pageEl.innerHTML = out.html;
      rowLinks(pageEl);
      if (out.after) out.after();
      window.scrollTo(0, 0);
    } catch (e) {
      if (seq !== state.seq) return;
      const n = $("#tpl-error").content.cloneNode(true);
      n.querySelector(".stop-msg").textContent = e.message;
      pageEl.innerHTML = "";
      pageEl.appendChild(n);
    }
  }

  /* ---------- front page ---------- */
  async function frontPage(args) {
    let q = "";
    if (args.length === 2) q = `?from=${encodeURIComponent(args[0])}&to=${encodeURIComponent(args[1])}`;
    else if (args.length === 1 && args[0] !== "") q = `?to=${encodeURIComponent(args[0])}`;
    const [c, surface] = await Promise.all([api("/api/compare" + q), api("/api/surface")]);
    const r = c.report, f = c.front;
    const from = c.from, to = c.to;
    const byline = `<div class="byline"><span>From the specdrift desk</span><span>${esc(r.old.source)} &rarr; ${esc(r.new.source)}</span><span>Edition ${to + 1} of ${state.editions.length}</span></div>`;
    const head = `<div class="kicker${f.kicker === "Breaking" ? "" : " calm"}">${esc(f.kicker)}</div><h1 class="headline">${esc(f.headline)}</h1>` +
      (f.deck ? `<p class="deck">${P.code(f.deck)}</p>` : "") + byline;
    if (from === to) {
      return { html: head + `<div class="no-news"><p class="deck">Only one edition is on file. Pass two or more descriptions to <code>specdrift serve</code> and this page will report what changed between them.</p></div>` + sidebarOnly(surface, to, r) };
    }
    const main = f.stories.filter((s) => s.level !== "info");
    const brief = f.stories.filter((s) => s.level === "info");
    const stories = main.map((s) => story(s, from, to)).join("");
    const numbers = `<div class="numbers"><h4>By the numbers</h4><dl>
      <dt class="red">${r.changes.filter((x) => x.level === "breaking").length}</dt><dd>breaking changes</dd>
      <dt>${r.changes.filter((x) => x.level === "warning").length}</dt><dd>changes to read twice</dd>
      <dt>${r.changes.filter((x) => x.level === "info").length}</dt><dd>additions and notes</dd>
      <dt>${r.operations_changed}</dt><dd>of ${Math.max(r.old.operations, r.new.operations)} operations touched</dd>
    </dl></div>`;
    const briefs = brief.length ? `<div class="section-head">In brief<em>${brief.length}</em></div><div class="brief">${brief.map((s) => {
      const [m, p] = splitOp(s.operation);
      const link = s.operation ? `<a href="${opLink(to, m, p)}"><b>${esc(s.operation)}</b></a>` : "<b>The document</b>";
      return `<p>${link}. ${P.code(s.changes.map((x) => x.message).join("; "))}.</p>`;
    }).join("")}</div>` : "";
    const html = head + `<div class="front"><div class="main"><div class="columns">` +
      `<p class="lead">${P.code(f.lead)}</p>${stories || `<p class="muted">Nothing that needs a second look.</p>`}</div></div>` +
      `<aside class="side">${numbers}${plate(surface, to)}${briefs}</aside></div>`;
    return { html, after: wirePlate };
  }

  function sidebarOnly(surface, to) {
    return `<div class="front"><div class="main"></div><aside class="side">${plate(surface, to)}</aside></div>`;
  }

  function plate(surface, current) {
    return `<figure class="plate">${P.driftChart(surface, current)}<figcaption><b>The drift.</b> Operations in each edition: light screen unchanged, dark screen changed, solid new, red hatching withdrawn. Red figures count breaking changes. Choose a column to read that edition.</figcaption></figure>`;
  }

  function wirePlate() {
    pageEl.querySelectorAll(".plate .col-hit").forEach((r) => r.addEventListener("click", () => {
      location.hash = "#/front/" + r.dataset.edition;
    }));
  }

  function story(s, from, to) {
    const [m, p] = splitOp(s.operation);
    const removed = s.changes.some((x) => x.code === "endpoint-removed");
    const link = s.operation ? opLink(removed ? from : to, m, p) : "";
    const title = s.operation ? `<a href="${link}">${esc(s.headline)}</a>` : esc(s.headline);
    const shown = s.changes.slice(0, 6);
    const items = shown.map((x) => `<li class="${esc(x.level)}">${x.where ? `<code>${esc(x.where)}</code>: ` : ""}${P.code(x.message)}</li>`).join("");
    const more = s.changes.length > shown.length ? `<p class="more">and ${s.changes.length - shown.length} more</p>` : "";
    return `<article class="story ${esc(s.level)}"><p><span class="dateline">${esc(s.operation || "The document")} &mdash;</span> ${esc(LEVEL_WORD[s.level])}.</p>` +
      `<h3>${title}</h3><ul>${items}</ul>${more}</article>`;
  }

  /* ---------- back issues ---------- */
  async function archivePage() {
    const surface = await api("/api/surface");
    const eds = state.editions;
    const cards = eds.map((e, i) => {
      const p = surface[i] || {};
      return `<a class="issue${e.error ? " broken" : ""}" href="#/front/${i}"><div class="mini">The Specdrift Record</div>` +
        `<div class="ver">${esc(e.version || "?")}</div><div class="src">${esc(e.source)}</div>` +
        `<div class="meta"><span>${P.plural(e.operations, "operation", "operations")}</span>${i > 0 ? `<b class="${p.breaking ? "red" : ""}">${p.breaking} breaking</b>` : "<span>first issue</span>"}</div>` +
        (e.error ? `<div class="meta"><span class="muted">${esc(e.error)}</span></div>` : "") + `</a>`;
    }).join("");
    const opts = (sel) => eds.map((e, i) => `<option value="${i}"${i === sel ? " selected" : ""}>${esc(e.version || e.source)}</option>`).join("");
    const form = eds.length > 1 ? `<form class="compare-form" id="cmp"><label for="cmp-from">Compare</label><select id="cmp-from">${opts(0)}</select>` +
      `<label for="cmp-to">with</label><select id="cmp-to">${opts(eds.length - 1)}</select><button class="btn" type="submit">Print it</button></form>` : "";
    const html = `<div class="kicker calm">Back issues</div><h1 class="headline">Every edition on file</h1>` +
      `<p class="deck">Each card is one version of the description, in the order given. Open one to read what changed since the issue before it, or set any two side by side.</p>` +
      form + `<div class="issues">${cards}</div>` + `<figure class="plate spaced">${P.driftChart(surface, -1)}<figcaption><b>The drift, issue by issue.</b></figcaption></figure>`;
    return {
      html,
      after() {
        const f = $("#cmp");
        if (f) f.addEventListener("submit", (e) => {
          e.preventDefault();
          location.hash = `#/front/${$("#cmp-from").value}/${$("#cmp-to").value}`;
        });
        wirePlate();
      },
    };
  }

  /* ---------- directory ---------- */
  async function indexPage(args) {
    const edition = args[0] !== undefined && args[0] !== "" ? Number(args[0]) : state.editions.length - 1;
    const ops = await api("/api/ops?edition=" + edition);
    const groups = {};
    const order = [];
    ops.forEach((o) => {
      const tag = (o.tags && o.tags[0]) || "General";
      if (!groups[tag]) { groups[tag] = []; order.push(tag); }
      groups[tag].push(o);
    });
    const ads = order.map((tag) => `<h3>${esc(tag)}</h3>` + groups[tag].map((o) => {
      let stamp = "";
      if (o.deprecated) stamp = `<span class="stamp">Deprecated</span>`;
      else if (o.since === edition && edition > 0) stamp = `<span class="stamp new">New</span>`;
      else if (o.level === "breaking") stamp = `<span class="stamp">Changed</span>`;
      else if (o.level === "warning") stamp = `<span class="stamp warn">Revised</span>`;
      return `<a class="ad${o.deprecated ? " withdrawn" : ""}" href="${opLink(edition, o.method, o.path)}">${stamp}` +
        `<span class="verb">${esc(o.method)}</span> <span class="path">${esc(o.path)}</span>` +
        (o.summary ? `<span class="what">${esc(o.summary)}</span>` : "") +
        `<span class="tagline">${o.operation_id ? esc(o.operation_id) + " · " : ""}since ${esc(edName(o.since))}</span></a>`;
    }).join("")).join("");
    const picker = state.editions.map((e, i) => i === edition ? `<b>${esc(edName(i))}</b>` : `<a href="#/index/${i}">${esc(edName(i))}</a>`).join(" · ");
    const html = `<div class="kicker calm">Directory</div><h1 class="headline">${P.plural(ops.length, "operation", "operations")} in edition ${esc(edName(edition))}</h1>` +
      `<div class="byline"><span>Listed by tag</span><span>Editions: ${picker}</span></div><div class="classifieds">${ads}</div>`;
    return { html };
  }

  /* ---------- feature ---------- */
  async function featurePage(args) {
    const [edition, method, ...rest] = args;
    const path = rest.join("/");
    const op = await api(`/api/op?edition=${encodeURIComponent(edition)}&method=${encodeURIComponent(method)}&path=${encodeURIComponent(path)}`);
    const paramRows = op.parameters.map((p) => `<tr><td><code>${esc(p.name)}</code>${p.deprecated ? ` <span class="muted">(deprecated)</span>` : ""}</td><td>${esc(p.in)}</td>` +
      `<td><code>${esc(p.schema.type)}</code>${p.schema.enum ? ` <span class="muted">${esc(p.schema.enum.join(" | "))}</span>` : ""}${p.schema.rules ? `<br><span class="muted">${esc(p.schema.rules.join(", "))}</span>` : ""}</td>` +
      `<td>${p.required ? `<span class="req">required</span>` : ""}</td><td>${esc(p.description || "")}</td></tr>`).join("");
    const params = op.parameters.length ? `<table class="ruled"><thead><tr><th>Parameter</th><th>In</th><th>Type</th><th></th><th>Notes</th></tr></thead><tbody>${paramRows}</tbody></table>` : `<p class="muted">No parameters.</p>`;
    const mediaBlock = (m, label) => `<p class="muted mono">${esc(m.type)}</p>${P.specimen(m.schema)}` +
      (m.sample ? `<pre class="clipping"><span class="caption">${esc(label)}, ${m.source === "example" ? "from the description's examples" : "set by the mock from the schema"}</span>${P.json(m.sample)}</pre>` : "");
    const body = op.body ? `<div class="section-head">The request<em>${op.body.required ? "body required" : "body optional"}</em></div>` +
      (op.body.description ? `<p>${esc(op.body.description)}</p>` : "") + op.body.content.map((m) => mediaBlock(m, "Sample request")).join("") : "";
    const responses = op.responses.map((r) => `<div class="response-head"><span class="code${r.code.startsWith("2") ? "" : " err"}">${esc(r.code)}</span><em>${esc(r.description || "")}</em></div>` +
      (r.headers ? `<p class="muted">Headers: ${r.headers.map((h) => `<code>${esc(h.name)}</code> ${esc(h.schema.type)}`).join(", ")}</p>` : "") +
      (r.content || []).slice(0, 1).map((m) => mediaBlock(m, "Sample response")).join("")).join("");
    const history = op.history.map((h) => {
      const cls = !h.present ? "gone" : h.index === op.history.findIndex((x) => x.present) ? "born" : "";
      let text;
      if (!h.present && h.changes.length) text = `<p class="c-breaking">Withdrawn.</p>`;
      else if (!h.present) text = `<p class="muted">Not in this edition.</p>`;
      else if (cls === "born") text = `<p>First appears.</p>`;
      else if (!h.changes.length) text = `<p class="muted">Unchanged.</p>`;
      else text = h.changes.slice(0, 5).map((c) => `<p class="c-${esc(c.level)}">${P.code(c.message)}${c.where ? ` <span class="muted">(${esc(c.where)})</span>` : ""}</p>`).join("") + (h.changes.length > 5 ? `<p class="muted">and ${h.changes.length - 5} more</p>` : "");
      return `<li class="${cls}"><b>${esc(h.version || "#" + (h.index + 1))}</b>${text}</li>`;
    }).join("");
    const html = `<div class="feature-head"><div class="kicker${op.deprecated ? "" : " calm"}">${op.deprecated ? "Deprecated" : (op.tags && op.tags[0]) || "Operation"}</div>` +
      `<h1 class="headline"><span class="verb">${esc(op.method)}</span> ${esc(op.path)}</h1>` +
      (op.summary ? `<p class="deck">${esc(op.summary)}</p>` : "") +
      `<div class="byline"><span>${op.operation_id ? "operationId " + esc(op.operation_id) : "no operationId"}</span><span>Edition ${esc(edName(op.edition))}</span><span>Line ${op.line} of ${esc((state.editions[op.edition] || {}).source || "")}</span></div></div>` +
      `<div class="feature"><div class="main">${op.description ? `<p class="lead">${esc(op.description)}</p>` : ""}` +
      `<div class="section-head">Parameters<em>${op.parameters.length}</em></div>${params}${body}` +
      `<div class="section-head">Responses<em>${op.responses.length}</em></div>${responses}</div>` +
      `<aside class="side"><div class="section-head">The story so far</div><ul class="timeline">${history}</ul>` +
      `<div class="section-head">Letters to the mock</div>${letter(op)}</aside></div>`;
    return { html, after: () => wireLetter(op) };
  }

  const SAMPLE_UUID = "0d6f4b1c-2a7e-4f3b-9a51-6c8d2e7f1a90";
  function sampleFor(p) {
    const t = p.schema.type || "";
    if (p.schema.enum) return p.schema.enum[0];
    if (t.includes("uuid")) return SAMPLE_UUID;
    if (t.startsWith("integer") || t.startsWith("number")) return "1";
    if (t.startsWith("boolean")) return "true";
    return "example";
  }

  function letter(op) {
    const latest = op.edition === state.editions.length - 1;
    if (!latest) return `<p class="muted">The mock serves the newest edition only. Open this operation in edition ${esc(edName(state.editions.length - 1))} to try it.</p>`;
    let path = op.path;
    op.parameters.filter((p) => p.in === "path").forEach((p) => { path = path.replace("{" + p.name + "}", encodeURIComponent(sampleFor(p))); });
    const query = op.parameters.filter((p) => p.in === "query" && p.required).map((p) => `${encodeURIComponent(p.name)}=${encodeURIComponent(sampleFor(p))}`).join("&");
    const headers = op.parameters.filter((p) => p.in === "header" && p.required).map((p) => `${p.name}: ${sampleFor(p)}`).join("\n");
    const sample = op.body && op.body.content[0] ? op.body.content[0].sample || "" : "";
    return `<form class="letter" id="letter"><h4>Try it against the mock</h4>` +
      `<div class="row"><div><label for="l-path">${esc(op.method)}</label><input id="l-path" value="${esc(path + (query ? "?" + query : ""))}" spellcheck="false"></div><button class="btn" type="submit">Send</button></div>` +
      `<label for="l-headers">Headers</label><textarea id="l-headers" spellcheck="false" placeholder="Prefer: code=404">${esc(headers)}</textarea>` +
      (op.body ? `<label for="l-body">Body</label><textarea id="l-body" spellcheck="false">${esc(sample)}</textarea>` : "") +
      `<div class="reply" id="l-reply"></div></form>`;
  }

  function wireLetter(op) {
    const f = $("#letter");
    if (!f) return;
    f.addEventListener("submit", async (e) => {
      e.preventDefault();
      const reply = $("#l-reply");
      const headers = Object.assign({}, auth());
      $("#l-headers").value.split("\n").forEach((line) => {
        const i = line.indexOf(":");
        if (i > 0) headers[line.slice(0, i).trim()] = line.slice(i + 1).trim();
      });
      const init = { method: op.method, headers };
      const b = $("#l-body");
      if (b && b.value.trim()) {
        init.body = b.value;
        if (!Object.keys(headers).some((k) => k.toLowerCase() === "content-type")) headers["Content-Type"] = "application/json";
      }
      reply.innerHTML = `<p class="muted">Sent.</p>`;
      try {
        const res = await fetch("/mock" + $("#l-path").value, init);
        const text = await res.text();
        let pretty = text;
        try { pretty = JSON.stringify(JSON.parse(text), null, 2); } catch (err) { /* not JSON */ }
        reply.innerHTML = `<p class="status${res.ok ? "" : " bad"}">${res.status} ${esc(res.statusText)}</p>` +
          (pretty ? `<pre class="clipping">${P.json(pretty)}</pre>` : "");
      } catch (err) {
        reply.innerHTML = `<p class="status bad">${esc(err.message)}</p>`;
      }
    });
  }

  /* ---------- the wire ---------- */
  async function wirePage() {
    const w = await api("/api/wire?n=200");
    state.wire = w.entries;
    const stats = w.stats.slice().sort((a, b) => b.calls - a.calls).slice(0, 14).map((s) => {
      const [m, p] = splitOp(s.operation);
      const known = (state.editions.length && s.operation && !s.operation.includes("?"));
      return `<tr${known ? ` data-href="${opLink(state.editions.length - 1, m, p)}"` : ""}><td><code>${esc(s.operation)}</code></td><td class="mono">${s.calls}</td><td class="mono${s.refused ? " req" : ""}">${s.refused || ""}</td></tr>`;
    }).join("");
    const mock = state.meta && state.meta.mock_addr ? `http://${state.meta.mock_addr}/` : "/mock/";
    const html = `<div class="kicker calm">The wire</div><h1 class="headline">What clients are asking the mock</h1>` +
      `<p class="deck">Every request the mock answers comes in on this tape, newest at the top. Refusals print in red with the reason: the request did not match the newest edition.</p>` +
      `<div class="wire-grid"><div class="tape" id="tape"></div><aside><div class="section-head">Most called<em>calls, refused</em></div>` +
      `<table class="ruled"><tbody>${stats || `<tr><td class="muted">No calls yet.</td></tr>`}</tbody></table>` +
      `<div class="section-head">Send your own</div><p>The mock listens at <code>${esc(mock)}</code>${state.meta && state.meta.validate ? " and checks each request against the description" : ""}. Add <code>Prefer: code=404</code> to ask for another response, or <code>Prefer: example=name</code> for a named example.</p></aside></div>`;
    return {
      html,
      after() {
        const tape = $("#tape");
        if (!state.wire.length) tape.innerHTML = `<p class="empty">Quiet on the wire.</p>`;
        state.wire.slice().reverse().forEach((e) => addTape(e, false));
      },
    };
  }

  function addTape(e, fresh) {
    const tape = $("#tape");
    if (!tape) return;
    const empty = tape.querySelector(".empty");
    if (empty) empty.remove();
    const p = document.createElement("p");
    const bad = e.status >= 400;
    p.innerHTML = `${P.clock(e.time)} <span class="st${bad ? " bad" : ""}">${e.status}</span> ${esc(e.method.padEnd(6, " "))} ${esc(e.path + (e.query ? "?" + e.query : ""))} <span class="src">${esc(e.source)}</span>` +
      (e.problems && e.problems.length ? `<span class="why">${esc(e.problems.join("; "))}</span>` : "");
    if (fresh) p.classList.add("fresh");
    tape.insertBefore(p, tape.firstChild);
    while (tape.children.length > 300) tape.removeChild(tape.lastChild);
  }

  /* ---------- corrections ---------- */
  async function correctionsPage(args) {
    const edition = args[0] !== undefined && args[0] !== "" ? Number(args[0]) : state.editions.length - 1;
    const c = await api("/api/check?edition=" + edition);
    const word = { error: "Error", warning: "Warning", info: "Note" };
    const items = c.problems.map((p) => `<p class="correction"><b class="${esc(p.severity)}">${esc(word[p.severity] || p.severity)}.</b> In <code>${esc(p.where)}</code>${p.line ? `, line ${p.line}` : ""}: ${P.code(p.message)}.</p>`).join("");
    const picker = state.editions.map((e, i) => i === edition ? `<b>${esc(edName(i))}</b>` : `<a href="#/corrections/${i}">${esc(edName(i))}</a>`).join(" · ");
    const count = (s) => c.problems.filter((p) => p.severity === s).length;
    const html = `<div class="kicker calm">Corrections and clarifications</div><h1 class="headline">${c.problems.length ? `${capital(P.plural(count("error"), "error", "errors"))}, ${P.plural(count("warning"), "warning", "warnings")} in ${esc(c.source)}` : `${esc(c.source)} reads cleanly`}</h1>` +
      `<div class="byline"><span>What specdrift check found</span><span>Editions: ${picker}</span></div>` +
      (items ? `<div class="corrections">${items}</div>` : `<p class="deck">Nothing to correct: every reference resolves, every path parameter is described and every operation has a success response.</p>`);
    return { html };
  }

  /* ---------- start ---------- */
  async function start() {
    try {
      state.meta = await api("/api/meta");
      $("#colo-mode").textContent = state.meta.mode === "demo" ? "Demo edition: an invented API" : "Set from the files given";
      $("#colo-version").textContent = state.meta.version;
      $("#colo-mock").textContent = state.meta.mock_addr ? "Mock at http://" + state.meta.mock_addr + "/ and /mock/" : "Mock at /mock/";
      await masthead();
    } catch (e) { /* the page render reports it */ }
    window.addEventListener("hashchange", render);
    await render();
    connect();
  }
  start();
})();
