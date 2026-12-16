import { useCallback, useEffect, useState } from "react";
import { CoreService, EnhancedService, ProfileService, SettingsService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Conn, ProcessChoice, Status } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import { ListSetting, Switch, useSetting } from "./Settings";
import { Icon } from "./icons";
import { useFlip, usePoll } from "./hooks";
import { cidr, errText, plain, words } from "./format";
import { appRule, appRuleLine } from "./appRules";
import { PolicySelect } from "./RuleDialog";
import Dialog from "./Dialog";

const sources: Record<string, string> = { app: "正在运行", network: "有网络连接" };

// tools are command-line programs that ignore the system proxy; picking one captures it and what it
// spawns (git's ssh and git-remote-https, pip's and npm's downloads) by PROCESS-ANCESTOR, which
// matches the executable's name anywhere up the chain, symlinks and shebangs resolved: pip and
// conda run as macOS's framework Python, npm and npm-installed CLIs as node; native claude is a
// file named for its version, so no name catches it.
const defaultTools = ["ssh", "scp", "sftp", "rsync", "git", "curl", "wget", "python", "node", "go", "kubectl", "codex"];

// Processes is the enhanced page: enhanced mode routes all traffic through TUN, partial enhancement
// only the selected apps (and their child processes). They are chosen apart; enhanced mode covers
// partial enhancement, which waits underneath until it is off (EnhancedService.set).
export default function Processes({ status, mode, rooted }: { status: Status; mode: string; rooted: boolean }) {
  const [busy, setBusy] = useState("");
  const [processes, setProcesses] = useSetting<string[]>("capture.processes", []);
  const [choices, setChoices] = useState<ProcessChoice[]>([]);
  const [query, setQuery] = useState("");
  const [newTool, setNewTool] = useState("");

  const [partial, setPartial] = useState(false); // partial enhancement chosen, running or waiting under enhanced mode
  const refresh = () => EnhancedService.Partial().then(setPartial);
  // the switches move when clicked, not when the core answers (a jump, not a slide): enhanced mode
  // holds the new position until the mode changes, or drops it if the switch failed
  const [full, setFull] = useState<boolean | null>(null);
  useEffect(() => { refresh(); setFull(null); }, [mode]);
  const load = useCallback(() => SettingsService.ProcessChoices().then((c) => setChoices(c ?? [])), []);
  usePoll(load, 5000, status.running); // the exits card lists the apps whether or not partial enhancement is on

  const run = (key: string, p: Promise<unknown>) => {
    setBusy(key);
    p.finally(() => { setBusy(""); refresh(); });
  };
  const picked = processes ?? [];
  const has = (exec: string) => picked.some((p) => p.toLowerCase() === exec.toLowerCase());
  const flip = useFlip<HTMLDivElement>(); // a picked app moves up to the others, sliding there
  const toggle = (exec: string, on: boolean) => {
    flip.capture();
    return setProcesses(on ? [...picked, exec] : picked.filter((p) => p.toLowerCase() !== exec.toLowerCase()));
  };
  const pick = () => SettingsService.PickApp().then((c) => { if (c.exec && !has(c.exec)) toggle(c.exec, true); });

  const known = new Map(choices.map((c) => [c.exec.toLowerCase(), c]));
  // the tools: the defaults plus whatever was picked by name, minus those running now, which show
  // in the tree under the app they were started from
  const toolNames = [...new Set([...defaultTools, ...picked].map((t) => t.toLowerCase()))].filter((t) => !known.has(t)).sort();
  const isTool = (exec: string) => toolNames.includes(exec.toLowerCase());
  const pickedTools = toolNames.filter(has);
  const setTools = (on: boolean) => setProcesses(on ? [...picked, ...toolNames.filter((t) => !has(t))] : picked.filter((p) => !isTool(p)));
  // the tree: apps and processes under no app on top, networked processes nested under the app
  // they were started from (claude under Ghostty), which is what capturing that app covers
  const kids = (exec: string) => choices.filter((c) => c.parent?.toLowerCase() === exec.toLowerCase());
  const rows = [
    ...picked.filter((p) => !isTool(p) && !known.get(p.toLowerCase())?.parent).map((exec) => known.get(exec.toLowerCase()) ?? { name: exec, exec, source: "" }),
    ...choices.filter((c) => !has(c.exec) && !c.parent),
  ];
  const q = query.toLowerCase();
  const matches = (r: ProcessChoice) => `${r.name} ${r.exec}`.toLowerCase().includes(q);
  const shown = rows.filter((r) => !q || matches(r) || kids(r.exec).some(matches));
  const showTools = !q || "命令行工具".includes(q) || toolNames.some((t) => t.includes(q));
  const off = !status.running || !!busy || !rooted;
  const enhNote = busy === "enh" ? "切换中…" : !rooted ? "需先在「通用」中授予 root 权限" : "";
  const partialNote = busy === "partial" ? "切换中…" : !rooted ? "需先在「通用」中授予 root 权限" : partial && mode === "tun" ? `${words.enhanced}已接管全部流量，关闭后恢复${words.partial}` : "";

  return (
    <div className="fill-page processes-page">
      <section className="card bento-card compact-bento">
        <div className="bento-head"><span className="card-title t-amber"><Icon name="processes" className="card-icon" />{words.enhanced}</span></div>
        <div className="bento-rows">
          <div className="setting-row">
            <div><div className="setting-title">{words.enhanced}</div>{enhNote && <div className="muted small">{enhNote}</div>}</div>
            <div className="setting-control">
              <Switch on={full ?? mode === "tun"} disabled={off} onChange={(v) => { setFull(v); run("enh", EnhancedService.SetFull(v).catch((e) => { setFull(null); throw e; })); }} />
            </div>
          </div>
          <ListSetting collapsible title="排除网段" path="tun.route-exclude-address" placeholder="如 192.168.0.0/16" fix={cidr} invalid="网段格式无效，如 192.168.0.0/16 或 10.1.2.3" />
        </div>
      </section>

      <section className={`card bento-card ${partial ? "processes-card" : "compact-bento"}`}>
        <div className={`bento-head ${partial ? "" : "flush"}`}>
          <span className="card-title t-sky"><Icon name="layers" className="card-icon" />{words.partial}</span>
          <div className="actions">
            {partialNote && <span className="muted small">{partialNote}</span>}
            <Switch on={partial} disabled={off} onChange={(v) => { setPartial(v); run("partial", EnhancedService.SetPartial(v)); }} />
          </div>
        </div>
        {partial && <>
          <div className="bento-toolbar">
            <input data-search className="dash-search" placeholder="搜索" value={query} onChange={(e) => setQuery(e.target.value)} />
            <span className="grow" />
            <button className="btn small-btn" onClick={pick}>{words.pickApp}</button>
            <button className="btn small-btn" onClick={load}>刷新</button>
          </div>
          <div className="tree tree-rows" ref={flip.ref}>
            {showTools && <details className="plist-group">
              <summary className="plist-row static">
                <div className="plist-main"><div className="plist-name">命令行工具</div></div>
                <span onClick={(e) => e.stopPropagation()}><Switch on={pickedTools.length > 0} onChange={setTools} /></span>
              </summary>
              {toolNames.map((t) => (
                <div key={t} className="plist-row static sub">
                  <div className="plist-main"><div className="plist-name">{t}</div></div>
                  <Switch on={has(t)} onChange={(v) => toggle(t, v)} />
                </div>
              ))}
              <form className="plist-row static sub" onSubmit={(e) => { e.preventDefault(); const t = newTool.trim(); if (t && !has(t)) toggle(t, true); setNewTool(""); }}>
                <input className="grow" {...plain} placeholder="命令名，如 codex、uv" value={newTool} onChange={(e) => setNewTool(e.target.value)} />
                <button className="btn" type="submit" disabled={!newTool.trim()}>添加</button>
              </form>
            </details>}
            {shown.length === 0 && !showTools && <div className="plist-empty muted">没有找到应用或进程</div>}
            {shown.map((r) => {
              const ks = kids(r.exec);
              const row = <>
                <div className="plist-main">
                  <div className="plist-name" title={r.exec}>{r.name}</div>
                </div>
                <span className="muted small">{sources[r.source] ?? "未运行"}</span>
                <span onClick={(e) => e.stopPropagation()}><Switch on={has(r.exec)} onChange={(v) => toggle(r.exec, v)} /></span>
              </>;
              if (ks.length === 0) return <div key={r.exec} data-flip={r.exec} className="plist-row static">{row}</div>;
              return (
                <details key={r.exec} data-flip={r.exec} className="plist-group">
                  <summary className="plist-row static">{row}</summary>
                  {ks.map((k) => (
                    <div key={k.exec} className="plist-row static sub">
                      <div className="plist-main"><div className="plist-name">{k.name}</div></div>
                      <span className="muted small">{has(r.exec) ? `随 ${r.name} 接管` : "有网络连接"}</span>
                      <Switch on={has(k.exec) || has(r.exec)} disabled={has(r.exec)} onChange={(v) => toggle(k.exec, v)} />
                    </div>
                  ))}
                </details>
              );
            })}
          </div>
        </>}
      </section>

      <AppExits status={status} choices={choices} />
    </div>
  );
}

