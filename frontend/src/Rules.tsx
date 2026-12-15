import { useEffect, useMemo, useState } from "react";
import { CoreService, ProfileService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Rule, Status } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import { useConfirm, usePoll } from "./hooks";
import { Seg } from "./Settings";
import { appMatch } from "./appRules";
import { RuleDialog } from "./RuleDialog";

export default function Rules({ status }: { status: Status }) {
  const [rules, setRules] = useState<Rule[] | null>(null); // null: not loaded yet
  const [apps, setApps] = useState(false);
  const [filter, setFilter] = useState("");
  const [own, setOwn] = useState<string[]>([]); // the user's own rules (prepend-rules), first in the list: the only ones that move or edit
  const mine = own.length;
  const [dialog, setDialog] = useState<{ index: number; rule: string } | true | null>(null); // true: a new rule
  const [armed, confirm] = useConfirm();
  const loadRules = () => CoreService.Rules().then((r) => setRules(r ?? []));
  // the user's own only change on an edit here; the rules' hit counts move on their own
  const load = () => Promise.all([loadRules(), ProfileService.UserItems().then((u) => setOwn(u.rules ?? []))]);
  useEffect(() => { if (status.running) load(); }, [status.running]);
  usePoll(loadRules, 10_000, status.running);

  const q = filter.toLowerCase();
  const rows = useMemo(() => apps ? rules?.filter((r) => appMatch(r.type)) : rules, [apps, rules]);
  const shown = useMemo(() => (rows ?? []).filter((r) => !q || `${r.type} ${r.payload} ${r.proxy}`.toLowerCase().includes(q)), [rows, q]);
  const MAX_ROWS = 500; // ponytail: a cap instead of virtualisation; virtualise if people scroll past it
  const run = (p: Promise<unknown>) => { p.then(load); };
  const toggle = (r: Rule) => run(CoreService.SetRuleDisabled(r.index, !r.disabled));

  return (
    <div className="rules-page">
      <div className="card rules-card">
        <div className="head">
          <Seg options={[[false, "全部规则"], [true, "应用分流"]]} value={apps} onChange={(v) => { setApps(v); setFilter(""); }} />
          <div className="label">{rows ? `共 ${rows.length} 条` : "加载中…"}</div>
          <div className="actions">
            <input data-search className="rules-search" placeholder={apps ? "搜索应用、出口…" : "搜索类型、内容、策略…"} value={filter} onChange={(e) => setFilter(e.target.value)} />
            <button className="btn primary" disabled={!status.running} onClick={() => setDialog(true)}>{apps ? "添加应用" : "添加规则"}</button>
          </div>
        </div>
        {apps && <div className="muted small app-rule-note">在规则模式下对已接管的新连接生效。优先级按「全部规则」中的顺序。部分增强需先勾选对应应用。</div>}
        <div className="table-wrap">
          <table className="table">
            <thead><tr><th>#</th><th>{apps ? "应用 / 进程" : "类型"}</th><th>{apps ? "匹配范围" : "内容"}</th><th>{apps ? "出口" : "策略"}</th><th>命中</th><th /></tr></thead>
            <tbody>
              {shown.slice(0, MAX_ROWS).map((r) => (
                <tr key={r.index} className={r.disabled ? "muted" : ""}>
                  <td>{r.index}</td>
                  {apps ? <>
                    <td title={r.payload}>{r.payload}</td>
                    <td>{appMatch(r.type)?.children ? "含子进程" : "仅自身"}</td>
                  </> : <><td>{r.type}</td><td title={r.payload}>{r.payload}</td></>}
                  <td title={r.proxy}>{r.proxy}</td>
                  <td>{r.hits}</td>
                  <td className="rule-actions">
                    {!apps && r.index < mine && <>
                      <button className="btn" title="上移" disabled={r.index === 0} onClick={() => run(ProfileService.MoveRule(r.index, -1))}>↑</button>
                      <button className="btn" title="下移" disabled={r.index === mine - 1} onClick={() => run(ProfileService.MoveRule(r.index, 1))}>↓</button>
                    </>}
                    {r.index < mine && <button className="btn" onClick={() => setDialog({ index: r.index, rule: own[r.index] })}>编辑</button>}
                    <button className="btn" onClick={() => toggle(r)}>{r.disabled ? "启用" : "停用"}</button>
                    <button className={`btn danger${armed === String(r.index) ? " armed" : ""}`} disabled={r.type === "Match" && r.index >= mine} title={r.type === "Match" ? "兜底规则不能删除" : ""}
                      onClick={() => confirm(String(r.index), () => run(ProfileService.DeleteRule(r.index)))}>{armed === String(r.index) ? "确认删除" : "删除"}</button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {shown.length > MAX_ROWS && <div className="muted small" style={{ padding: 8 }}>还有 {shown.length - MAX_ROWS} 条，搜索查看</div>}
          {rules && shown.length === 0 && <div className="muted small" style={{ padding: 8 }}>{q ? "没有匹配的规则" : !status.running ? "内核未运行" : apps ? "还没有应用规则，点击「添加应用」指定出口。" : "没有规则"}</div>}
        </div>
      </div>
      {dialog && <RuleDialog appMode={apps} editing={dialog === true ? undefined : dialog} onClose={() => { setDialog(null); load(); }} />}
    </div>
  );
}
