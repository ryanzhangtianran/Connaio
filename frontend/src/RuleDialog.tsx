import { useEffect, useState } from "react";
import { CoreService, ProfileService, SettingsService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Conn, ProcessChoice } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import { appMatch, appType, ruleTargets } from "./appRules";
import { Seg, Switch } from "./Settings";
import Dialog from "./Dialog";
import { errText, plain } from "./format";

const ruleTypes = ["DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "DOMAIN-REGEX", "DOMAIN-WILDCARD", "GEOSITE", "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR", "GEOIP", "IP-ASN",
  "DST-PORT", "SRC-PORT", "PROCESS-NAME", "PROCESS-PATH", "PROCESS-ANCESTOR", "PROCESS-ANCESTOR-PATH", "IN-NAME", "IN-TYPE", "NETWORK", "RULE-SET"];
const ipTypes = new Set(["IP-CIDR", "IP-CIDR6", "GEOIP", "IP-ASN"]); // these take no-resolve
const isIP = (h: string) => /^[\d.]+$/.test(h) || h.includes(":");

// suggest the registrable part of a host, e.g. translate.google.com -> google.com (naive: last two labels)
function suggest(c: Conn, type: string): string {
  const match = appMatch(type);
  if (match) return match.path ? c.path : c.process;
  if (type === "IP-CIDR") return isIP(c.host) ? `${c.host}/${c.host.includes(":") ? 128 : 32}` : "";
  if (type === "DOMAIN-SUFFIX") return c.host.split(".").slice(-2).join(".");
  return c.host;
}

export function age(start: string) {
  const s = Math.max(0, Math.round((Date.now() - Date.parse(start)) / 1000));
  return s < 60 ? `${s} 秒` : s < 3600 ? `${Math.floor(s / 60)} 分` : `${Math.floor(s / 3600)} 时`;
}

