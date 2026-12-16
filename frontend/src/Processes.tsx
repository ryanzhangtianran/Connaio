import { useCallback, useEffect, useState } from "react";
import { CoreService, EnhancedService, ProfileService, SettingsService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Conn, ProcessChoice, Status } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import { ListSetting, Switch, useSetting } from "./Settings";
import { Icon } from "./icons";
import { useFlip, usePoll } from "./hooks";
import { cidr, errText, words } from "./format";
import { appRule, appRuleLine } from "./appRules";
import { PolicySelect } from "./RuleDialog";
import { ClientIcon } from "./ConnectionViews";
import Dialog from "./Dialog";

type AppRow = { name: string; exec: string; source?: string; icon?: string };
type AppExit = { index: number; policy: string; ports: string };

// Processes is the enhanced page: enhanced mode routes all traffic through TUN, partial enhancement
// only the selected apps (and their child processes). They are chosen apart; enhanced mode covers
// partial enhancement, which waits underneath until it is off (EnhancedService.set).
// Its list of apps is one for both of an app's settings: whether partial enhancement takes it, and
// the exit its rule sends it to. The exits are the rules page's app rules seen by app, nothing
// kept here: the user's own (ProfileService.UserItems), edited where they stand.
export default function Processes({ status, mode, rooted }: { status: Status; mode: string; rooted: boolean }) {
  const [busy, setBusy] = useState("");
  const [processes, setProcesses] = useSetting<string[]>("capture.processes", []);
  const [choices, setChoices] = useState<ProcessChoice[]>([]);
  const [query, setQuery] = useState("");
  const [own, setOwn] = useState<string[]>([]);
  const [conns, setConns] = useState<Conn[]>([]);
  const [editing, setEditing] = useState<AppRow | null>(null);
  const [found, setFound] = useState<ProcessChoice[]>([]);

  const [partial, setPartial] = useState(false); // partial enhancement chosen, running or waiting under enhanced mode
  const refresh = () => EnhancedService.Partial().then(setPartial);
  // the switches move when clicked, not when the core answers (a jump, not a slide): enhanced mode
  // holds the new position until the mode changes, or drops it if the switch failed
  const [full, setFull] = useState<boolean | null>(null);
  useEffect(() => { refresh(); setFull(null); }, [mode]);
  const load = useCallback(() => Promise.all([
    SettingsService.ProcessChoices().then((c) => setChoices(c ?? [])),
    CoreService.Connections().then((c) => setConns(c ?? [])),
  ]), []);
  usePoll(load, 5000, status.running);
  const loadRules = () => ProfileService.UserItems().then((u) => setOwn(u.rules ?? []));
  useEffect(() => { if (status.running) loadRules(); }, [status.running]);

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
  // an app from Finder: taken by partial enhancement when that is on, else its exit is what is asked
  const pick = () => SettingsService.PickApp().then((c) => {
    if (!c.exec) return;
    if (!partial) setEditing(c);
    else if (!has(c.exec)) toggle(c.exec, true);
  });

  // an app's rule is the first naming it, the one the core reaches
  const exits = new Map<string, AppExit & { app: string }>();
  own.forEach((line, index) => {
    const r = appRule(line);
    if (r && !exits.has(r.app.toLowerCase())) exits.set(r.app.toLowerCase(), { ...r, index });
  });
  const exitOf = (exec: string) => exits.get(exec.toLowerCase());

  const known = new Map(choices.map((c) => [c.exec.toLowerCase(), c]));
  // the tree: apps and processes under no app on top, networked processes nested under the app
  // they were started from (claude under Ghostty), which is what capturing that app covers
  const kids = (exec: string) => choices.filter((c) => c.parent?.toLowerCase() === exec.toLowerCase());
  // the picked first, then those a rule names, then the rest that run. One picked or ruled by name
  // and not running now is a command (ssh, git, codex): PROCESS-ANCESTOR matches the executable's
  // name anywhere up the chain, symlinks and shebangs resolved, so pip and conda are python, npm and
  // npm-installed CLIs node; native claude is a file named for its version, which no name catches.
  const named = [...picked, ...[...exits.values()].map((r) => r.app)]
    .filter((p, i, all) => !known.get(p.toLowerCase())?.parent && all.findIndex((o) => o.toLowerCase() === p.toLowerCase()) === i);
  const rows: AppRow[] = [
    ...named.map((exec) => known.get(exec.toLowerCase()) ?? found.find((f) => f.exec.toLowerCase() === exec.toLowerCase()) ?? { name: exec, exec }),
    ...choices.filter((c) => !c.parent && !named.some((p) => p.toLowerCase() === c.exec.toLowerCase())),
  ];
  // a named one that isn't running may still be an installed app: its name and icon, asked once per set of names
  const absent = named.filter((p) => !known.has(p.toLowerCase())).sort().join("\n");
  useEffect(() => {
    if (absent) SettingsService.FindApps(absent.split("\n")).then((a) => setFound(a ?? []));
  }, [absent]);
  const q = query.toLowerCase();
  const matches = (r: AppRow) => `${r.name} ${r.exec} ${exitOf(r.exec)?.policy ?? ""}`.toLowerCase().includes(q);
  const shown = rows.filter((r) => !q || matches(r) || kids(r.exec).some(matches));
  // a name the list doesn't have is a command to add: taken by partial enhancement when that is on,
  // else its exit is what is asked
  const typed = query.trim();
  const addable = typed && !/[,()]/.test(typed) && !rows.some((r) => r.exec.toLowerCase() === q.trim() || r.name.toLowerCase() === q.trim());
  const add = () => {
    if (partial) toggle(typed, true); else setEditing({ name: typed, exec: typed });
    setQuery("");
  };
  const off = !status.running || !!busy || !rooted;
  const enhNote = busy === "enh" ? "切换中…" : !rooted ? "需先在「通用」中授予 root 权限" : "";
  const partialNote = busy === "partial" ? "切换中…" : !rooted ? "需先在「通用」中授予 root 权限" : partial && mode === "tun" ? `${words.enhanced}已接管全部流量，关闭后恢复${words.partial}` : "";

  // a row's columns after its name, the same on every row so they line up: what it is doing, its
  // exit, and (with partial enhancement on) whether that takes it
  const cells = (r: AppRow, state: string, take?: React.ReactNode) => {
    const exit = exitOf(r.exec);
    const n = conns.filter((c) => c.app === r.name || c.process.toLowerCase() === r.exec.toLowerCase()).length;
    return <>
      <span className="app-state muted small">{n ? `${n} 个连接` : state}</span>
      <button className={`app-exit${exit ? "" : " none"}`} title={exit ? `${exit.policy}${exit.ports ? `，仅 ${exit.ports} 端口` : ""}` : "按默认规则分流，点击指定出口"}
        disabled={!status.running} onClick={(e) => { e.preventDefault(); setEditing(r); }}>
        <span className="app-exit-name">{exit ? exit.policy : "默认"}</span>
        {exit?.ports && <span className="app-exit-ports">{exit.ports}</span>}
        <Icon name="more" className="app-exit-more" />
      </button>
      {partial && <span className="app-take" onClick={(e) => e.stopPropagation()}>{take}</span>}
    </>;
  };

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

      <section className="card bento-card processes-card">
        <div className="bento-head">
          <span className="card-title t-sky"><Icon name="layers" className="card-icon" />应用</span>
          <div className="actions">
            {partialNote && <span className="muted small">{partialNote}</span>}
            <span className="small">{words.partial}</span>
            <Switch on={partial} disabled={off} onChange={(v) => { setPartial(v); run("partial", EnhancedService.SetPartial(v)); }} />
          </div>
        </div>
        <div className="bento-toolbar">
          <input data-search className="dash-search" placeholder="搜索，或输入命令名添加" value={query} onChange={(e) => setQuery(e.target.value)} />
          <span className="grow" />
          <button className="btn small-btn" disabled={!status.running} onClick={pick}>{words.pickApp}</button>
          <button className="btn small-btn" onClick={() => { load(); loadRules(); }}>刷新</button>
        </div>
        <div className="plist-row static app-head muted small">
          <div className="plist-main">应用</div>
          <span className="app-state">状态</span>
          <span className="app-exit">出口</span>
          {partial && <span className="app-take">接管</span>}
        </div>
        <div className="tree tree-rows" ref={flip.ref}>
          {shown.length === 0 && !addable && <div className="plist-empty muted">没有找到应用或进程</div>}
          {addable && <div className="plist-row static">
            <div className="plist-main"><ClientIcon command /><div className="plist-name">{typed}</div></div>
            <button className="btn small-btn" disabled={!status.running} onClick={add}>按名称添加命令</button>
          </div>}
          {shown.map((r) => {
            const ks = kids(r.exec);
            const row = <>
              <div className="plist-main"><ClientIcon path={r.icon} command={!r.icon} /><div className="plist-name" title={r.exec}>{r.name}</div></div>
              {cells(r, r.source ? "" : "未运行", <Switch on={has(r.exec)} onChange={(v) => toggle(r.exec, v)} />)}
            </>;
            if (ks.length === 0) return <div key={r.exec} data-flip={r.exec} className="plist-row static">{row}</div>;
            return (
              <details key={r.exec} data-flip={r.exec} className="plist-group">
                <summary className="plist-row static">{row}</summary>
                {ks.map((k) => (
                  <div key={k.exec} className="plist-row static sub">
                    <div className="plist-main"><div className="plist-name">{k.name}</div></div>
                    {cells(k, has(r.exec) ? "随应用接管" : "", <Switch on={has(k.exec) || has(r.exec)} disabled={has(r.exec)} onChange={(v) => toggle(k.exec, v)} />)}
                  </div>
                ))}
              </details>
            );
          })}
        </div>
      </section>
      {editing && <AppExitDialog app={editing} exit={exitOf(editing.exec)} onClose={() => { setEditing(null); loadRules(); }} />}
    </div>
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
