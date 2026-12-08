// Lightweight, zero-dependency YAML syntax highlighter and outline parser tailored for Clash / Mihomo configs.
// Preserves exact character positions and font weight (400) so an overlaid transparent <textarea> stays pixel-aligned.

const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");

type Token = { cls: string; text: string };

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

function push(out: Token[], cls: string, text: string) {
  if (text) out.push({ cls, text });
}

function tokenizeScalar(out: Token[], raw: string) {
  const m = /^(\s*)(.*?)(\s*)$/.exec(raw);
  if (!m || !m[2]) { push(out, "", raw); return; }
  const [, pre, val, post] = m;
  push(out, "", pre);
  if ((val[0] === '"' && val[val.length - 1] === '"') || (val[0] === "'" && val[val.length - 1] === "'")) {
    push(out, "hl-str", val);
  } else if (anchorRe.test(val)) {
    push(out, "hl-anchor", val);
  } else if (boolRe.test(val)) {
    push(out, "hl-bool", val);
  } else if (urlRe.test(val)) {
    push(out, "hl-str", val);
  } else if (numOrIpRe.test(val)) {
    push(out, "hl-num", val);
  } else {
    push(out, "", val);
  }
  push(out, "", post);
}

// tokenizeFlow styles inline YAML flow collections like { name: "HK", port: 443, udp: true } or [a, b].
function tokenizeFlow(out: Token[], s: string) {
  let i = 0;
  while (i < s.length) {
    const c = s[i];
    if (c === "{" || c === "}" || c === "[" || c === "]" || c === ",") {
      push(out, "hl-punct", c);
      i++;
      continue;
    }
    if (c === '"' || c === "'") {
      let j = i + 1;
      while (j < s.length && s[j] !== c) { if (s[j] === "\\" && c === '"') j++; j++; }
      if (j < s.length) j++;
      push(out, "hl-str", s.slice(i, j));
      i = j;
      continue;
    }
    let j = i;
    while (j < s.length && !"{}[],\"'".includes(s[j])) j++;
    const seg = s.slice(i, j);
    // inside flow mapping: key: value (colon must be followed by whitespace or EOL so URLs/IPv6 aren't misread as keys)
    const kv = /^(\s*)([^:\s][^:]*?)(\s*:)([\s\S]*)$/.exec(seg);
    if (kv && (kv[4] === "" || kv[4][0] === " " || kv[4][0] === "\t")) {
      push(out, "", kv[1]);
      push(out, "hl-key", kv[2]);
      push(out, "hl-punct", kv[3]);
      tokenizeScalar(out, kv[4]);
    } else {
      tokenizeScalar(out, seg);
    }
    i = j;
  }
}

const ruleTypeRe = /^(\s*)(-)(\s+)([A-Z0-9-]+)(,)(.*)$/;

function tokenizeValue(out: Token[], val: string) {
  const trimmed = val.trimStart();
  if (!trimmed) { push(out, "", val); return; }
  if (trimmed[0] === "{" || trimmed[0] === "[") { tokenizeFlow(out, val); return; }
  const anc = /^(\s*)([&*][^\s]+)([\s\S]*)$/.exec(val);
  if (anc) {
    push(out, "", anc[1]);
    push(out, "hl-anchor", anc[2]);
    tokenizeValue(out, anc[3]);
    return;
  }
  tokenizeScalar(out, val);
}