// RuleDialog adds a rule, for a connection (its host suggested, 立即生效 reconnecting it) or from the
// rules page, kept for now or written to the override; or edits one of the user's own (editing).
export function RuleDialog({ conn, editing, onClose, appMode = false }: { appMode?: boolean; conn?: Conn; editing?: { index: number; rule: string }; onClose: () => void }) {
  const [t0, v0, p0, ...opts] = editing?.rule.split(",") ?? [];
  const [type, setType] = useState(t0 ?? (appMode ? "PROCESS-ANCESTOR" : conn && isIP(conn.host) ? "IP-CIDR" : "DOMAIN-SUFFIX"));
  const [value, setValue] = useState(v0 ?? (conn ? suggest(conn, type) : ""));
  const [targets, setTargets] = useState<ReturnType<typeof ruleTargets> | null>(null);
  const [choices, setChoices] = useState<ProcessChoice[]>([]);
  const [policy, setPolicy] = useState(p0 ?? (appMode ? "" : "DIRECT"));
  const [noResolve, setNoResolve] = useState(editing ? opts.includes("no-resolve") : true);
  const [permanent, setPermanent] = useState(!conn);
  const [reconnect, setReconnect] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  useEffect(() => {
    CoreService.Groups().then((g) => setTargets(ruleTargets(g ?? []))).catch((e) => setError(errText(e, "读取出口失败")));
    if (appMode) SettingsService.ProcessChoices().then((c) => setChoices(c ?? [])).catch(() => setChoices([]));
  }, [appMode]);
  const match = appMode && appMatch(type);
  const pick = async () => {
    try {
      const c = await SettingsService.PickApp();
      if (c.exec) { setValue(c.exec); setError(""); }
    } catch (e) { setError(errText(e, "选择应用失败")); }
  };
  const known = policy === "DIRECT" || policy === "REJECT" || targets?.nodes.includes(policy) || targets?.groups.includes(policy);

  const payload = value.trim();
  const save = async () => {
    setBusy(true);
    setError("");
    try {
      const rule = [type, payload, policy, ...(ipTypes.has(type) && noResolve ? ["no-resolve"] : [])].join(",");
      if (editing) await ProfileService.EditRule(editing.index, rule);
      else if (permanent) await ProfileService.AddRule(rule);
      else await CoreService.AddTempRule(rule);
      if (conn && reconnect) await CoreService.CloseHost(type.startsWith("DOMAIN") ? payload : conn.host);
      onClose();
    } catch (e) {
      setError(errText(e, "保存失败"));
    } finally { setBusy(false); }
  };

  return (
    <Dialog title={appMode ? (editing ? "编辑应用分流" : "添加应用分流") : (editing ? "编辑规则" : "添加规则")} sub={conn && `${conn.host}${conn.process ? ` · ${conn.process}` : ""}`} className="narrow" locked={busy} onClose={onClose} foot={<>
      <button className="btn" onClick={onClose}>取消</button>
      <button className="btn primary" disabled={busy || !payload || !policy || payload.includes(",")} title={payload.includes(",") ? "值里不能有逗号" : ""} onClick={save}>完成</button>
    </>}>
      <div className="form-grid">
        {match ? <>
          <label htmlFor="app-exec">{match.path ? "进程路径" : "应用"}</label>
          <div className="inline">
            <input {...plain} id="app-exec" className="grow" autoFocus list={match.path ? undefined : "app-processes"} placeholder={match.path ? "可执行文件完整路径" : "选择应用或输入进程名"} value={value} onChange={(e) => setValue(e.target.value)} />
            {!match.path && <>
              <datalist id="app-processes">{choices.map((c) => <option key={c.exec} value={c.exec}>{c.name}</option>)}</datalist>
              <button className="btn" onClick={pick}>选择应用…</button>
            </>}
          </div>
          <label>匹配范围</label>
          <Seg options={[[true, "包含子进程"], [false, "仅自身"]]} value={match.children} onChange={(v) => setType(appType(match.path, v))} />
        </> : <>
          <label>规则类型</label>
          <select value={type} onChange={(e) => { setType(e.target.value); if (conn) setValue(suggest(conn, e.target.value)); }}>
            {ruleTypes.map((t) => <option key={t}>{t}</option>)}
          </select>
          <label>值</label>
          <input {...plain} autoFocus={!conn} placeholder="如 google.com、10.0.0.0/8、ghostty" value={value} onChange={(e) => setValue(e.target.value)} />
        </>}
        <label htmlFor="rule-target">{appMode ? "指定出口" : "策略"}</label>
        <select id="rule-target" value={policy} onChange={(e) => setPolicy(e.target.value)}>
          {!policy && <option value="" disabled>{!targets ? "加载中…" : targets.nodes.length ? "请选择节点" : "没有可直接指定的节点"}</option>}
          {policy && !known && <option value={policy}>{policy}</option>}
          {!!targets?.nodes.length && <optgroup label="节点（固定出口）">{targets.nodes.map((n) => <option key={n} value={n}>{n}</option>)}</optgroup>}
          {!!targets?.groups.length && <optgroup label="策略组">{targets.groups.map((n) => <option key={n} value={n}>{n}</option>)}</optgroup>}
          <optgroup label="其他"><option>DIRECT</option><option>REJECT</option></optgroup>
        </select>
        {appMode && targets?.nodes.includes(policy) && <><span /><div className="muted small">不跟随策略组切换。节点被移除后，此规则失效，流量将按后续规则分流。</div></>}
        {!editing && !appMode && <>
          <label>有效期</label>
          <div className="inline">
            <Seg options={[[false, "临时"], [true, "永久"]]} value={permanent} onChange={setPermanent} />
            <span className="muted small">{permanent ? "写入覆写" : "重载配置后失效"}</span>
          </div>
        </>}
        {error && <><span /><div className="small error">{error}</div></>}
      </div>
      {ipTypes.has(type) && (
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
