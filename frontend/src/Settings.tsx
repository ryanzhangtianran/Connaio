import { useCallback, useEffect, useRef, useState } from "react";
import { CoreService, EnhancedService, ProfileService, SettingsService, SystemProxyService, ToolService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { About, DNSLeak, LeakServer, Update, UpdateProgress } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import { on } from "./hooks";
import Dialog from "./Dialog";
import { Icon } from "./icons";
import { copyText, errText, platform, plain, sizeText, words, validPort } from "./format";


// Row is one setting: title and description, the control at the right; a list row lists its items below.
function Row({ title, desc, list, children }: { title: string; desc?: React.ReactNode; list?: boolean; children: React.ReactNode }) {
  return (
    <div className={list ? "setting-row list-row" : "setting-row"}>
      <div><div className="setting-title">{title}</div>{desc && <div className="muted small">{desc}</div>}</div>
      <div className={list ? "list-items" : "setting-control"}>{children}</div>
    </div>
  );
}

// Section is one Activity-style Bento card: colored icon+title inside at the top, rows scrolling inside if space runs out.
function Section({ title, icon, tone = "sky", children }: { title?: string; icon?: string; tone?: "sky" | "purple" | "teal" | "indigo" | "amber" | "emerald"; children: React.ReactNode }) {
  return (
    <section className="card bento-card compact-bento">
      {title && (
        <div className="bento-head">
          <span className={`card-title t-${tone}`}>{icon && <Icon name={icon} className="card-icon" />}{title}</span>
        </div>
      )}
      <div className="bento-rows">{children}</div>
    </section>
  );
}

// Switch is WebKit's native toggle (<input type=checkbox switch>, Safari 17.4+).
export function Switch({ on, onChange, disabled }: { on: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return <input type="checkbox" {...{ switch: "" }} checked={on} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />;
}

// AddTile is a tile grid's last tile, adding one more; with none in the grid yet it also says what
// it adds, the page's first step.
export function AddTile({ label, empty, onClick, disabled }: { label: string; empty: boolean; onClick: () => void; disabled?: boolean }) {
  return (
    <button className={`tile add ${empty ? "first" : ""}`} disabled={disabled} onClick={onClick} title={label} aria-label={label}>
      ＋{empty && <span className="add-label">{label}</span>}
    </button>
  );
}

// Seg is every segmented control: one of options, the chosen one on, and said so (aria-pressed).
export function Seg<T extends string | number | boolean>({ options, value, onChange, className, disabled }: {
  options: readonly (readonly [T, React.ReactNode])[]; value: T; onChange: (v: T) => void; className?: string; disabled?: boolean;
}) {
  return (
    <div className={className ? `seg ${className}` : "seg"} role="group">
      {options.map(([v, label]) => <button key={String(v)} className={v === value ? "on" : ""} aria-pressed={v === value} disabled={disabled} onClick={() => onChange(v)}>{label}</button>)}
    </div>
  );
}

// sameShape keeps a value only if it matches the fallback's type: an unset Go value can reach JS
// as a non-null placeholder (not null), which must not replace e.g. an empty list.
function sameShape<T>(v: unknown, fallback: T): T {
  if (Array.isArray(fallback)) return (Array.isArray(v) ? v : fallback) as T;
  return (v != null && typeof v === typeof fallback ? v : fallback) as T;
}

// useSetting reads a dotted config value and writes it through the override.
export function useSetting<T>(path: string, fallback: T): [T, (v: T) => Promise<void>] {
  const [value, setValue] = useState<T>(fallback);
  useEffect(() => {
    const load = () => ProfileService.Value(path).then((v) => setValue(sameShape(v, fallback)));
    load();
    return on("setting", (d) => d === path && load()); // also changed from the menu bar
  }, [path]);
  // shown at once, so a switch slides instead of jumping when the core answers; put back if refused
  const save = (v: T) => {
    const old = value;
    setValue(v);
    return ProfileService.Set(path, v).catch((e) => { setValue(old); throw e; });
  };
  return [value, save];
}

declare function applyTheme(): void; // public/theme.js

const accents = ["#0a84ff", "#5e5ce6", "#bf5af2", "#ff375f", "#ff453a", "#ff9f0a", "#30d158", "#00c7be", "#40c8e0", "#8e8e93"]; // #00c7be: mint // the first is style.css's --accent

// Appearance is the 外观 card: light, dark or the system's, and the accent colour, kept in
// this browser's localStorage, which theme.js reads before the page paints; the windows' appearance
// also goes to SetTheme, for the blur and window buttons to match.
function Appearance() {
  const get = (k: string) => { try { return localStorage.getItem(k); } catch { return null; } };
  const [, redraw] = useState(0);
  const set = (k: string, v: string) => {
    try { localStorage.setItem(k, v); } catch { /* unavailable: the page keeps the system's look */ }
    applyTheme();
    redraw((n) => n + 1);
    if (k === "theme") SettingsService.SetTheme(v);
  };
  const theme = get("theme") || "system";
  const now = get("accent") || get("accent.light") || accents[0]; // accent.light: the light mode's, when each mode had its own
  return (
    <Section title="外观" icon="edit" tone="amber">
      <Row title="外观模式">
        <Seg options={[["system", "跟随系统"], ["light", "浅色"], ["dark", "深色"]]} value={theme} onChange={(v) => set("theme", v)} />
      </Row>
      <Row title="主题色">
        <div className="swatches">
          {accents.map((c) => <button key={c} className={c === now ? "swatch on" : "swatch"} style={{ "--c": c } as React.CSSProperties} onClick={() => set("accent", c)} />)}
          <input type="color" title="自定义" className={accents.includes(now) ? "" : "on"} style={accents.includes(now) ? undefined : { background: now }} value={now} onChange={(e) => set("accent", e.target.value)} />
        </div>
      </Row>
    </Section>
  );
}

// ProxySettings is the 代理 card: what the system proxy leaves alone and the command that points a
// shell at the proxy port.
function ProxySettings({ port }: { port: number }) {
  const [bypass, setBypass] = useState<string[]>([]);
  const [editingBypass, setEditingBypass] = useState(false);
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    SystemProxyService.Bypass().then((b) => setBypass(b ?? []));
  }, []);
  // the shell's own syntax: PowerShell on Windows, sh elsewhere
  const command = platform === "windows"
    ? `$env:HTTP_PROXY="http://127.0.0.1:${port}"; $env:HTTPS_PROXY="http://127.0.0.1:${port}"; $env:ALL_PROXY="socks5://127.0.0.1:${port}"`
    : `export http_proxy=http://127.0.0.1:${port} https_proxy=http://127.0.0.1:${port} all_proxy=socks5://127.0.0.1:${port}`;
  return (
    <Section title="代理" icon="shuffle" tone="purple">
      <Row title="不经代理" desc={bypass.length ? `${bypass.slice(0, 3).join("、")}${bypass.length > 3 ? ` 等 ${bypass.length} 项` : ""}` : undefined}>
        <button className="btn ctl" onClick={() => setEditingBypass(true)}>编辑</button>
      </Row>
      {editingBypass && (
        <Dialog title="不经代理" sub="这些地址直连，不经系统代理；本机与局域网默认直连" className="narrow" onClose={() => setEditingBypass(false)}
          foot={<button className="btn primary" onClick={() => setEditingBypass(false)}>完成</button>}>
          <ListEditor title="" items={bypass} placeholder="如 *.corp.example、10.1.0.0/16" save={(next) => SystemProxyService.SetBypass(next).then(() => setBypass(next))} />
        </Dialog>
      )}
      <Row title="终端代理命令">
        <button className="btn ctl" onClick={() => { copyText(command); setCopied(true); setTimeout(() => setCopied(false), 1500); }}>{copied ? "已复制" : "复制"}</button>
      </Row>
    </Section>
  );
}

