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
  const namedSeq = new Set(["proxies", "proxy-groups", "prepend-proxies", "append-proxies", "prepend-proxy-groups", "append-proxy-groups", "listeners", "tunnels", "reverse-tunnels"]);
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

type RawTopBlock = { key: string; header: string; body: string[]; leadComments: string[] };

function parseTopRawBlocks(text: string): RawTopBlock[] {
  const lines = text.replace(/\r\n?/g, "\n").split("\n");
  const blocks: RawTopBlock[] = [];
  let pendingComments: string[] = [];
  let cur: RawTopBlock | null = null;
  for (const line of lines) {
    const trimmed = line.trim();
    if (!cur && (!trimmed || trimmed.startsWith("#"))) {
      if (trimmed) pendingComments.push(line);
      continue;
    }
    if (line && line[0] !== " " && line[0] !== "\t" && !trimmed.startsWith("#") && !trimmed.startsWith("-")) {
      const m = topKeyHeaderRe.exec(line);
      if (m) {
        if (cur) blocks.push(cur);
        cur = { key: unquote(m[1].trim()), header: line, body: [], leadComments: pendingComments };
        pendingComments = [];
        continue;
      }
    }
    if (cur) cur.body.push(line);
  }
  if (cur) blocks.push(cur);
  for (const b of blocks) {
    while (b.body.length > 0 && !b.body[b.body.length - 1].trim()) b.body.pop();
  }
  return blocks;
}

// combineOverrideParts merges SplitOverride's clash and connaio YAML parts back into a single
// override.yaml string without duplicating shared top-level keys (connaio items first, matching JoinOverride).
export function combineOverrideParts(clash: string, connaio: string): string {
  const c = clash.replace(/\r\n?/g, "\n").trim();
  const x = connaio.replace(/\r\n?/g, "\n").trim();
  if (!c) return x ? x + "\n" : "";
  if (!x) return c + "\n";
  const xBlocks = parseTopRawBlocks(x);
  const cBlocks = parseTopRawBlocks(c);
  const byKey = new Map<string, RawTopBlock>();
  const order: string[] = [];
  for (const b of xBlocks) {
    byKey.set(b.key, { ...b, body: [...b.body], leadComments: [...b.leadComments] });
    order.push(b.key);
  }
  for (const b of cBlocks) {
    const prev = byKey.get(b.key);
    if (!prev) {
      byKey.set(b.key, { ...b, body: [...b.body], leadComments: [...b.leadComments] });
      order.push(b.key);
    } else if (b.body.length > 0) {
      prev.body.push(...b.body);
    }
  }
  const out: string[] = [];
  for (let i = 0; i < order.length; i++) {
    const b = byKey.get(order[i])!;
    const prev = i > 0 ? byKey.get(order[i - 1])! : null;
    if (prev && (prev.body.length > 0 || b.body.length > 0)) out.push("");
    out.push(...b.leadComments, b.header, ...b.body);
  }
  return out.length ? out.join("\n") + "\n" : "";
}

type BlockSpan = { key: string; start: number; end: number; inlineVal: string };
type SeqField = { start: number; end: number; normVal: string };
type SeqItem = { start: number; end: number; normText: string; name: string; fields: Map<string, SeqField> };

const normScalar = (s: string) => {
  const [code] = splitComment(s);
  const t = code.trim();
  return unquote(t);
};

function trimEnd(lines: string[], start: number, end: number): number {
  let e = end;
  while (e > start + 1 && (!lines[e - 1].trim() || lines[e - 1].trimStart().startsWith("#"))) e--;
  return e;
}

function parseTopSpans(lines: string[]): Map<string, BlockSpan> {
  const raw: { key: string; start: number; inlineVal: string }[] = [];
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    if (!line || line[0] === " " || line[0] === "\t" || line.startsWith("#") || line.startsWith("-")) continue;
    const m = /^((?:"[^"]+"|'[^']+'|[^:\s#][^:#]*?))\s*:(.*)$/.exec(line);
    if (!m) continue;
    raw.push({ key: unquote(m[1].trim()), start: i, inlineVal: m[2].trim() });
  }
  const map = new Map<string, BlockSpan>();
  for (let i = 0; i < raw.length; i++) {
    const end = trimEnd(lines, raw[i].start, i + 1 < raw.length ? raw[i + 1].start : lines.length);
    map.set(raw[i].key, { ...raw[i], end });
  }
  return map;
}

