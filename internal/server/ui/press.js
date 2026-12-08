/* specdrift press: helpers that set type and draw plates. Everything is
   built as strings; the page script inserts and wires them. */
(function () {
  "use strict";

  function esc(s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));
  }

  const MONTHS = ["January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"];
  const DAYS = ["Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"];
  function longDate(d) {
    const t = new Date(d);
    return `${DAYS[t.getDay()]}, ${MONTHS[t.getMonth()]} ${t.getDate()}, ${t.getFullYear()}`;
  }
  function clock(d) {
    const t = new Date(d);
    return String(t.getHours()).padStart(2, "0") + ":" + String(t.getMinutes()).padStart(2, "0") + ":" + String(t.getSeconds()).padStart(2, "0");
  }
  function roman(n) {
    const map = [[10, "X"], [9, "IX"], [5, "V"], [4, "IV"], [1, "I"]];
    let out = "";
    for (const [v, s] of map) while (n >= v) { out += s; n -= v; }
    return out || "0";
  }
  function plural(n, one, many) { return n === 1 ? "1 " + one : (n === 0 ? "no " + many : n + " " + many); }

  // code wraps names that look like code in <code>, the way a careful
  // sub-editor would set them.
  function code(text) {
    return esc(text).replace(/&quot;([^&]+?)&quot;/g, "<code>$1</code>");
  }

  /* ---------- drift chart ---------- */

  // driftChart draws each edition as a column: unchanged operations in a
  // light screen, changed ones in a dark screen, added ones in solid ink,
  // removed ones hatched in red below the line.
  function driftChart(points, current) {
    const W = 420, H = 260, L = 34, R = 10, T = 30, B = 46;
    const maxUp = Math.max(1, ...points.map((p) => p.unchanged + p.changed + p.added));
    const maxDown = Math.max(0, ...points.map((p) => p.removed));
    const span = maxUp + maxDown;
    const unit = (H - T - B) / span;
    const base = T + maxUp * unit;
    const slot = (W - L - R) / points.length;
    const bw = Math.min(56, slot * 0.58);
    const out = [];
    out.push(`<defs>
      <pattern id="ht-light" width="5" height="5" patternUnits="userSpaceOnUse"><rect width="5" height="5" fill="#f3eee1"/><circle cx="2.5" cy="2.5" r="0.9" fill="#1b1915"/></pattern>
      <pattern id="ht-dark" width="4" height="4" patternUnits="userSpaceOnUse"><rect width="4" height="4" fill="#f3eee1"/><circle cx="2" cy="2" r="1.6" fill="#1b1915"/></pattern>
      <pattern id="ht-red" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="5" height="5" fill="#f3eee1"/><rect width="2" height="5" fill="#b3261e"/></pattern>
    </defs>`);
    const step = span > 40 ? 10 : span > 16 ? 5 : 2;
    for (let v = 0; v <= maxUp; v += step) {
      const y = base - v * unit;
      out.push(`<line class="grid" x1="${L}" y1="${y}" x2="${W - R}" y2="${y}" /><text class="small" x="${L - 5}" y="${y + 3.5}" text-anchor="end">${v}</text>`);
    }
    points.forEach((p, i) => {
      const x = L + slot * i + (slot - bw) / 2;
      let y = base;
      const seg = (n, fill) => {
        if (!n) return;
        const h = n * unit;
        y -= h;
        out.push(`<rect x="${x}" y="${y}" width="${bw}" height="${h}" fill="${fill}" stroke="#1b1915" stroke-width=".8" />`);
      };
      seg(p.unchanged, "url(#ht-light)");
      seg(p.changed, "url(#ht-dark)");
      seg(p.added, "#1b1915");
      if (p.removed) {
        out.push(`<rect x="${x}" y="${base}" width="${bw}" height="${p.removed * unit}" fill="url(#ht-red)" stroke="#b3261e" stroke-width=".8" />`);
      }
      const top = base - (p.unchanged + p.changed + p.added) * unit;
      if (p.breaking) out.push(`<text class="red" x="${x + bw / 2}" y="${top - 6}" text-anchor="middle">${p.breaking}</text>`);
      out.push(`<text x="${x + bw / 2}" y="${H - B + 18}" text-anchor="middle">${esc(p.version || "#" + (i + 1))}</text>`);
      out.push(`<text class="small" x="${x + bw / 2}" y="${H - B + 32}" text-anchor="middle">${p.unchanged + p.changed + p.added} ops</text>`);
      if (i === current) out.push(`<rect class="on-col" x="${x - 4}" y="${T - 20}" width="${bw + 8}" height="${H - T - B + 24}" />`);
      out.push(`<rect class="col-hit" data-edition="${i}" x="${L + slot * i}" y="0" width="${slot}" height="${H}"><title>Edition ${esc(p.version)}</title></rect>`);
    });
    out.push(`<line class="axis" x1="${L}" y1="${base}" x2="${W - R}" y2="${base}" />`);
    return `<svg viewBox="0 0 ${W} ${H}" role="img" aria-label="Operations per edition">${out.join("")}</svg>`;
  }

  /* ---------- schema specimen ---------- */

  function specimen(node) {
    if (!node) return `<div class="specimen muted">no schema</div>`;
    return `<div class="specimen"><ul>${branch(node, true)}</ul></div>`;
  }

  function branch(n, root) {
    const flags = [];
    if (n.nullable) flags.push("nullable");
    if (n.read_only) flags.push("read-only");
    if (n.write_only) flags.push("write-only");
    if (n.deprecated) flags.push("deprecated");
    const type = n.ref ? `<span class="ref">${esc(n.ref)}</span>` : `<span class="t">${esc(n.type)}</span>`;
    const head = root && !n.name
      ? type
      : `<span class="k${n.required ? " req" : ""}">${esc(n.name)}</span> ${type}`;
    const enumText = n.enum ? ` <span class="enum">${n.enum.map((e) => esc(JSON.stringify(e))).join(" | ")}</span>` : "";
    const rules = n.rules && n.rules.length ? ` <span class="r">${esc(n.rules.join(", "))}</span>` : "";
    const fl = flags.map((f) => `<span class="flag">${f}</span>`).join("");
    const again = n.again ? ` <span class="again">(as above)</span>` : "";
    const kids = n.children && n.children.length ? `<ul>${n.children.map((c) => branch(c, false)).join("")}</ul>` : "";
    const line = head + enumText + rules + fl + again;
    return root ? `<li>${line}${kids}</li>` : `<li title="${esc(n.description || "")}">${line}${kids}</li>`;
  }

  /* ---------- json clipping ---------- */

  function json(text) {
    return esc(text).replace(/(&quot;(?:[^&]|&(?!quot;))*?&quot;)(\s*:)?|\b(-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?)\b|\b(true|false|null)\b/g,
      (m, str, colon, num, lit) => {
        if (str) return colon ? `<span class="j-key">${str}</span>${colon}` : `<span class="j-str">${str}</span>`;
        if (num) return `<span class="j-num">${num}</span>`;
        return `<span class="j-lit">${lit}</span>`;
      });
  }

  window.Press = { esc, longDate, clock, roman, plural, code, driftChart, specimen, json };
})();