export function General() {
  const [daemon, setDaemon] = useState(false);
  const [busy, setBusy] = useState("");
  const [login, setLogin] = useState(false);
  const [traySpeed, setTraySpeed] = useState(true);
  const [port, setPort] = useSetting<number>("mixed-port", 7890);
  const [portText, setPortText] = useState("");
  const [logLevel, setLogLevel] = useSetting<string>("log-level", "info");
  const [about, setAbout] = useState<About | null>(null);
  const [update, setUpdate] = useState<Update | null>(null);
  const [progress, setProgress] = useState<UpdateProgress | null>(null); // the update's download, then install
  const startingUpdate = useRef(false);
  const updating = !!progress?.stage;
  useEffect(() => { SettingsService.About().then(setAbout); }, []);
  useEffect(() => {
    let seen = false;
    const off = on("update-progress", (p) => { seen = true; setProgress(p.stage ? p : null); });
    SettingsService.UpdateStatus().then((p) => { if (!seen) setProgress(p.stage ? p : null); });
    return () => { seen = true; off(); };
  }, []);

  const load = useCallback(() => {
    EnhancedService.DaemonInstalled().then(setDaemon);
    SettingsService.LaunchAtLogin().then(setLogin);
    SettingsService.TraySpeed().then(setTraySpeed);
  }, []);
  useEffect(() => { load(); return on("enhanced", load); }, [load]);
  useEffect(() => setPortText(String(port)), [port]);

  const run = (p: Promise<unknown>, key = "") => {
    if (key) setBusy(key);
    p.finally(() => { if (key) setBusy((b) => (b === key ? "" : b)); load(); });
  };

  const startUpdate = () => {
    if (updating || startingUpdate.current) return;
    startingUpdate.current = true;
    setProgress({ stage: "connect", done: 0, total: 0 });
    SettingsService.InstallUpdate().catch(() =>
      SettingsService.UpdateStatus().then((p) => setProgress(p.stage ? p : null)),
    ).finally(() => { startingUpdate.current = false; });
  };

  return (
    <>
      <Section title="内核" icon="general" tone="sky">
        <Row title="代理端口">
          <input className="ctl" value={portText} onChange={(e) => setPortText(e.target.value)}
            onKeyDown={(e) => e.key === "Enter" && (validPort(portText) && portText !== String(port) ? setPort(Number(portText)) : setPortText(String(port)))}
            onBlur={() => setPortText(String(port))} />
        </Row>
        <Row title="日志级别">
          <Seg options={["debug", "info", "warning", "error", "silent"].map((l) => [l, l] as const)} value={logLevel} onChange={setLogLevel} />
        </Row>
        <Row title="重启内核">
          <button className="btn ctl" disabled={!!busy || updating} onClick={() => run(CoreService.Restart(), "restart")}>{busy === "restart" ? "重启中…" : "重启"}</button>
        </Row>
        <Row title="root 权限">
          {daemon
            ? <button className="btn ctl" disabled={!!busy || updating} onClick={() => run(EnhancedService.Uninstall(), "root")}>{busy === "root" ? "移除中…" : "移除"}</button>
            : <button className="btn ctl" disabled={!!busy || updating} onClick={() => run(EnhancedService.Grant(), "root")}>{busy === "root" ? "授予中…" : "授予"}</button>}
        </Row>
      </Section>

      <ProxySettings port={port} />

      <Section title="应用" icon="window" tone="teal">
        <Row title="开机时启动">
          <Switch on={login} onChange={(v) => { setLogin(v); run(SettingsService.SetLaunchAtLogin(v)); }} />
        </Row>
        {platform === "macos" && ( // only the menu bar has room for it: the Linux and Windows trays show the icon alone
          <Row title={`${words.tray}显示网速`}>
            <Switch on={traySpeed} onChange={(v) => { setTraySpeed(v); run(SettingsService.SetTraySpeed(v)); }} />
          </Row>
        )}
      </Section>

      <Appearance />

      <Section title="关于" icon="about" tone="emerald">
        <Row title={`Connaio ${about?.version ?? ""}`} desc={update ? (update.newer ? `发现新版本 ${update.latest}，从 GitHub Releases 下载安装后自动重启` : "已是最新版本") : undefined}>
          {updating || update?.newer
            ? <button className="btn ctl" disabled={updating || !!busy} onClick={startUpdate}>{updating ? updateLabel(progress) : "更新"}</button>
            : <button className="btn ctl" disabled={!!busy} onClick={() => run(SettingsService.CheckUpdate().then(setUpdate), "check")}>{busy === "check" ? "检查中…" : "检查更新"}</button>}
        </Row>
        {updating && (
          <div className="update-progress">
            <div className="plist-meter"><i className={progress?.total ? "" : "busy"} style={{ width: progress?.total ? `${Math.min(100, (progress.done / progress.total) * 100)}%` : progress?.stage === "install" ? "100%" : "30%" }} /></div>
            <div className="muted small">
              {progress?.stage === "install" ? "下载完成，正在安装，完成后自动重启"
                : progress?.stage === "download" ? `${sizeText(progress.done)}${progress.total ? ` / ${sizeText(progress.total)}` : ""}` : "正在连接…"}
            </div>
          </div>
        )}
        <Row title="内核版本">
          <span className="muted">{about ? `${about.coreVersion || "—"} · ${about.attached ? "root" : "当前用户"}` : "—"}</span>
        </Row>
        <Row title="数据目录">
          <button className="btn ctl" onClick={() => SettingsService.OpenDataDir()}>{words.showInFiles}</button>
        </Row>
      </Section>
    </>
  );
}

