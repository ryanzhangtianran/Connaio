// Lightweight, zero-dependency YAML syntax highlighter tailored for Clash / Mihomo configs.
// Preserves exact character positions and font weight (400) so an overlaid transparent <textarea> stays pixel-aligned.

const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

function mark(s: string, q: string): string {
  if (!q) return esc(s);
  const lower = s.toLowerCase();
  let out = "", from = 0;
  for (;;) {
    const idx = lower.indexOf(q, from);
    if (idx < 0) return out + esc(s.slice(from));
    out += esc(s.slice(from, idx)) + `<mark class="hl-match">${esc(s.slice(idx, idx + q.length))}</mark>`;
    from = idx + q.length;
  }
}

const span = (cls: string, s: string, q: string) => (s ? `<span class="${cls}">${mark(s, q)}</span>` : "");

// splitComment finds an unquoted YAML comment (" #" or leading "#"), preserving exact characters.
function splitComment(s: string): [string, string] {
  let quote = "";
  for (let i = 0; i < s.length; i++) {
    const c = s[i];
    if (quote) {
      if (c === "\\" && quote === '"') { i++; continue; }
      if (c === quote) quote = "";
    } else if (c === '"' || c === "'") {
      quote = c;
    } else if (c === "#" && (i === 0 || s[i - 1] === " " || s[i - 1] === "\t")) {
      return [s.slice(0, i), s.slice(i)];
    }
  }
  return [s, ""];
}

const boolRe = /^(?:true|false|yes|no|null|~)$/i;
const numOrIpRe = /^(?:-?\d+(?:\.\d+)?|(?:\d{1,3}\.){3}\d{1,3}(?:\/\d{1,2}|:\d+)?|[0-9a-fA-F:]+:[0-9a-fA-F:]*(?:\/\d{1,3})?)$/;
const urlRe = /^(?:https?|tls|tcp|udp|quic|h3|dhcp|rcode):\/\/\S+$/i;
const anchorRe = /^[&*][^\s,\]}]+$/;

// highlightScalar styles a single YAML scalar token (preserving leading/trailing spaces).
function highlightScalar(raw: string, q: string): string {
  const m = /^(\s*)(.*?)(\s*)$/.exec(raw);
  if (!m || !m[2]) return mark(raw, q);
  const [, pre, val, post] = m;
  let body: string;
  if ((val[0] === '"' && val[val.length - 1] === '"') || (val[0] === "'" && val[val.length - 1] === "'")) {
    body = span("hl-str", val, q);
  } else if (anchorRe.test(val)) {
    body = span("hl-anchor", val, q);
  } else if (boolRe.test(val)) {
    body = span("hl-bool", val, q);
  } else if (urlRe.test(val)) {
    body = span("hl-str", val, q);
  } else if (numOrIpRe.test(val)) {
    body = span("hl-num", val, q);
  } else {
    body = mark(val, q);
  }
  return mark(pre, q) + body + mark(post, q);
}

// highlightFlow styles inline YAML flow collections like { name: "HK", port: 443, udp: true } or [a, b].
function highlightFlow(s: string, q: string): string {
  let out = "", i = 0;
  while (i < s.length) {
    const c = s[i];
    if (c === "{" || c === "}" || c === "[" || c === "]" || c === ",") {
      out += span("hl-punct", c, q);
      i++;
      continue;
    }
    if (c === '"' || c === "'") {
      let j = i + 1;
      while (j < s.length && s[j] !== c) { if (s[j] === "\\" && c === '"') j++; j++; }
      if (j < s.length) j++;
      out += span("hl-str", s.slice(i, j), q);
      i = j;
      continue;
    }
    // read until next structural delimiter
    let j = i;
    while (j < s.length && !"{}[],\"'".includes(s[j])) j++;
    const seg = s.slice(i, j);
    // inside flow mapping: key: value
    const kv = /^(\s*)([^:\s][^:]*?)(\s*:)([\s\S]*)$/.exec(seg);
    if (kv) {
      out += mark(kv[1], q) + span("hl-key", kv[2], q) + span("hl-punct", kv[3], q) + highlightScalar(kv[4], q);
    } else {
      out += highlightScalar(seg, q);
    }
    i = j;
  }
  return out;
}

const ruleTypeRe = /^(\s*)(-)(\s+)([A-Z0-9-]+)(,)(.*)$/;

