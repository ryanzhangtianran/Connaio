import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Clipboard } from "@wailsio/runtime";
import { CoreService, ProfileService, SettingsService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Offer, OverrideParts, Profiles as ProfilesData, Resource } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Profile } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/profile";
import { ago, copyText, errText, plain, sizeText, words } from "./format";
import { on, useConfirm } from "./hooks";
import Dialog from "./Dialog";
import { Seg } from "./Settings";
import { highlightYaml } from "./yamlHighlight";

const host = (url: string) => { try { return new URL(url).host; } catch { return url; } };
const LINE_H = 20; // must match .config-editor line-height in style.css

type TocItem = { label: string; line: number; offset: number; endOffset: number };
type TocSection = TocItem & { id: string; count?: number; children: TocItem[] };

const unquote = (s: string) => (s.length >= 2 && ((s[0] === '"' && s[s.length - 1] === '"') || (s[0] === "'" && s[s.length - 1] === "'")) ? s.slice(1, -1) : s);

// parseOutline builds a Clash/Mihomo YAML table of contents with exact line and character offsets.
function parseOutline(text: string): TocSection[] {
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

  // collect top-level keys (column 0, not comments/list items/document markers)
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
  const nameInFlow = /\bname\s*:\s*(?:"([^"]+)"|'([^']+)'|([^,}#]+))/;
  const nameInBlock = /^\s+name\s*:\s*(?:"([^"]+)"|'([^']+)'|([^#]+))/;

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
        sections.push({
          id: `scalar:${idx}`,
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
        const m = /^(\s*)-\s*(.*)$/.exec(s);
        if (!m) continue;
        const indent = m[1].length;
        if (itemIndent < 0) itemIndent = indent;
        if (indent !== itemIndent) continue;
        count++;
        let label = "";
        const fm = nameInFlow.exec(m[2]);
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

    sections.push({
      id: `${key}:${idx}`,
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

// lineOf returns the 0-based line number of character offset pos in text.
function lineOf(text: string, pos: number) {
  let line = 0;
  for (let i = 0; i < pos && i < text.length; i++) if (text.charCodeAt(i) === 10) line++;
  return line;
}

// Profiles lists subscriptions and local configs (click to view/edit, double-click to use),
// with an interactive YAML outline, resource sets, and storage controls.
export default function Profiles() {
  const [data, setData] = useState<ProfilesData>({ current: "", profiles: [] });
  const [sel, setSel] = useState("");
  const [busy, setBusy] = useState("");
  const [adding, setAdding] = useState(false);
  const [name, setName] = useState("");
  const [link, setLink] = useState("");
  const [view, setView] = useState<"built" | "raw" | "override">("built");
  const [part, setPart] = useState<keyof OverrideParts>("clash");
  const [built, setBuilt] = useState<{ id: string; text: string }>({ id: "", text: "" });
  const [saved, setSaved] = useState<{ id: string; text: string }>({ id: "", text: "" });
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [overrideParts, setOverrideParts] = useState<OverrideParts>({ clash: "", connaio: "" });
  const [overrideSaved, setOverrideSaved] = useState<OverrideParts>({ clash: "", connaio: "" });
  const [rev, setRev] = useState(0); // bumped when settings/overrides change so 生效配置 refreshes
  const [copied, setCopied] = useState(false);
  const [loadingContent, setLoadingContent] = useState(false);
  const [showToc, setShowToc] = useState(true);
  const [expanded, setExpanded] = useState<Record<string, boolean>>({});
  const [activeLine, setActiveLine] = useState(0);
  const [search, setSearch] = useState("");
  const [matchIdx, setMatchIdx] = useState(-1);
  const [setting, setSetting] = useState<Profile | null>(null); // the profile whose 设置 sheet is open
  const [error, setError] = useState({ key: "", text: "" }); // a failed action's, shown by the part it belongs to
  const [armed, confirm] = useConfirm();
  const [resources, setResources] = useState<Resource[]>([]); // the config's proxy and rule sets
  const [updating, setUpdating] = useState(""); // the resource being fetched again
  const [showRes, setShowRes] = useState(false); // 资源 folded to its summary, so the page stays one window tall
  const editorRef = useRef<HTMLTextAreaElement>(null);
  const hlRef = useRef<HTMLPreElement>(null);

  const loadResources = () => CoreService.Resources().then((r) => setResources(r ?? []), () => setResources([]));
  const load = useCallback(() => ProfileService.Profiles().then(setData), []);
  const loadParts = useCallback(() => ProfileService.OverrideParts().then((p) => { setOverrideParts(p); setOverrideSaved(p); }), []);
  const overrideDirty = overrideParts.clash !== overrideSaved.clash || overrideParts.connaio !== overrideSaved.connaio;
  const overrideDirtyRef = useRef(overrideDirty);
  overrideDirtyRef.current = overrideDirty;

  useEffect(() => {
    load();
    loadParts();
    loadResources();
    // a provider's 一键导入 fills the add box: the user adds it
    const offer = (o: Offer | null) => { if (o) { setAdding(true); setLink(o.url); setName(o.name); } };
    ProfileService.Offered().then(offer);
    const refresh = () => { setRev((n) => n + 1); if (!overrideDirtyRef.current) loadParts(); };
    const offs = [
      on("profiles", (d) => { setData(d); loadResources(); refresh(); }),
      on("setting", refresh),
      on("enhanced", refresh),
      on("offer", () => ProfileService.Offered().then(offer)),
    ];
    return () => offs.forEach((off) => off());
  }, [load, loadParts]);

  const list = data.profiles ?? [];
  const selected = list.find((p) => p.id === sel);
  const activeId = (selected?.id ?? "") || data.current || list[0]?.id || "";
  const activeProfile = list.find((p) => p.id === activeId);
  const activeUpdated = activeProfile?.updatedAt ?? 0;

  useEffect(() => {
    if (!activeId) { setSaved({ id: "", text: "" }); return; }
    let cancelled = false;
    setLoadingContent(true);
    ProfileService.Content(activeId)
      .then((text) => {
        if (cancelled) return;
        setSaved({ id: activeId, text });
        setDrafts((d) => (d[activeId] === text ? (({ [activeId]: _, ...rest }) => rest)(d) : d));
      })
      .catch((e) => { if (!cancelled) setError({ key: "content", text: errText(e, "读取配置失败") }); })
      .finally(() => { if (!cancelled) setLoadingContent(false); });
    return () => { cancelled = true; };
  }, [activeId, activeUpdated]);

  useEffect(() => {
    let cancelled = false;
    setLoadingContent(true);
    ProfileService.BuiltContent(activeId)
      .then((text) => { if (!cancelled) setBuilt({ id: activeId, text }); })
      .catch((e) => { if (!cancelled) setError({ key: "content", text: errText(e, "生成生效配置失败") }); })
      .finally(() => { if (!cancelled) setLoadingContent(false); });
    return () => { cancelled = true; };
  }, [activeId, activeUpdated, rev]);

  const savedText = saved.id === activeId ? saved.text : "";
  const rawText = activeId && activeId in drafts ? drafts[activeId] : savedText;
  const rawDirty = !!activeId && activeId in drafts && drafts[activeId] !== savedText;
  const builtText = built.id === activeId ? built.text : "";
  const readOnly = view === "built";
  const text = view === "built" ? builtText : view === "raw" ? rawText : overrideParts[part];
  const dirty = view === "raw" ? rawDirty : view === "override" ? overrideDirty : false;

  const setText = (next: string) => {
    if (view === "override") {
      setOverrideParts((p) => ({ ...p, [part]: next }));
      return;
    }
    if (view !== "raw" || !activeId) return;
    setDrafts((d) => {
      if (next === savedText) {
        if (!(activeId in d)) return d;
        const n = { ...d };
        delete n[activeId];
        return n;
      }
      return { ...d, [activeId]: next };
    });
  };

  const toc = useMemo(() => parseOutline(text), [text]);
  const highlighted = useMemo(() => highlightYaml(text, search), [text, search]);
  const matches = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q || !text) return [] as number[];
    const lower = text.toLowerCase();
    const out: number[] = [];
    let from = 0;
    while (out.length < 2000) {
      const idx = lower.indexOf(q, from);
      if (idx < 0) break;
      out.push(idx);
      from = idx + Math.max(1, q.length);
    }
    return out;
  }, [text, search]);

  useEffect(() => { setMatchIdx(-1); }, [search, activeId, view, part]);
  useEffect(() => {
    if (editorRef.current) { editorRef.current.scrollTop = 0; editorRef.current.scrollLeft = 0; }
    if (hlRef.current) { hlRef.current.scrollTop = 0; hlRef.current.scrollLeft = 0; }
    setActiveLine(0);
  }, [activeId, view, part]);

  const activeSectionId = useMemo(() => {
    let cur = toc[0]?.id ?? "";
    for (const s of toc) {
      if (s.line <= activeLine) cur = s.id;
      else break;
    }
    return cur;
  }, [toc, activeLine]);

  const syncScroll = (ta: HTMLTextAreaElement) => {
    const hl = hlRef.current;
    if (hl) { hl.scrollTop = ta.scrollTop; hl.scrollLeft = ta.scrollLeft; }
    setActiveLine(Math.floor((ta.scrollTop + 14) / LINE_H));
  };

  const jumpTo = (line: number, offset: number, endOffset: number) => {
    const ta = editorRef.current;
    if (!ta) return;
    ta.focus();
    ta.setSelectionRange(offset, endOffset);
    const top = Math.max(0, line * LINE_H - 8);
    ta.scrollTop = top;
    if (hlRef.current) { hlRef.current.scrollTop = top; hlRef.current.scrollLeft = ta.scrollLeft; }
    requestAnimationFrame(() => {
      ta.scrollTop = top;
      if (hlRef.current) { hlRef.current.scrollTop = top; hlRef.current.scrollLeft = ta.scrollLeft; }
    });
    setActiveLine(line);
  };

  const jumpMatch = (delta: number) => {
    if (!matches.length) return;
    const next = matchIdx < 0
      ? (delta > 0 ? 0 : matches.length - 1)
      : (matchIdx + delta + matches.length) % matches.length;
    setMatchIdx(next);
    const pos = matches[next];
    jumpTo(lineOf(text, pos), pos, pos + search.trim().length);
  };

  const run = (key: string, action: () => Promise<unknown>) => {
    setBusy(key);
    setError({ key: "", text: "" });
    action().catch((e) => setError({ key, text: errText(e, "操作失败") })).finally(() => setBusy(""));
  };
  const failed = (...keys: string[]) => keys.includes(error.key) && <div className="small error plist-error" role="alert">{error.text}</div>;
  // ＋ opens the add box, its link from the clipboard when that holds one
  const startAdding = () => {
    setAdding(true);
    Clipboard.Text()
      .then((t) => { const s = t.trim(); if (/^https?:\/\/\S+$/.test(s)) setLink((l) => l || s); }).catch(() => {});
  };
  const use = (id: string) => !busy && id !== data.current && run("use", () => ProfileService.Select(id));
  const add = () => !busy && link && run("add", () => ProfileService.Add(name, link).then(() => { setName(""); setLink(""); setAdding(false); }));
  const saveContent = () => {
    if (!dirty || busy || readOnly) return;
    if (view === "override") {
      run("override", () => ProfileService.SetOverrideParts(overrideParts).then(loadParts).then(() => { setRev((n) => n + 1); loadResources(); }));
      return;
    }
    if (!activeId) return;
    const id = activeId, next = rawText;
    run("content", () => ProfileService.SetContent(id, next).then(() => {
      setSaved({ id, text: next });
      setDrafts((d) => { const n = { ...d }; delete n[id]; return n; });
      setRev((n) => n + 1);
      loadResources();
    }));
  };
  const onEditorKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (readOnly) return;
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "s") {
      e.preventDefault();
      saveContent();
      return;
    }
    if (e.key === "Tab") {
      e.preventDefault();
      const ta = e.currentTarget;
      const start = ta.selectionStart, end = ta.selectionEnd;
      const next = text.slice(0, start) + "  " + text.slice(end);
      setText(next);
      requestAnimationFrame(() => { ta.selectionStart = ta.selectionEnd = start + 2; });
    }
  };

  return (
    <>
      <div className="group-title t-sky">配置列表</div>
      <div className="plist">
        <div className="plist-rows">
          {list.length === 0 && !adding && <div className="plist-empty muted">还没有配置，从 URL 添加订阅或导入文件。</div>}
          {list.map((p) => {
            const used = p.usage ? p.usage.upload + p.usage.download : 0;
            const total = p.usage?.total ?? 0;
            return (
              <div key={p.id} className={`plist-row ${p.id === activeId ? "selected" : ""}`} onClick={() => setSel(p.id)} onDoubleClick={() => use(p.id)}>
                <span className="plist-check">{p.id === data.current ? "✓" : ""}</span>
                <div className="plist-main">
                  <div className="plist-name">{p.name}{p.id in drafts && <span className="muted small"> · 未保存</span>}</div>
                  <div className="muted small">
                    {p.url ? host(p.url) : "本地"} · 更新于 {ago(p.updatedAt)}{p.interval > 0 && ` · 每 ${p.interval} 小时自动更新`}
                  </div>
                </div>
                {total > 0 && (
                  <div className="plist-usage">
                    <div className="small">{sizeText(used)} / {sizeText(total)}</div>
                    <div className="plist-meter"><i style={{ width: `${Math.min(100, (used / total) * 100)}%` }} /></div>
                    {(p.usage?.expire ?? 0) > 0 && <div className="muted small">{new Date(p.usage!.expire * 1000).toLocaleDateString()} 到期</div>}
                  </div>
                )}
              </div>
            );
          })}
        </div>
        {adding && (
          <div className="plist-add">
            <input className="profile-name-input" placeholder="名称（可选）" value={name} onChange={(e) => setName(e.target.value)} />
            <input {...plain} placeholder="订阅链接 https://…" value={link} autoFocus onChange={(e) => setLink(e.target.value)} onKeyDown={(e) => e.key === "Enter" && add()} className="grow" />
            <button className="btn primary" disabled={!link || !!busy} onClick={add}>{busy === "add" ? "下载中…" : "添加"}</button>
            <button className="btn" onClick={() => setAdding(false)}>取消</button>
          </div>
        )}
        <div className="plist-tools">
          <button className="btn" title="从 URL 添加订阅" aria-label="从 URL 添加订阅" onClick={startAdding}>＋</button>
          <button className={`btn ${armed === "remove" ? "armed" : ""}`} title="删除所选配置" disabled={!activeProfile || !!busy}
            onClick={() => activeProfile && confirm("remove", () => run("remove", () => ProfileService.Remove(activeProfile.id).then(() => {
              setSel("");
              setDrafts((d) => { const n = { ...d }; delete n[activeProfile.id]; return n; });
            })))}>{armed === "remove" ? "确认删除" : "－"}</button>
          <button className="btn" disabled={!activeProfile?.url || !!busy} onClick={() => activeProfile && run("update", () => ProfileService.Update(activeProfile.id))}>{busy === "update" ? "更新中…" : "更新"}</button>
          <button className="btn" disabled={!list.some((p) => p.url) || !!busy} onClick={() => run("updateAll", () => ProfileService.UpdateAll())}>{busy === "updateAll" ? "更新中…" : "全部更新"}</button>
          <button className="btn" disabled={!activeProfile || !!busy} onClick={() => activeProfile && setSetting(activeProfile)}>设置</button>
          <button className="btn" disabled={!!busy} onClick={() => run("import", () => ProfileService.ImportFile())}>导入</button>
          <span className="grow" />
          <button className="btn" disabled={!activeProfile || activeProfile.id === data.current || !!busy} onClick={() => activeProfile && use(activeProfile.id)}>{busy === "use" ? "切换中…" : "使用"}</button>
        </div>
        {failed("add", "remove", "update", "updateAll", "use", "import")}
      </div>

      <div className="group-title t-indigo">配置文件{activeProfile ? ` · ${activeProfile.name}` : ""}</div>
      <div className="plist config-card">
        <div className="plist-tools config-bar">
          <button className={`btn ${showToc ? "on" : ""}`} onClick={() => setShowToc((v) => !v)}>目录</button>
          <Seg className="config-view-seg" options={[["built", "生效配置"], ["raw", "源文件"], ["override", "覆写"]]} value={view} onChange={setView} />
          {view === "override" && (
            <Seg className="config-part-seg" options={[["clash", "Clash"], ["connaio", "Connaio"]]} value={part} onChange={setPart} />
          )}
          <input data-search className="dash-search config-search" placeholder="搜索内容" value={search}
            onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(e) => { if (e.key === "Enter") { e.preventDefault(); jumpMatch(e.shiftKey ? -1 : 1); } }} />
          {search.trim() && (
            <span className="muted small config-hits">
              {matches.length ? (matchIdx >= 0 ? `${matchIdx + 1}/${matches.length}` : `${matches.length} 处`) : "无匹配"}
            </span>
          )}
          <span className="grow" />
          {view === "built" && (
            <button className="btn" disabled={!text} onClick={() => { copyText(text); setCopied(true); setTimeout(() => setCopied(false), 1500); }}>
              {copied ? "已复制" : "复制"}
            </button>
          )}
          {view === "raw" && <>
            <button className="btn" disabled={!activeId || !!busy} onClick={() => run("format", () => ProfileService.Format(rawText).then(setText))}>格式化</button>
            <button className="btn" disabled={!dirty || !!busy} onClick={() => activeId && setDrafts((d) => { const n = { ...d }; delete n[activeId]; return n; })}>还原</button>
            <button className="btn primary" disabled={!dirty || !!busy} onClick={saveContent}>
              {busy === "content" ? "应用中…" : "保存并应用"}
            </button>
          </>}
          {view === "override" && <>
            <button className="btn" disabled={overrideDirty || !!busy} title={overrideDirty ? "先保存或还原改动" : "合并 YAML 文件"} onClick={() => run("importOverride", () => ProfileService.ImportOverride().then(loadParts).then(() => setRev((n) => n + 1)))}>导入</button>
            <button className={`btn ${armed === "clear" ? "armed" : ""}`} disabled={!overrideParts[part] || !!busy} onClick={() => confirm("clear", () => setOverrideParts((p) => ({ ...p, [part]: "" })))}>{armed === "clear" ? "确认清除" : "清除"}</button>
            <button className="btn" disabled={!overrideDirty || !!busy} onClick={() => setOverrideParts(overrideSaved)}>还原</button>
            <button className="btn primary" disabled={!overrideDirty || !!busy} onClick={saveContent}>
              {busy === "override" ? "应用中…" : "保存并应用"}
            </button>
          </>}
        </div>
        {view === "raw" && !activeId ? (
          <div className="pane-empty muted">还没有配置</div>
        ) : (
          <div className="config-split">
            {showToc && (
              <aside className="config-toc" aria-label="配置目录">
                {toc.length === 0 ? (
                  <div className="muted small toc-empty">{loadingContent ? "加载中…" : "无目录项"}</div>
                ) : toc.map((s) => {
                  const open = !!expanded[s.id];
                  const active = s.id === activeSectionId;
                  return (
                    <div key={s.id} className="toc-group">
                      <div className={`toc-item ${active ? "active" : ""}`}>
                        {s.children.length > 0 ? (
                          <button type="button" className={`toc-caret ${open ? "open" : ""}`} aria-label={open ? "收起" : "展开"}
                            onClick={() => setExpanded((e) => ({ ...e, [s.id]: !e[s.id] }))} />
                        ) : <span className="toc-spacer" />}
                        <button type="button" className="toc-btn" title={`${s.label}（第 ${s.line + 1} 行）`}
                          onClick={() => jumpTo(s.line, s.offset, s.endOffset)}>
                          <span className="toc-label">{s.label}</span>
                          {s.count !== undefined && <span className="toc-count">{s.count}</span>}
                        </button>
                      </div>
                      {open && s.children.length > 0 && (
                        <div className="toc-children">
                          {s.children.map((c, ci) => (
                            <button key={`${s.id}:${ci}`} type="button" className={`toc-child ${activeLine === c.line ? "active" : ""}`}
                              title={`${c.label}（第 ${c.line + 1} 行）`} onClick={() => jumpTo(c.line, c.offset, c.endOffset)}>
                              {c.label}
                            </button>
                          ))}
                        </div>
                      )}
                    </div>
                  );
                })}
              </aside>
            )}
            <div className="config-code-wrap">
              <pre ref={hlRef} className="config-hl" aria-hidden="true" dangerouslySetInnerHTML={{ __html: highlighted }} />
              <textarea
                ref={editorRef}
                className="code config-editor"
                spellCheck={false}
                wrap="off"
                readOnly={readOnly}
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={onEditorKeyDown}
                onScroll={(e) => syncScroll(e.currentTarget)}
              />
            </div>
          </div>
        )}
        {failed("content", "format", "override", "importOverride")}
      </div>

      <div className="group-title t-teal">资源</div>
      <div className="plist">
        <div className="plist-row static">
          <div className="plist-main">
            <div className="plist-name">规则集与节点集</div>
            <div className="muted small">{resources.length ? `${resources.filter((r) => r.kind === "rule").length} 个规则集 · ${resources.filter((r) => r.kind === "proxy").length} 个节点集` : "当前配置没有规则集或节点集"}</div>
          </div>
          {resources.length > 0 && <button className="btn small-btn" onClick={() => setShowRes(!showRes)}>{showRes ? "收起" : "展开"}</button>}
          <button className="btn small-btn" disabled={!resources.some((r) => r.vehicle === "HTTP") || !!busy}
            onClick={() => run("res", () => Promise.all(resources.filter((r) => r.vehicle === "HTTP").map((r) => CoreService.UpdateResource(r.kind, r.name))).then(loadResources))}>{busy === "res" && !updating ? "更新中…" : "全部更新"}</button>
          <button className="btn small-btn" disabled={!!busy} onClick={() => run("geo", () => CoreService.UpdateGeo())}>{busy === "geo" ? "更新中…" : "更新 GeoIP 数据库"}</button>
        </div>
        {showRes && <div className="plist-rows resource-rows">
          {resources.map((r) => (
            <div key={`${r.kind}:${r.name}`} className="plist-row static sub">
              <div className="plist-main">
                <div className="plist-name">{r.name}</div>
                <div className="muted small">{r.kind === "proxy" ? `节点集 · ${r.count} 个节点` : `规则集 · ${r.count} 条规则`}{r.vehicle === "HTTP" ? ` · 更新于 ${ago(r.updatedAt)}` : r.vehicle === "File" ? " · 本地文件" : " · 内联"}</div>
              </div>
              {r.vehicle === "HTTP" && <button className="btn small-btn" disabled={!!busy}
                onClick={() => { setUpdating(r.name); run("res", () => CoreService.UpdateResource(r.kind, r.name).then(loadResources).finally(() => setUpdating(""))); }}>{updating === r.name ? "更新中…" : "更新"}</button>}
            </div>
          ))}
        </div>}
        {failed("res", "geo")}
      </div>

      {setting && <ProfileSettings profile={setting} onClose={() => setSetting(null)} />}

      <div className="group-title t-purple">配置存储</div>
      <div className="plist">
        <div className="plist-row static">
          <div className="plist-main"><div className="plist-name">数据目录</div></div>
          <button className="btn" onClick={() => SettingsService.OpenDataDir()}>{words.showInFiles}</button>
        </div>
        <div className="plist-row static">
          <div className="plist-main"><div className="plist-name">备份与恢复</div></div>
          <button className="btn" disabled={!!busy} onClick={() => run("backup", () => SettingsService.ExportBackup())}>导出</button>
          <button className={`btn ${armed === "restore" ? "armed" : ""}`} disabled={!!busy} onClick={() => confirm("restore", () => run("backup", () => SettingsService.ImportBackup()))}>{armed === "restore" ? "确认覆盖当前配置" : "恢复"}</button>
        </div>
        {failed("backup")}
      </div>
    </>
  );
}