// updateLabel is the update button's text while it runs: the download's percentage, then the install.
function updateLabel(p: UpdateProgress | null) {
  if (p?.stage === "install") return "安装中…";
  return p?.total ? `下载中 ${Math.floor((p.done / p.total) * 100)}%` : "下载中…";
}

// ListSetting edits a string list setting item by item: each one a row that can be removed, and an
// input to add one; every change is saved right away.
// fix, when given, completes an entry before it is added (e.g. a bare IP into a CIDR), or refuses it
// with null, and invalid says why.
// collapsible folds the list into a single summary row until clicked, keeping pages like DNS one screen tall.
export function ListSetting({ path, collapsible, ...rest }: { title: string; desc?: string; path: string; placeholder: string; fix?: (v: string) => string | null; invalid?: string; collapsible?: boolean }) {
  const [list, setList] = useSetting<string[]>(path, []);
  const items = list ?? [];
  if (collapsible) {
    const summary = items.length ? `${items[0]}${items.length > 1 ? ` 等 ${items.length} 项` : ""}` : "未设置";
    return (
      <details className="setting-row fold-row">
        <summary className="fold-head">
          <span className="setting-title">{rest.title}</span>
          <span className="fold-meta muted small"><span className="fold-summary">{summary}</span></span>
        </summary>
        <div className="fold-body">
          <ListEditor title="" items={items} save={setList} placeholder={rest.placeholder} fix={rest.fix} invalid={rest.invalid} />
        </div>
      </details>
    );
  }
  return <ListEditor items={items} save={setList} {...rest} />;
}

