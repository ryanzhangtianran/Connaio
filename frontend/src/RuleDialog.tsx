import { useEffect, useState } from "react";
import { CoreService, ProfileService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Conn } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import { formRule, ipTypes, manualRule, ruleTargets, ruleTypes } from "./appRules";
import { Seg, Switch } from "./Settings";
import Dialog from "./Dialog";
import { errText, plain } from "./format";

const isIP = (h: string) => /^[\d.]+$/.test(h) || h.includes(":");

// suggest the registrable part of a host, e.g. translate.google.com -> google.com (naive: last two labels)
function suggest(c: Conn, type: string): string {
  if (type.startsWith("PROCESS-")) return type.endsWith("-PATH") ? c.path : c.process;
  if (type === "IP-CIDR") return isIP(c.host) ? `${c.host}/${c.host.includes(":") ? 128 : 32}` : "";
  if (type === "DOMAIN-SUFFIX") return c.host.split(".").slice(-2).join(".");
  return c.host;
}

export function age(start: string) {
  const s = Math.max(0, Math.round((Date.now() - Date.parse(start)) / 1000));
  return s < 60 ? `${s} 秒` : s < 3600 ? `${Math.floor(s / 60)} 分` : `${Math.floor(s / 3600)} 时`;
}

// PolicySelect picks a rule's exit among what the core can route to (ruleTargets): fixed nodes,
// groups, DIRECT and REJECT; an exit the profile no longer has stays listed as it is saved.
// children are options ahead of them (应用出口's "no rule").
export function PolicySelect({ id, value, onChange, onError, children }: {
  id: string; value: string; onChange: (v: string) => void; onError: (text: string) => void; children?: React.ReactNode;
}) {
  const [targets, setTargets] = useState<ReturnType<typeof ruleTargets> | null>(null);
  useEffect(() => {
    CoreService.Groups().then((g) => setTargets(ruleTargets(g ?? []))).catch((e) => onError(errText(e, "读取出口失败")));
  }, []);
  const known = value === "DIRECT" || value === "REJECT" || targets?.nodes.includes(value) || targets?.groups.includes(value);
  return (
    <select id={id} value={value} onChange={(e) => onChange(e.target.value)}>
      {children}
      {value && !known && <option value={value}>{value}</option>}
      {!!targets?.nodes.length && <optgroup label="节点（固定出口）">{targets.nodes.map((n) => <option key={n} value={n}>{n}</option>)}</optgroup>}
      {!!targets?.groups.length && <optgroup label="策略组">{targets.groups.map((n) => <option key={n} value={n}>{n}</option>)}</optgroup>}
      <optgroup label="其他"><option>DIRECT</option><option>REJECT</option></optgroup>
    </select>
  );
}

// RuleDialog adds a rule, for a connection (its host suggested, 立即生效 reconnecting it) or from the
// rules page, kept for now or written to the override; or edits one of the user's own (editing).
export function RuleDialog({ conn, editing, onClose }: { conn?: Conn; editing?: { index: number; rule: string }; onClose: () => void }) {
  const saved = editing && formRule(editing.rule);
  const [manual, setManual] = useState(!!editing && !saved);
  const [raw, setRaw] = useState(editing?.rule ?? "");
  const [type, setType] = useState(saved?.type ?? (conn && isIP(conn.host) ? "IP-CIDR" : "DOMAIN-SUFFIX"));
  const [value, setValue] = useState(saved?.value ?? (conn ? suggest(conn, type) : ""));
  const [policy, setPolicy] = useState(saved?.policy ?? "DIRECT");
  const [noResolve, setNoResolve] = useState(saved?.noResolve ?? true);
  const [permanent, setPermanent] = useState(!conn);
  const [reconnect, setReconnect] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const payload = value.trim();
  const fields = [type, payload, policy, ...(ipTypes.has(type) && noResolve ? ["no-resolve"] : [])].join(",");
  const rule = manual ? manualRule(raw) : payload && policy && !payload.includes(",") ? fields : "";
  const switchMode = (toManual: boolean) => {
    if (toManual && !raw && payload) setRaw(fields);
    setManual(toManual);
    setError("");
  };
  const save = async () => {
    if (!rule) return;
    setBusy(true);
    setError("");
    try {
      if (editing) await ProfileService.EditRule(editing.index, rule);
      else if (permanent) await ProfileService.AddRule(rule);
      else await CoreService.AddTempRule(rule);
      if (conn && reconnect) await CoreService.CloseHost(!manual && type.startsWith("DOMAIN") ? payload : conn.host);
      onClose();
    } catch (e) {
      setError(errText(e, "保存失败"));
    } finally { setBusy(false); }
  };

  return (
    <Dialog title={editing ? "编辑规则" : "添加规则"} sub={conn && `${conn.host}${conn.process ? ` · ${conn.inbound === "Inner" ? "Connaio" : conn.process}` : ""}`} className="narrow" locked={busy} onClose={onClose} foot={<>
      <button className="btn" onClick={onClose}>取消</button>
      <button className="btn primary" disabled={busy || !rule} title={!manual && payload.includes(",") ? "值里不能有逗号，请改用手写规则" : ""} onClick={save}>完成</button>
    </>}>
      <div className="form-grid rule-form">
        {(!editing || saved) && <>
          <label>输入方式</label>
          <Seg options={[[false, "表单"], [true, "手写规则"]]} value={manual} onChange={switchMode} />
        </>}
        {manual ? <>
          <label htmlFor="rule-line">完整规则</label>
          <textarea {...plain} id="rule-line" autoFocus rows={4} placeholder="AND,((PROCESS-ANCESTOR,Claude),(DST-PORT,80/443)),HOME" value={raw} onChange={(e) => setRaw(e.target.value)} />
          <span /><div className={raw.trim() && !rule ? "small error" : "muted small"}>一次输入一条完整规则，包含出口名称。例如：PROCESS-ANCESTOR,Claude,HOME</div>
        </> : <>
          <label>规则类型</label>
          <select value={type} onChange={(e) => { setType(e.target.value); if (conn) setValue(suggest(conn, e.target.value)); }}>
            {ruleTypes.map((t) => <option key={t}>{t}</option>)}
          </select>
          <label>值</label>
          <input {...plain} autoFocus={!conn} placeholder="如 google.com、10.0.0.0/8、ghostty" value={value} onChange={(e) => setValue(e.target.value)} />
          <label htmlFor="rule-target">策略</label>
          <PolicySelect id="rule-target" value={policy} onChange={setPolicy} onError={setError} />
        </>}
        {!editing && <>
          <label>有效期</label>
          <div className="inline">
            <Seg options={[[false, "临时"], [true, "永久"]]} value={permanent} onChange={setPermanent} />
            <span className="muted small">{permanent ? "写入覆写" : "重载配置后失效"}</span>
          </div>
        </>}
        {error && <><span /><div className="small error">{error}</div></>}
      </div>
      {!manual && ipTypes.has(type) && (
        <div className="setting-row option-row">
          <div><div>不解析域名</div><div className="muted small">只匹配直接访问的 IP，不为此规则解析域名</div></div>
          <Switch on={noResolve} onChange={setNoResolve} />
        </div>
      )}
      {conn && (
        <div className="setting-row option-row">
          <div><div>立即生效</div><div className="muted small">断开现有连接，按新规则重新连接</div></div>
          <Switch on={reconnect} onChange={setReconnect} />
        </div>
      )}
    </Dialog>
  );
}