type AppRow = { name: string; exec: string };
type AppExit = { index: number; policy: string; ports: string };

// AppExits is the rules page's app rules seen by app: each running app (and each one a rule names)
// with the exit its rule sends it to and its live connections. It keeps nothing of its own: the
// rules are the user's own (ProfileService.UserItems), edited where they stand, so 规则 shows the same.
function AppExits({ status, choices }: { status: Status; choices: ProcessChoice[] }) {
  const [own, setOwn] = useState<string[]>([]);
  const [conns, setConns] = useState<Conn[]>([]);
  const [query, setQuery] = useState("");
  const [editing, setEditing] = useState<AppRow | null>(null);
  const loadRules = () => ProfileService.UserItems().then((u) => setOwn(u.rules ?? []));
  useEffect(() => { if (status.running) loadRules(); }, [status.running]);
  usePoll(() => CoreService.Connections().then((c) => setConns(c ?? [])), 5000, status.running);

  // an app's rule is the first naming it, the one the core reaches
  const exits = new Map<string, AppExit & { app: string }>();
  own.forEach((line, index) => {
    const r = appRule(line);
    if (r && !exits.has(r.app.toLowerCase())) exits.set(r.app.toLowerCase(), { ...r, index });
  });
  const known = new Map(choices.map((c) => [c.exec.toLowerCase(), c]));
  const rows: AppRow[] = [
    ...[...exits.values()].map((r) => ({ name: known.get(r.app.toLowerCase())?.name ?? r.app, exec: r.app })),
    ...choices.filter((c) => !c.parent && !exits.has(c.exec.toLowerCase())),
  ];
  const q = query.toLowerCase();
  const shown = rows.filter((r) => !q || `${r.name} ${r.exec} ${exits.get(r.exec.toLowerCase())?.policy ?? ""}`.toLowerCase().includes(q));
  const count = (r: AppRow) => conns.filter((c) => c.app === r.name || c.process.toLowerCase() === r.exec.toLowerCase()).length;
  const pick = () => SettingsService.PickApp().then((c) => { if (c.exec) setEditing(c); });

  return (
    <section className="card bento-card processes-card">
      <div className="bento-head">
        <span className="card-title t-purple"><Icon name="shuffle" className="card-icon" />应用出口</span>
        <span className="muted small">按应用固定出口，与「规则」中的应用规则是同一批</span>
      </div>
      <div className="bento-toolbar">
        <input className="dash-search" placeholder="搜索应用或出口" value={query} onChange={(e) => setQuery(e.target.value)} />
        <span className="grow" />
        <button className="btn small-btn" disabled={!status.running} onClick={pick}>{words.pickApp}</button>
      </div>
      <div className="tree-rows">
        {shown.length === 0 && <div className="plist-empty muted">{!status.running ? "内核未运行" : "没有找到应用"}</div>}
        {shown.map((r) => {
          const exit = exits.get(r.exec.toLowerCase());
          const n = count(r);
          return (
            <div key={r.exec} className="plist-row static">
              <div className="plist-main"><div className="plist-name" title={r.exec}>{r.name}</div></div>
              <span className="muted small">{n ? `${n} 个连接` : "无连接"}</span>
              <button className="btn small-btn" title="切换出口" disabled={!status.running} onClick={() => setEditing(r)}>
                {exit ? `${exit.policy}${exit.ports ? ` · 仅 ${exit.ports}` : ""}` : "按默认规则"}
              </button>
            </div>
          );
        })}
      </div>
      {editing && <AppExitDialog app={editing} exit={exits.get(editing.exec.toLowerCase())} onClose={() => { setEditing(null); loadRules(); }} />}
    </section>
  );
}