// ListEditor is a list setting's row: its items, each removable, and a box to add one; save keeps
// the new list, and a failure says why in place of the description, so nothing below moves.
function ListEditor({ title, desc, items, save: keep, placeholder, fix = (v) => v, invalid = "格式无效" }: { title: string; desc?: string; items: string[]; save: (next: string[]) => Promise<void>; placeholder: string; fix?: (v: string) => string | null; invalid?: string }) {
  const [item, setItem] = useState("");
  const [error, setError] = useState("");
  const save = (next: string[]) => { setError(""); return keep(next).catch((e) => { setError(errText(e)); throw e; }); };
  const add = () => {
    if (!item.trim()) return;
    const v = fix(item.trim());
    if (v === null) return setError(invalid);
    if (v && !items.includes(v)) save([...items, v]).then(() => setItem(""), () => {});
  };
  const list = <>
    {items.map((v, i) => <ListItem key={v} onRemove={() => save(items.filter((_, j) => j !== i)).catch(() => {})}><span className="list-value">{v}</span></ListItem>)}
    <div className="list-add">
      <input {...plain} autoFocus={!title} className="code-input" placeholder={placeholder} value={item} onChange={(e) => setItem(e.target.value)} onKeyDown={(e) => e.key === "Enter" && add()} />
      <button className="btn" disabled={!item.trim()} onClick={add}>添加</button>
    </div>
  </>;
  // no title: the list alone, for a sheet that has its own
  if (!title) return <>{error && <div className="small error list-error">{error}</div>}<div className="list-items">{list}</div></>;
  return <Row list title={title} desc={error ? <span className="error">{error}</span> : desc}>{list}</Row>;
}