// ProfileSettings sets a profile's name and, for a subscription, its link and how often it updates.
function ProfileSettings({ profile, onClose }: { profile: Profile; onClose: () => void }) {
  const [name, setName] = useState(profile.name);
  const [link, setLink] = useState(profile.url ?? "");
  const [hours, setHours] = useState(String(profile.interval));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const remote = !!profile.url;
  const ready = !!name.trim() && (!remote || (/^https?:\/\/\S+$/.test(link.trim()) && /^\d+$/.test(hours)));
  const save = () => {
    setBusy(true);
    setError("");
    ProfileService.Edit(profile.id, name, link, Number(hours)).then(onClose, (e) => setError(errText(e, "保存失败"))).finally(() => setBusy(false));
  };
  return (
    <Dialog title="配置设置" className="narrow" locked={busy} onClose={onClose} foot={<>
      <button className="btn" onClick={onClose}>取消</button>
      <button className="btn primary" disabled={!ready || busy} onClick={save}>完成</button>
    </>}>
      <div className="form-grid">
        <label>名称</label><input autoFocus value={name} onChange={(e) => setName(e.target.value)} />
        {remote && <>
          <label>订阅链接</label><input {...plain} value={link} onChange={(e) => setLink(e.target.value)} />
          <label>自动更新</label>
          <div className="inline"><input value={hours} onChange={(e) => setHours(e.target.value)} style={{ width: 72 }} /><span className="muted small">小时一次，0 为不自动更新</span></div>
        </>}
        {error && <><span /><div className="small error">{error}</div></>}
      </div>
    </Dialog>
  );
}