function highlightValue(val: string, q: string): string {
  const trimmed = val.trimStart();
  if (!trimmed) return mark(val, q);
  if (trimmed[0] === "{" || trimmed[0] === "[") return highlightFlow(val, q);
  // anchor before value, e.g. "&p { ... }" or "&anchor"
  const anc = /^(\s*)([&*][^\s]+)([\s\S]*)$/.exec(val);
  if (anc) return mark(anc[1], q) + span("hl-anchor", anc[2], q) + highlightValue(anc[3], q);
  return highlightScalar(val, q);
}

function highlightLine(line: string, inRules: boolean, q: string): string {
  if (!line) return "";
  const [code, comment] = splitComment(line);
  const cmt = span("hl-comment", comment, q);
  if (!code.trim()) return mark(code, q) + cmt;

  // document markers --- / ...
  if (/^(?:---|\.\.\.)\s*$/.test(code)) return span("hl-punct", code, q) + cmt;

  // rules section item: - DOMAIN-SUFFIX,google.com,Proxy
  if (inRules) {
    const rm = ruleTypeRe.exec(code);
    if (rm) {
      const [, ind, dash, sp, rtype, comma, rest] = rm;
      const parts = rest.split(",");
      let restHtml = "";
      for (let i = 0; i < parts.length; i++) {
        if (i > 0) restHtml += span("hl-punct", ",", q);
        const p = parts[i];
        const t = p.trim();
        if (i === parts.length - 1 || (i === parts.length - 2 && parts[parts.length - 1].trim() === "no-resolve")) {
          if (t === "DIRECT") restHtml += span("hl-num", p, q);
          else if (t === "REJECT" || t === "REJECT-DROP") restHtml += span("hl-bool", p, q);
          else if (t === "no-resolve") restHtml += span("hl-comment", p, q);
          else restHtml += span("hl-top", p, q);
        } else if (t === "no-resolve") {
          restHtml += span("hl-comment", p, q);
        } else {
          restHtml += mark(p, q);
        }
      }
      return mark(ind, q) + span("hl-punct", dash, q) + mark(sp, q) + span("hl-key", rtype, q) + span("hl-punct", comma, q) + restHtml + cmt;
    }
  }

  // list item with key: "  - name: foo" or "  - { ... }" or "  - 223.5.5.5"
  const listM = /^(\s*)(-)(\s+)(.*)$/.exec(code);
  if (listM) {
    const [, ind, dash, sp, rest] = listM;
    const kv = /^((?:"[^"]+"|'[^']+'|[^:\s{[][^:]*?))(\s*:)(.*)$/.exec(rest);
    if (kv && (kv[3] === "" || kv[3][0] === " " || kv[3][0] === "\t")) {
      return mark(ind, q) + span("hl-punct", dash, q) + mark(sp, q) + span("hl-key", kv[1], q) + span("hl-punct", kv[2], q) + highlightValue(kv[3], q) + cmt;
    }
    return mark(ind, q) + span("hl-punct", dash, q) + mark(sp, q) + highlightValue(rest, q) + cmt;
  }

  // bare list dash
  if (/^\s*-\s*$/.test(code)) return span("hl-punct", code, q) + cmt;

  // key: value
  const kv = /^(\s*)((?:"[^"]+"|'[^']+'|[^:\s][^:]*?))(\s*:)(.*)$/.exec(code);
  if (kv && (kv[4] === "" || kv[4][0] === " " || kv[4][0] === "\t")) {
    const [, ind, key, colon, val] = kv;
    const isTop = ind.length === 0 && (!val.trim() || /^[&|>[{]/.test(val.trim()));
    const keyCls = key === "<<" ? "hl-anchor" : isTop ? "hl-top" : "hl-key";
    return mark(ind, q) + span(keyCls, key, q) + span("hl-punct", colon, q) + highlightValue(val, q) + cmt;
  }

  return highlightValue(code, q) + cmt;
}

export function highlightYaml(text: string, query: string): string {
  const q = query.trim().toLowerCase();
  const rawLines = text.split("\n");
  const out = new Array<string>(rawLines.length);
  let inRules = false;
  for (let i = 0; i < rawLines.length; i++) {
    const line = rawLines[i].endsWith("\r") ? rawLines[i].slice(0, -1) : rawLines[i];
    if (line && line[0] !== " " && line[0] !== "\t" && line[0] !== "#" && line[0] !== "-") {
      const m = /^([A-Za-z0-9_-]+)\s*:/.exec(line);
      if (m) {
        const k = m[1].toLowerCase();
        inRules = k === "rules" || k === "prepend-rules" || k === "append-rules";
      }
    }
    out[i] = highlightLine(line, inRules, q);
  }
  return out.join("\n") + "\n ";
}