// UpstreamCard edits all upstream DNS server lists and nameserver-policy in a single split-pane card,
// replacing six collapsible rows with left-hand category tabs and a scrollable right-hand editor.
function UpstreamCard() {
  const [ns, setNs] = useSetting<string[]>("dns.nameserver", []);
  const [def, setDef] = useSetting<string[]>("dns.default-nameserver", []);
  const [proxy, setProxy] = useSetting<string[]>("dns.proxy-server-nameserver", []);
  const [direct, setDirect] = useSetting<string[]>("dns.direct-nameserver", []);
  const [fallback, setFallback] = useSetting<string[]>("dns.fallback", []);
  const [policy, setPolicy] = useSetting<Record<string, unknown>>("dns.nameserver-policy", {});
  const [tab, setTab] = useState("nameserver");
  const [item, setItem] = useState("");
  const [domain, setDomain] = useState("");
  const [servers, setServers] = useState("");
  const [error, setError] = useState("");

  const listTabs: { key: string; label: string; items: string[]; save: (v: string[]) => Promise<void>; placeholder: string }[] = [
    { key: "nameserver", label: "主服务器", items: ns ?? [], save: setNs, placeholder: "如 https://doh.pub/dns-query 或 223.5.5.5" },
    { key: "default", label: "引导服务器", items: def ?? [], save: setDef, placeholder: "如 223.5.5.5" },
    { key: "proxy", label: "代理节点域名", items: proxy ?? [], save: setProxy, placeholder: "如 https://doh.pub/dns-query" },
    { key: "direct", label: "直连域名", items: direct ?? [], save: setDirect, placeholder: "如 system" },
    { key: "fallback", label: "备用服务器", items: fallback ?? [], save: setFallback, placeholder: "如 https://1.1.1.1/dns-query" },
  ];
  const entries = Object.entries(policy ?? {});
  const curList = listTabs.find((t) => t.key === tab);
  const asList = (v: unknown) => (Array.isArray(v) ? v : [v]).map(String);

  const switchTab = (k: string) => { setTab(k); setError(""); };
  const saveList = (next: string[]) => {
    if (!curList) return Promise.resolve();
    setError("");
    return curList.save(next).catch((e) => { setError(errText(e)); throw e; });
  };
  const addList = () => {
    const v = item.trim();
    if (!v || !curList || curList.items.includes(v)) return;
    saveList([...curList.items, v]).then(() => setItem(""), () => {});
  };
  const addPolicy = () => {
    const d = domain.trim(), sv = servers.split(",").map((x) => x.trim()).filter(Boolean);
    if (!d || !sv.length) return;
    setError("");
    setPolicy({ ...(policy ?? {}), [d]: sv.length === 1 ? sv[0] : sv })
      .then(() => { setDomain(""); setServers(""); }, (e) => setError(errText(e)));
  };

  return (
    <section className="card bento-card compact-bento dns-upstream-card">
      <div className="bento-head">
        <span className="card-title t-indigo"><Icon name="tunnels" className="card-icon" />上游服务器</span>
      </div>
      <div className="dns-split bento-inset">
        <aside className="dns-split-nav">
          {listTabs.map((t) => (
            <button key={t.key} type="button" className={`dash-item ${tab === t.key ? "active" : ""}`} onClick={() => switchTab(t.key)}>
              <span className="name">{t.label}</span><span className="muted">{t.items.length}</span>
            </button>
          ))}
          <button type="button" className={`dash-item ${tab === "policy" ? "active" : ""}`} onClick={() => switchTab("policy")}>
            <span className="name">分域名服务器</span><span className="muted">{entries.length}</span>
          </button>
        </aside>
        <div className="dns-split-body">
          <div className="dns-split-list">
            {curList ? (
              curList.items.length === 0 ? <div className="pane-empty muted small">未设置</div> : curList.items.map((v, i) => (
                <ListItem key={v} onRemove={() => saveList(curList.items.filter((_, j) => j !== i)).catch(() => {})}>
                  <span className="list-value">{v}</span>
                </ListItem>
              ))
            ) : (
              entries.length === 0 ? <div className="pane-empty muted small">未设置</div> : entries.map(([d, v]) => (
                <ListItem key={d} onRemove={() => setPolicy(Object.fromEntries(entries.filter(([k]) => k !== d))).catch((e) => setError(errText(e)))}>
                  <span className="list-value">{d}</span><span className="list-value muted">{asList(v).join(", ")}</span>
                </ListItem>
              ))
            )}
          </div>
          {error && <div className="small error dns-split-error">{error}</div>}
          <div className="list-add dns-split-add">
            {curList ? <>
              <input {...plain} className="code-input" placeholder={curList.placeholder} value={item} onChange={(e) => setItem(e.target.value)} onKeyDown={(e) => e.key === "Enter" && addList()} />
              <button className="btn" disabled={!item.trim()} onClick={addList}>添加</button>
            </> : <>
              <input {...plain} className="code-input" placeholder="geosite:cn" value={domain} onChange={(e) => setDomain(e.target.value)} style={{ flex: "0 1 38%" }} />
              <input {...plain} className="code-input" placeholder="服务器，多个用逗号分隔" value={servers} onChange={(e) => setServers(e.target.value)} onKeyDown={(e) => e.key === "Enter" && addPolicy()} />
              <button className="btn" disabled={!domain.trim() || !servers.trim()} onClick={addPolicy}>添加</button>
            </>}
          </div>
        </div>
      </div>
    </section>
  );
}