function parseMapChildren(lines: string[], start: number, end: number): Map<string, BlockSpan> {
  let childIndent = -1;
  const raw: { key: string; start: number; inlineVal: string }[] = [];
  const kvRe = /^(\s+)((?:"[^"]+"|'[^']+'|[^:\s#][^:#]*?))\s*:(.*)$/;
  for (let i = start + 1; i < end; i++) {
    const line = lines[i];
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    const indent = line.length - line.trimStart().length;
    if (childIndent < 0) {
      if (trimmed.startsWith("-")) return new Map();
      childIndent = indent;
    }
    if (indent < childIndent) break;
    if (indent !== childIndent) continue;
    const m = kvRe.exec(line);
    if (!m) continue;
    raw.push({ key: unquote(m[2].trim()), start: i, inlineVal: m[3].trim() });
  }
  const map = new Map<string, BlockSpan>();
  for (let i = 0; i < raw.length; i++) {
    const spanEnd = trimEnd(lines, raw[i].start, i + 1 < raw.length ? raw[i + 1].start : end);
    map.set(raw[i].key, { ...raw[i], end: spanEnd });
  }
  return map;
}

function parseSeqItems(lines: string[], start: number, end: number): SeqItem[] {
  let itemIndent = -1;
  const starts: { line: number; rest: string }[] = [];
  const itemRe = /^(\s*)-(?:\s+(.*)|\s*)$/;
  for (let i = start + 1; i < end; i++) {
    const line = lines[i];
    const trimmed = line.trim();
    if (!trimmed || trimmed.startsWith("#")) continue;
    const m = itemRe.exec(line);
    if (!m) continue;
    const indent = m[1].length;
    if (itemIndent < 0) itemIndent = indent;
    if (indent !== itemIndent) continue;
    starts.push({ line: i, rest: (m[2] ?? "").trim() });
  }
  const items: SeqItem[] = [];
  const kvRe = /^((?:"[^"]+"|'[^']+'|[^:\s#][^:#]*?))\s*:(.*)$/;
  for (let idx = 0; idx < starts.length; idx++) {
    const s = starts[idx].line;
    const e = trimEnd(lines, s, idx + 1 < starts.length ? starts[idx + 1].line : end);
    const fields = new Map<string, SeqField>();
    let name = "";
    const rawFields: { key: string; start: number; inlineVal: string }[] = [];
    const firstKv = kvRe.exec(starts[idx].rest);
    if (firstKv && (firstKv[2] === "" || firstKv[2][0] === " " || firstKv[2][0] === "\t")) {
      rawFields.push({ key: unquote(firstKv[1].trim()), start: s, inlineVal: firstKv[2].trim() });
    }
    let fieldIndent = -1;
    for (let j = s + 1; j < e; j++) {
      const line = lines[j];
      const trimmed = line.trim();
      if (!trimmed || trimmed.startsWith("#")) continue;
      const ind = line.length - line.trimStart().length;
      if (ind <= itemIndent) break;
      if (fieldIndent < 0) fieldIndent = ind;
      if (ind !== fieldIndent) continue;
      const m = kvRe.exec(trimmed);
      if (m && (m[2] === "" || m[2][0] === " " || m[2][0] === "\t")) {
        rawFields.push({ key: unquote(m[1].trim()), start: j, inlineVal: m[2].trim() });
      }
    }
    for (let f = 0; f < rawFields.length; f++) {
      const fs = rawFields[f].start;
      const fe = trimEnd(lines, fs, f + 1 < rawFields.length ? rawFields[f + 1].start : e);
      const valLines = [rawFields[f].inlineVal, ...lines.slice(fs + 1, fe).map((l) => l.trim())].filter(Boolean);
      const normVal = valLines.length === 1 ? normScalar(valLines[0]) : valLines.join("\n");
      fields.set(rawFields[f].key, { start: fs, end: fe, normVal });
      if (rawFields[f].key === "name") name = normScalar(rawFields[f].inlineVal);
    }
    items.push({ start: s, end: e, normText: normScalar(starts[idx].rest), name, fields });
  }
  return items;
}

function markLines(out: Set<number>, lines: string[], start: number, end: number) {
  for (let i = start; i < end; i++) {
    if (lines[i]?.trim()) out.add(i);
  }
}

function markMapDiff(
  out: Set<number>,
  builtLines: string[],
  ovLines: string[],
  bt: BlockSpan,
  ov: BlockSpan,
  hasBaseParent: boolean,
) {
  const ovChildren = parseMapChildren(ovLines, ov.start, ov.end);
  const btChildren = parseMapChildren(builtLines, bt.start, bt.end);
  if (ovChildren.size === 0 || btChildren.size === 0) {
    markLines(out, builtLines, bt.start, bt.end);
    return;
  }
  let markedCount = 0;
  for (const [ck, oc] of ovChildren) {
    const bc = btChildren.get(ck);
    if (!bc) continue;
    markedCount++;
    const ocGrand = parseMapChildren(ovLines, oc.start, oc.end);
    const bcGrand = parseMapChildren(builtLines, bc.start, bc.end);
    if (ocGrand.size > 0 && bcGrand.size > 0) {
      markMapDiff(out, builtLines, ovLines, bc, oc, true);
    } else {
      markLines(out, builtLines, bc.start, bc.end);
    }
  }
  if (!hasBaseParent || markedCount === btChildren.size) {
    out.add(bt.start);
  }
}

// findOverriddenLines returns 0-based line indices in builtText that originate from overrideText,
// comparing against baseText so partially overridden items (e.g. a subscription VPN signed in locally)
// highlight only the locally added/changed fields.
export function findOverriddenLines(builtText: string, overrideText: string, baseText: string): Set<number> {
  const out = new Set<number>();
  if (!builtText.trim() || !overrideText.trim()) return out;
  const builtLines = builtText.replace(/\r\n?/g, "\n").split("\n");
  const ovLines = overrideText.replace(/\r\n?/g, "\n").split("\n");
  const baseLines = baseText.replace(/\r\n?/g, "\n").split("\n");
  const builtTop = parseTopSpans(builtLines);
  const ovTop = parseTopSpans(ovLines);
  const baseTop = parseTopSpans(baseLines);

  const indexByName = (items: SeqItem[]) => {
    const m = new Map<string, SeqItem>();
    for (const it of items) if (it.name) m.set(it.name, it);
    return m;
  };

  const markNamedSeq = (ovSpan: BlockSpan, targetKey: string) => {
    const btSpan = builtTop.get(targetKey);
    if (!btSpan) return;
    const btItems = indexByName(parseSeqItems(builtLines, btSpan.start, btSpan.end));
    const baseSpan = baseTop.get(targetKey);
    const baseItems = baseSpan ? indexByName(parseSeqItems(baseLines, baseSpan.start, baseSpan.end)) : new Map<string, SeqItem>();
    for (const oi of parseSeqItems(ovLines, ovSpan.start, ovSpan.end)) {
      if (!oi.name) continue;
      const bi = btItems.get(oi.name);
      if (!bi) continue;
      const baseItem = baseItems.get(oi.name);
      if (!baseItem) {
        markLines(out, builtLines, bi.start, bi.end);
      } else {
        for (const [fk, bf] of bi.fields) {
          if (!oi.fields.has(fk)) continue;
          const baseField = baseItem.fields.get(fk);
          if (!baseField || baseField.normVal !== bf.normVal) {
            markLines(out, builtLines, bf.start, bf.end);
          }
        }
      }
    }
  };

  for (const [k, ov] of ovTop) {
    if (k === "prepend-proxies" || k === "append-proxies") {
      markNamedSeq(ov, "proxies");
    } else if (k === "prepend-proxy-groups" || k === "append-proxy-groups") {
      markNamedSeq(ov, "proxy-groups");
    } else if (k === "patch-proxies") {
      const btSpan = builtTop.get("proxies");
      if (!btSpan) continue;
      const btItems = indexByName(parseSeqItems(builtLines, btSpan.start, btSpan.end));
      for (const [pname, pspan] of parseMapChildren(ovLines, ov.start, ov.end)) {
        const bi = btItems.get(pname);
        if (!bi) continue;
        for (const [fk] of parseMapChildren(ovLines, pspan.start, pspan.end)) {
          const bf = bi.fields.get(fk);
          if (bf) markLines(out, builtLines, bf.start, bf.end);
        }
      }
    } else if (k === "replace-proxy-groups") {
      const btSpan = builtTop.get("proxy-groups");
      if (!btSpan) continue;
      const btItems = indexByName(parseSeqItems(builtLines, btSpan.start, btSpan.end));
      const baseSpan = baseTop.get("proxy-groups");
      const baseItems = baseSpan ? indexByName(parseSeqItems(baseLines, baseSpan.start, baseSpan.end)) : new Map<string, SeqItem>();
      for (const [gname, gspan] of parseMapChildren(ovLines, ov.start, ov.end)) {
        const bi = btItems.get(gname);
        if (!bi) continue;
        const baseItem = baseItems.get(gname);
        if (!baseItem) {
          markLines(out, builtLines, bi.start, bi.end);
        } else {
          const ovFields = parseMapChildren(ovLines, gspan.start, gspan.end);
          for (const [fk, bf] of bi.fields) {
            if (!ovFields.has(fk)) continue;
            const baseField = baseItem.fields.get(fk);
            if (!baseField || baseField.normVal !== bf.normVal) {
              markLines(out, builtLines, bf.start, bf.end);
            }
          }
        }
      }
    } else if (k === "group-members") {
      const btSpan = builtTop.get("proxy-groups");
      if (!btSpan) continue;
      const btItems = indexByName(parseSeqItems(builtLines, btSpan.start, btSpan.end));
      for (const [gname, gspan] of parseMapChildren(ovLines, ov.start, ov.end)) {
        const bi = btItems.get(gname);
        const pf = bi?.fields.get("proxies");
        if (!pf) continue;
        const want = new Set(parseSeqItems(ovLines, gspan.start, gspan.end).map((it) => it.normText));
        for (const mi of parseSeqItems(builtLines, pf.start, pf.end)) {
          if (want.has(mi.normText)) markLines(out, builtLines, mi.start, mi.end);
        }
      }
    } else if (k === "prepend-rules" || k === "append-rules") {
      const btSpan = builtTop.get("rules");
      if (!btSpan) continue;
      const counts = new Map<string, number>();
      for (const ri of parseSeqItems(ovLines, ov.start, ov.end)) {
        counts.set(ri.normText, (counts.get(ri.normText) ?? 0) + 1);
      }
      for (const bi of parseSeqItems(builtLines, btSpan.start, btSpan.end)) {
        const left = counts.get(bi.normText) ?? 0;
        if (left > 0) {
          markLines(out, builtLines, bi.start, bi.end);
          counts.set(bi.normText, left - 1);
        }
      }
    } else if (k === "remove-proxies" || k === "remove-rules" || k === "remove-proxy-groups") {
      continue;
    } else {
      const bt = builtTop.get(k);
      if (!bt) continue;
      markMapDiff(out, builtLines, ovLines, bt, ov, baseTop.has(k));
    }
  }
  return out;
}

export type LineRange = { start: number; count: number };

export function toLineRanges(lines: Set<number>): LineRange[] {
  if (lines.size === 0) return [];
  const sorted = [...lines].sort((a, b) => a - b);
  const ranges: LineRange[] = [];
  let start = sorted[0], count = 1;
  for (let i = 1; i < sorted.length; i++) {
    if (sorted[i] === start + count) count++;
    else { ranges.push({ start, count }); start = sorted[i]; count = 1; }
  }
  ranges.push({ start, count });
  return ranges;
}