// AppExitDialog sets an app's exit: it rewrites the app's rule where it stands, adds one if it has
// none, or removes it for the default routing. Limited to its ports (80/443 unless the rule names
// others), the rule leaves SSH and every other port to the rules after it.
function AppExitDialog({ app, exit, onClose }: { app: AppRow; exit?: AppExit; onClose: () => void }) {
  const [policy, setPolicy] = useState(exit?.policy ?? "");
  const [limited, setLimited] = useState(exit ? !!exit.ports : true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const ports = exit?.ports || "80/443";
  const rule = policy && appRuleLine(app.exec, policy, limited ? ports : "");
  const save = async () => {
    setBusy(true);
    setError("");
    try {
      if (!policy) { if (exit) await ProfileService.DeleteRule(exit.index); }
      else if (exit) await ProfileService.EditRule(exit.index, rule);
      else await ProfileService.AddRule(rule);
      onClose();
    } catch (e) {
      setError(errText(e, "保存失败"));
    } finally { setBusy(false); }
  };

  return (
    <Dialog title={`${app.name} 的出口`} sub="包含它启动的子进程；已建立的连接在重连后生效" className="narrow" locked={busy} onClose={onClose} foot={<>
      <button className="btn" onClick={onClose}>取消</button>
      <button className="btn primary" disabled={busy || (policy ? !rule : !exit)} title={policy && !rule ? "应用名里有逗号或括号，请在「规则」中手写" : ""} onClick={save}>完成</button>
    </>}>
      <div className="form-grid rule-form">
        <label htmlFor="rule-target">出口</label>
        <PolicySelect id="rule-target" value={policy} onChange={setPolicy} onError={setError}>
          <option value="">按默认规则分流</option>
        </PolicySelect>
        {rule && <><label>规则</label><code className="small" style={{ overflowWrap: "anywhere" }}>{rule}</code></>}
        {error && <><span /><div className="small error">{error}</div></>}
      </div>
      {policy && (
        <div className="setting-row option-row">
          <div><div>仅 {ports} 端口</div><div className="muted small">SSH（22）等其他端口不受影响，继续按其他规则分流</div></div>
          <Switch on={limited} onChange={setLimited} />
        </div>
      )}
    </Dialog>
  );
}