function ListItem({ onRemove, children }: { onRemove: () => void; children: React.ReactNode }) {
  return <div className="list-item">{children}<button className="list-remove" title="删除" aria-label="删除" onClick={onRemove}>−</button></div>;
}

// servers sums a list of DNS servers up by network: "CloudFlare Inc（AS13335）· United States of America · 2 台",
// the ones that leaked first and marked.
function Servers({ list, leaked }: { list: LeakServer[]; leaked: Set<string> }) {
  const nets = new Map<string, { s: LeakServer; n: number; bad: boolean }>();
  for (const s of list) {
    const e = nets.get(s.asn) ?? { s, n: 0, bad: false };
    e.n++;
    e.bad ||= leaked.has(s.ip);
    nets.set(s.asn, e);
  }
  return (
    <div className="leak-servers selectable">
      {[...nets.values()].sort((a, b) => Number(b.bad) - Number(a.bad)).map(({ s, n, bad }) => {
        const [num, ...name] = s.asn.split(" ");
        return <div key={s.asn} className={bad ? "delay-bad" : "muted"} title={list.filter((x) => x.asn === s.asn).map((x) => x.ip).join("\n")}>{name.join(" ") || num}（{num}）· {s.country} · {n} 台</div>;
      })}
    </div>
  );
}

// LeakTest asks bash.ws which DNS servers looked up fresh test domains: once through the rules as
// any app's traffic goes, once directly as the baseline (ToolService.DNSLeakTest).
function LeakTest() {
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<DNSLeak | null>(null);
  const [error, setError] = useState("");
  const run = () => {
    setBusy(true); setError(""); setResult(null);
    ToolService.DNSLeakTest().then(setResult).catch((e) => setError(errText(e, "检测失败，详情见事件"))).finally(() => setBusy(false));
  };
  const leaked = new Set((result?.leaked ?? []).map((s) => s.ip));
  const desc = busy ? "约需 20 秒" : error ? error : !result ? undefined
    : leaked.size ? `可能泄漏：本地网络的 ${leaked.size} 台 DNS 服务器解析了走代理的域名` : "无泄漏：走代理的域名仅由代理侧 DNS 解析";
  return (
    <>
      <Row title="DNS 泄漏检测" desc={desc}>
        <button className="btn ctl" disabled={busy} onClick={run}>{busy ? "检测中…" : "开始检测"}</button>
      </Row>
      {result && <>
        <Row title="代理一侧" desc={`测试域名经 ${result.policy || "代理"}，出口 ${result.exit.ip}（${result.exit.country}）`}>
          <Servers list={result.proxied ?? []} leaked={leaked} />
        </Row>
        <Row title="本地网络" desc={`直连出口 ${result.directIP.ip}（${result.directIP.country}）`}>
          <Servers list={result.direct ?? []} leaked={new Set()} />
        </Row>
      </>}
    </>
  );
}