function tokenizeLine(line: string, inRules: boolean): Token[] {
  const out: Token[] = [];
  if (!line) return out;
  const [code, comment] = splitComment(line);
  if (!code.trim()) {
    push(out, "", code);
    push(out, "hl-comment", comment);
    return out;
  }

  if (/^(?:---|\.\.\.)\s*$/.test(code)) {
    push(out, "hl-punct", code);
    push(out, "hl-comment", comment);
    return out;
  }

  if (inRules) {
    const rm = ruleTypeRe.exec(code);
    if (rm) {
      const [, ind, dash, sp, rtype, comma, rest] = rm;
      push(out, "", ind);
      push(out, "hl-punct", dash);
      push(out, "", sp);
      push(out, "hl-key", rtype);
      push(out, "hl-punct", comma);
      const parts = rest.split(",");
      for (let i = 0; i < parts.length; i++) {
        if (i > 0) push(out, "hl-punct", ",");
        const p = parts[i];
        const t = p.trim();
        if (i === parts.length - 1 || (i === parts.length - 2 && parts[parts.length - 1].trim() === "no-resolve")) {
          if (t === "DIRECT") push(out, "hl-num", p);
          else if (t === "REJECT" || t === "REJECT-DROP") push(out, "hl-bool", p);
          else if (t === "no-resolve") push(out, "hl-comment", p);
          else push(out, "hl-top", p);
        } else if (t === "no-resolve") {
          push(out, "hl-comment", p);
        } else {
          push(out, "", p);
        }
      }
      push(out, "hl-comment", comment);
      return out;
    }
  }

  const listM = /^(\s*)(-)(\s+)(.*)$/.exec(code);
  if (listM) {
    const [, ind, dash, sp, rest] = listM;
    push(out, "", ind);
    push(out, "hl-punct", dash);
    push(out, "", sp);
    const kv = /^((?:"[^"]+"|'[^']+'|[^:\s{[][^:]*?))(\s*:)(.*)$/.exec(rest);
    if (kv && (kv[3] === "" || kv[3][0] === " " || kv[3][0] === "\t")) {
      push(out, "hl-key", kv[1]);
      push(out, "hl-punct", kv[2]);
      tokenizeValue(out, kv[3]);
    } else {
      tokenizeValue(out, rest);
    }
    push(out, "hl-comment", comment);
    return out;
  }

  if (/^\s*-\s*$/.test(code)) {
    push(out, "hl-punct", code);
    push(out, "hl-comment", comment);
    return out;
  }

  const kv = /^(\s*)((?:"[^"]+"|'[^']+'|[^:\s][^:]*?))(\s*:)(.*)$/.exec(code);
  if (kv && (kv[4] === "" || kv[4][0] === " " || kv[4][0] === "\t")) {
    const [, ind, key, colon, val] = kv;
    const isTop = ind.length === 0 && (!val.trim() || /^[&|>[{]/.test(val.trim()));
    const keyCls = key === "<<" ? "hl-anchor" : isTop ? "hl-top" : "hl-key";
    push(out, "", ind);
    push(out, keyCls, key);
    push(out, "hl-punct", colon);
    tokenizeValue(out, val);
    push(out, "hl-comment", comment);
    return out;
  }

  tokenizeValue(out, code);
  push(out, "hl-comment", comment);
  return out;
}

type Range = { start: number; end: number; active: boolean };

function findLineMatches(line: string, lineOffset: number, q: string, activeOffset: number): Range[] {
  if (!q || !line) return [];
  const lower = line.toLowerCase();
  const out: Range[] = [];
  let from = 0;
  for (;;) {
    const idx = lower.indexOf(q, from);
    if (idx < 0) break;
    out.push({ start: idx, end: idx + q.length, active: activeOffset >= 0 && lineOffset + idx === activeOffset });
    from = idx + Math.max(1, q.length);
  }
  return out;
}

// renderTokens combines syntax tokens and cross-token search match ranges cleanly without breaking HTML structure.
function renderTokens(tokens: Token[], ranges: Range[]): string {
  if (ranges.length === 0) {
    let html = "";
    for (const t of tokens) html += t.cls ? `<span class="${t.cls}">${esc(t.text)}</span>` : esc(t.text);
    return html;
  }
  let html = "";
  let pos = 0;
  let ri = 0;
  for (const t of tokens) {
    const tEnd = pos + t.text.length;
    let cur = pos;
    let body = "";
    while (cur < tEnd) {
      while (ri < ranges.length && ranges[ri].end <= cur) ri++;
      const r = ri < ranges.length ? ranges[ri] : null;
      if (!r || r.start >= tEnd) {
        body += esc(t.text.slice(cur - pos));
        cur = tEnd;
      } else if (r.start > cur) {
        const stop = Math.min(r.start, tEnd);
        body += esc(t.text.slice(cur - pos, stop - pos));
        cur = stop;
      } else {
        const stop = Math.min(r.end, tEnd);
        const cls = r.active ? "hl-match active" : "hl-match";
        body += `<mark class="${cls}">${esc(t.text.slice(cur - pos, stop - pos))}</mark>`;
        cur = stop;
      }
    }
    html += t.cls ? `<span class="${t.cls}">${body}</span>` : body;
    pos = tEnd;
  }
  return html;
}

const topKeyHeaderRe = /^((?:"[^"]+"|'[^']+'|[^:\s#][^:#]*?))\s*:/;
const unquote = (s: string) => (s.length >= 2 && ((s[0] === '"' && s[s.length - 1] === '"') || (s[0] === "'" && s[s.length - 1] === "'")) ? s.slice(1, -1) : s);

export function highlightYaml(text: string, query: string, activeOffset = -1): string {
  const q = query.trim().toLowerCase();
  const rawLines = text.split("\n");
  const out = new Array<string>(rawLines.length);
  let inRules = false;
  let offset = 0;
  for (let i = 0; i < rawLines.length; i++) {
    const raw = rawLines[i];
    const line = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    if (line && line[0] !== " " && line[0] !== "\t" && line[0] !== "#" && line[0] !== "-") {
      const m = topKeyHeaderRe.exec(line);
      if (m) {
        const k = unquote(m[1]).toLowerCase();
        inRules = k === "rules" || k === "prepend-rules" || k === "append-rules";
      }
    }
    const tokens = tokenizeLine(line, inRules);
    const ranges = findLineMatches(line, offset, q, activeOffset);
    out[i] = renderTokens(tokens, ranges);
    offset += raw.length + 1;
  }
  return out.join("\n") + "\n ";
}

export type TocItem = { label: string; line: number; offset: number; endOffset: number };
export type TocSection = TocItem & { id: string; count?: number; children: TocItem[] };

// parseOutline builds a Clash/Mihomo YAML table of contents with exact line and character offsets.
export function parseOutline(text: string): TocSection[] {
  if (!text) return [];
  const rawLines = text.split("\n");
  const lines: { clean: string; line: number; offset: number; endOffset: number }[] = [];
  let pos = 0;
  for (let i = 0; i < rawLines.length; i++) {
    const raw = rawLines[i];
    const clean = raw.endsWith("\r") ? raw.slice(0, -1) : raw;
    lines.push({ clean, line: i, offset: pos, endOffset: pos + clean.length });
    pos += raw.length + 1;
  }

  const nextContent = (from: number) => {
    for (let j = from + 1; j < lines.length; j++) {
      const t = lines[j].clean.trim();
      if (t && !t.startsWith("#")) return j;
    }
    return -1;
  };

  const topKeys: { idx: number; key: string; val: string }[] = [];
  const topRe = /^((?:"[^"]+"|'[^']+'|[A-Za-z0-9_.\-$@]+))\s*:(?:\s*(.*))?$/;
  for (let i = 0; i < lines.length; i++) {
    const s = lines[i].clean;
    if (!s || s[0] === " " || s[0] === "\t" || s[0] === "#" || s[0] === "-" || s === "---" || s === "...") continue;
    const m = topRe.exec(s);
    if (!m) continue;
    const key = unquote(m[1]);
    const val = (m[2] ?? "").replace(/\s+#.*$/, "").trim();
    topKeys.push({ idx: i, key, val });
  }

  const sections: (TocSection & { _scalar?: boolean; _firstKey?: string })[] = [];
  const namedSeq = new Set(["proxies", "proxy-groups", "prepend-proxies", "prepend-proxy-groups", "listeners", "tunnels", "reverse-tunnels"]);
  const mapChildren = new Set(["proxy-providers", "rule-providers", "sub-rules"]);
  const countOnly = new Set(["rules", "prepend-rules", "append-rules", "hosts"]);
  const nameInFlow = /(?:^|[{,\s])name\s*:\s*(?:"([^"]+)"|'([^']+)'|([^,}#]+))/;
  const nameInBlock = /^\s+name\s*:\s*(?:"([^"]+)"|'([^']+)'|([^#]+))/;
  const seenKeys: Record<string, number> = {};
  let scalarCount = 0;

  for (let k = 0; k < topKeys.length; k++) {
    const { idx, key, val } = topKeys[k];
    const endIdx = k + 1 < topKeys.length ? topKeys[k + 1].idx : lines.length;
    const nj = nextContent(idx);
    const nextClean = nj >= 0 && nj < endIdx ? lines[nj].clean : "";
    const hasBlockBody = !!nextClean && (/^\s/.test(nextClean) || /^-\s/.test(nextClean) || nextClean === "-");
    const isSection = hasBlockBody || val === "" || /^[&|>[{]/.test(val);
    const cur = lines[idx];

    if (!isSection) {
      const prev = sections[sections.length - 1];
      if (prev?._scalar) {
        prev.count = (prev.count ?? 1) + 1;
      } else {
        scalarCount++;
        sections.push({
          id: `scalar#${scalarCount}`,
          label: sections.length === 0 ? "基本配置" : "其他配置",
          line: cur.line,
          offset: cur.offset,
          endOffset: cur.endOffset,
          count: 1,
          children: [],
          _scalar: true,
          _firstKey: key,
        });
      }
      continue;
    }

    const lower = key.toLowerCase();
    const children: TocItem[] = [];
    let count = 0;

    if (namedSeq.has(lower)) {
      let itemIndent = -1;
      for (let j = idx + 1; j < endIdx; j++) {
        const s = lines[j].clean;
        const m = /^(\s*)-(?:\s+(.*)|$)/.exec(s);
        if (!m) continue;
        const indent = m[1].length;
        if (itemIndent < 0) itemIndent = indent;
        if (indent !== itemIndent) continue;
        count++;
        let label = "";
        const rest = m[2] ?? "";
        const fm = nameInFlow.exec(rest);
        if (fm) {
          label = (fm[1] ?? fm[2] ?? fm[3] ?? "").trim();
        } else {
          for (let p = j + 1; p < endIdx; p++) {
            const ps = lines[p].clean;
            const trimmed = ps.trim();
            if (!trimmed || trimmed.startsWith("#")) continue;
            const lead = ps.length - ps.trimStart().length;
            if (lead <= itemIndent) break;
            const bm = nameInBlock.exec(ps);
            if (bm) { label = (bm[1] ?? bm[2] ?? bm[3] ?? "").trim(); break; }
          }
        }
        if (label) children.push({ label, line: lines[j].line, offset: lines[j].offset, endOffset: lines[j].endOffset });
      }
    } else if (mapChildren.has(lower)) {
      let keyIndent = -1;
      const childRe = /^(\s+)((?:"[^"]+"|'[^']+'|[^:\s#][^:#]*?))\s*:/;
      for (let j = idx + 1; j < endIdx; j++) {
        const s = lines[j].clean;
        if (!s.trim() || s.trimStart().startsWith("#")) continue;
        const m = childRe.exec(s);
        if (!m) continue;
        const indent = m[1].length;
        if (keyIndent < 0) keyIndent = indent;
        if (indent !== keyIndent) continue;
        count++;
        children.push({ label: unquote(m[2].trim()), line: lines[j].line, offset: lines[j].offset, endOffset: lines[j].endOffset });
      }
    } else if (countOnly.has(lower)) {
      for (let j = idx + 1; j < endIdx; j++) {
        const t = lines[j].clean.trim();
        if (!t || t.startsWith("#")) continue;
        if (lower.endsWith("rules") ? t.startsWith("-") : t.includes(":")) count++;
      }
    }

    seenKeys[key] = (seenKeys[key] ?? 0) + 1;
    sections.push({
      id: `${key}#${seenKeys[key]}`,
      label: key,
      line: cur.line,
      offset: cur.offset,
      endOffset: cur.endOffset,
      count: count > 0 ? count : undefined,
      children,
    });
  }

  return sections.map((s) => {
    if (s._scalar && s.count === 1 && s._firstKey) return { id: s.id, label: s._firstKey, line: s.line, offset: s.offset, endOffset: s.endOffset, children: [] };
    return { id: s.id, label: s.label, line: s.line, offset: s.offset, endOffset: s.endOffset, count: s.count, children: s.children };
  });
}