export function Dns() {
  const [enable, setEnable] = useSetting<boolean>("dns.enable", false);
  const [mode, setMode] = useSetting<string>("dns.enhanced-mode", "redir-host");
  const [ipv6, setIPv6] = useSetting<boolean>("dns.ipv6", false);
  const [dual, setDual] = useSetting<boolean>("ipv6", true); // the core's ipv6: off, TUN carries no IPv6 and outbound resolves IPv4 only
  const [h3, setH3] = useSetting<boolean>("dns.prefer-h3", false);
  const [split, setSplit] = useSetting<boolean>("dns.use-system-resolvers", false);
  const [hosts, setHosts] = useSetting<boolean>("dns.use-system-hosts", true);
  const [respect, setRespect] = useSetting<boolean>("dns.respect-rules", false);
  const [range, setRange] = useSetting<string>("dns.fake-ip-range", "198.18.0.1/16");
  const [fakeFilter, setFakeFilter] = useSetting<string[]>("dns.fake-ip-filter", []);
  const [editingFilter, setEditingFilter] = useState(false);
  const [rangeText, setRangeText] = useState("");
  useEffect(() => setRangeText(range ?? ""), [range]);
  const filterItems = fakeFilter ?? [];
  const filterSummary = filterItems.length ? `${filterItems[0]}${filterItems.length > 1 ? ` 等 ${filterItems.length} 项` : ""}` : "未设置";
  return (
    <>
      <Section title="基本" icon="dns" tone="sky">
        <Row title="启用 DNS"><Switch on={enable} onChange={setEnable} /></Row>
        <Row title="模式">
          <Seg options={[["fake-ip", "FAKE-IP"], ["redir-host", "REDIR-HOST"]]} value={mode} onChange={setMode} />
        </Row>
        <Row title="IP 版本">
          <Seg options={[[true, "双栈"], [false, "仅 IPv4"]]} value={dual} onChange={setDual} />
        </Row>
        <Row title="解析 IPv6"><Switch on={ipv6} onChange={setIPv6} /></Row>
        <Row title="DoH 优先使用 HTTP/3"><Switch on={h3} onChange={setH3} /></Row>
        <Row title="DNS 查询遵循规则"><Switch on={respect} onChange={setRespect} /></Row>
      </Section>

      <UpstreamCard />

      <Section title="Fake-IP" icon="layers" tone="purple">
        <Row title="地址段">
          <div className="inline">
            <input value={rangeText} onChange={(e) => setRangeText(e.target.value)} style={{ width: 160 }} />
            <button className="btn ctl" disabled={rangeText === range || !/^\d{1,3}(\.\d{1,3}){3}\/\d{1,2}$/.test(rangeText.trim())} onClick={() => setRange(rangeText.trim())}>保存</button>
          </div>
        </Row>
        <Row title="不分配虚拟 IP 的域名">
          <span className="muted small fold-summary">{filterSummary}</span>
          <button className="btn ctl" onClick={() => setEditingFilter(true)}>编辑</button>
        </Row>
        {editingFilter && (
          <Dialog title="不分配虚拟 IP 的域名" className="narrow" onClose={() => setEditingFilter(false)}
            foot={<button className="btn primary" onClick={() => setEditingFilter(false)}>完成</button>}>
            <ListEditor title="" items={filterItems} placeholder="如 +.lan、time.*.com" save={setFakeFilter} />
          </Dialog>
        )}
      </Section>

      <Section title="系统" icon="general" tone="teal">
        <Row title="跟随系统分域名 DNS"><Switch on={split} onChange={setSplit} /></Row>
        <Row title="使用系统 HOSTS"><Switch on={hosts} onChange={setHosts} /></Row>
      </Section>

      <Section title="检测" icon="wrench" tone="emerald">
        <LeakTest />
      </Section>
    </>
  );
}
