import { useEffect, useRef, useState } from "react";
import { CoreService, ProfileService, ToolService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Conn, Status, Tunnel } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import TunnelDialog from "./TunnelDialog";
import { ExitCell } from "./ExitIP";
import { PathLine, hopsTo, clientOf, hostOf, isProxyPort, localRule, useMixedPort } from "./TunnelRoutes";
import { Icon } from "./icons";
import { nonNull, sizeText, speed } from "./format";
import { anchorPos, useClickAway, useConfirm, usePoll } from "./hooks";
import { AddTile } from "./Settings";

const stateLabel: Record<string, string> = { running: "运行中", connecting: "连接中", retrying: "重试中", stopped: "已停止" };
const stateClass: Record<string, string> = { running: "delay-good", connecting: "delay-warn", retrying: "delay-bad", stopped: "muted" };

// LiveRoutes is what comes in through the tunnels now, a card per tunnel and target: its fixed
// stretch drawn once, then the flows on it, by user, host and policy, with how many and how much.
function LiveRoutes({ conns, tunnels, mine, mixedPort, rates }: { conns: Conn[]; tunnels: Tunnel[]; mine: Record<string, any>[]; mixedPort: number; rates: Map<string, [number, number]> }) {
  // a card per tunnel and forward, there with no traffic too; the connections fill in its flows
  const byTunnel = new Map<string, { hop: NonNullable<Conn["tunnel"]>; cs: Conn[] }>();
  for (const t of tunnels) {
    for (const f of t.forwards ?? []) byTunnel.set(`${t.name}\n${f.local}`, { hop: { name: t.name, type: "WireGuard", from: "", target: f.local }, cs: [] });
  }
  for (const c of conns) {
    if (!c.tunnel) continue;
    const key = `${c.tunnel.name}\n${c.tunnel.target}`;
    const entry = byTunnel.get(key) ?? { hop: c.tunnel, cs: [] };
    entry.cs.push(c);
    byTunnel.set(key, entry);
  }
  if (byTunnel.size === 0) return <div className="pane-empty muted small">暂无隧道</div>;
  const total = (cs: Conn[]) => cs.reduce((n, x) => n + x.upload + x.download, 0);
  return (
    <div className="live-routes">
      {[...byTunnel.entries()].map(([key, { hop, cs }]) => {
        const [up, down] = rates.get(key) ?? [0, 0];
        const flows = new Map<string, Conn[]>();
        for (const c of cs) {
          const key = [hostOf(c.tunnel!.from), c.host, c.port, c.rule, c.chain].join("\n");
          flows.set(key, [...(flows.get(key) ?? []), c]);
        }
        const proxied = isProxyPort(hop.target, mixedPort);
        return (
          <div key={`${hop.name}-${hop.target}`} className="live-item">
            <div className="live-head">
              <span className="client-icon tunnel"><Icon name="tunnels" className="" /></span>
              <b>{hop.name}</b>
              <span className="chip">{hop.type}</span>
              <span className="grow" />
              <span className="live-stat"><span className="muted">下载</span>{speed(down).join(" ")}</span>
              <span className="live-stat"><span className="muted">上传</span>{speed(up).join(" ")}</span>
              <span className="live-stat"><span className="muted">连接数</span>{cs.length}</span>
              <span className="live-stat"><span className="muted">流量</span>{sizeText(total(cs))}</span>
            </div>
            <PathLine hops={[...hopsTo(hop, tunnels, mine, mixedPort), ["分流", proxied ? "规则匹配" : "本机服务"]]} />
            {cs.length === 0 ? <div className="live-idle muted small">当前没有连接</div> : <div className="table-wrap live-table">
              <table className="table">
                <colgroup><col style={{ width: "14%" }} /><col /><col style={{ width: "19%" }} /><col style={{ width: "16%" }} /><col style={{ width: "20%" }} /><col style={{ width: 64 }} /><col style={{ width: 88 }} /></colgroup>
                <thead><tr><th>客户端</th><th>目标</th><th>匹配规则</th><th>策略</th><th>出口</th><th className="num">连接数</th><th className="num">流量</th></tr></thead>
                <tbody>
                  {[...flows.values()].map((fs) => {
                    const c = fs[0], policy = c.chain.split(" → ").pop() ?? "";
                    return (
                      <tr key={c.id}>
                        <td className="selectable" title={c.tunnel!.from}>{clientOf(c.tunnel!.from)}</td>
                        <td className="selectable" title={`${c.host}:${c.port}`}>{c.host}:{c.port}</td>
                        <td title={c.rule}>{c.rule || "—"}</td>
                        <td title={c.chain}>{c.chain || "DIRECT"}</td>
                        <td>{policy && policy !== "DIRECT" ? <ExitCell policy={policy} /> : <span className="muted">直连</span>}</td>
                        <td className="num">{fs.length}</td>
                        <td className="num">{sizeText(total(fs))}</td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>}
          </div>
        );
      })}
    </div>
  );
}

export default function Tunnels({ status }: { status: Status }) {
  const [tunnels, setTunnels] = useState<Tunnel[]>([]);
  const [mine, setMine] = useState<Record<string, any>[]>([]);
  const [dialog, setDialog] = useState<Record<string, any> | true | null>(null); // true: a new tunnel; else the one edited
  const [open, setOpen] = useState<{ name: string; style: React.CSSProperties } | null>(null);
  const [switching, setSwitching] = useState(""); // the tunnel being started or stopped
  const [armed, confirm] = useConfirm();
  useClickAway(!!open, () => setOpen(null));
  const [conns, setConns] = useState<Conn[]>([]);
  const mixedPort = useMixedPort();
  // relays: the connaio-relay versions this app carries; a tunnel's relay reporting another is outdated
  const [relays, setRelays] = useState<string[]>([]);
  useEffect(() => { ToolService.RelayVersions().then((v) => setRelays(v ?? [])); }, []);
  const outdated = (t: Tunnel) => !!t.relay && relays.length > 0 && !relays.includes(t.relay);

  const loadMine = () => ProfileService.UserItems().then((u) => setMine(nonNull(u.tunnels)));
  const poll = () => CoreService.ReverseTunnels().then((t) => setTunnels(t ?? []));
  const load = () => Promise.all([poll(), loadMine()]);
  useEffect(() => { if (status.running) loadMine(); }, [status.running]);
  usePoll(poll, 2000, status.running);
  usePoll(() => CoreService.Connections().then((c) => setConns(c ?? [])), 2000, status.running);
  // rates: each card's speed (by tunnel and target), [up, down] bytes a second, from what its
  // connections moved since the last poll, as the floating monitor's; download is the visitor's
  const last = useRef({ at: 0, bytes: new Map<string, [number, number]>() });
  const [rates, setRates] = useState(new Map<string, [number, number]>());
  useEffect(() => {
    const now = Date.now(), secs = Math.max((now - last.current.at) / 1000, 0.001);
    const bytes = new Map<string, [number, number]>(), next = new Map<string, [number, number]>();
    for (const c of conns) {
      if (!c.tunnel) continue;
      const was = last.current.bytes.get(c.id);
      bytes.set(c.id, [c.upload, c.download]);
      if (!was) continue;
      const key = `${c.tunnel.name}\n${c.tunnel.target}`, [u, d] = next.get(key) ?? [0, 0];
      next.set(key, [u + Math.max(0, c.upload - was[0]) / secs, d + Math.max(0, c.download - was[1]) / secs]);
    }
    last.current = { at: now, bytes };
    setRates(next);
  }, [conns]);

  const remove = (name: string) => ProfileService.RemoveTunnel(name).then(() => ProfileService.RemoveRule(localRule(name))).then(load);

  const openTunnel = open ? tunnels.find((t) => t.name === open.name) ?? null : null;
  const openOwn = openTunnel ? mine.find((m) => m.name === openTunnel.name) : undefined;

  return (
    <div className="fill-page tunnels-page">
      <section className="card bento-card tunnels-list">
        <div className="bento-head"><span className="card-title t-sky"><Icon name="tunnels" className="card-icon" />隧道</span></div>
        <div className="bento-body">
          <div className="tiles">
            {tunnels.map((t) => {
              const forwards = t.forwards ?? [];
              return (
                <div key={t.name} className="tile-wrap">
                  <button className={`tile ${open?.name === t.name ? "selected" : ""}`}
                    onClick={(e) => { e.stopPropagation(); setOpen(open?.name === t.name ? null : { name: t.name, style: anchorPos(e.currentTarget, 330) }); }}>
                    <span className="kind">WireGuard · {forwards.length} 条转发</span>
                    <span className="name">{t.name}</span>
                    <span className={`foot ${stateClass[t.state] ?? ""}`}>{switching === t.name ? "切换中…" : stateLabel[t.state] ?? t.state}{t.error && " · 有错误"}{outdated(t) && <span className="delay-warn"> · 服务器程序需更新</span>}</span>
                  </button>
                </div>
              );
            })}
            <AddTile label="添加隧道" empty={tunnels.length === 0} disabled={!status.running} onClick={() => setDialog(true)} />
          </div>
        </div>
      </section>

      <section className="card bento-card tunnels-live">
        <div className="bento-head"><span className="card-title t-teal"><Icon name="activity" className="card-icon" />实时链路</span></div>
        <div className="bento-body">
          <LiveRoutes conns={conns} tunnels={tunnels} mine={mine} mixedPort={mixedPort} rates={rates} />
        </div>
      </section>

      {open && openTunnel && (
        <div className="menu members detail" style={open.style} onClick={(e) => e.stopPropagation()}>
          <div className="detail-head">
            {stateLabel[openTunnel.state] ?? openTunnel.state} · 自 {new Date(openTunnel.since).toLocaleTimeString()}
          </div>
          {openTunnel.error && <div className="error small detail-head">{openTunnel.error}</div>}
          {outdated(openTunnel) && <div className="delay-warn small detail-head">服务器程序较旧，请在编辑中重新安装。</div>}
          {(openTunnel.forwards ?? []).map((f, i) => (
            <div key={i} className="detail-row">
              <span className="muted">{f.remote} → {f.local}</span>
            </div>
          ))}
          {openOwn && <>
            {/* a stopped tunnel stays in the config, disabled, until started again */}
            <button onClick={() => { setOpen(null); setSwitching(openTunnel.name); ProfileService.SetTunnelDisabled(openTunnel.name, openTunnel.state !== "stopped").then(poll).finally(() => setSwitching("")); }}>{openTunnel.state === "stopped" ? "开始连接" : "停止连接"}</button>
            <button onClick={() => { setDialog(openOwn); setOpen(null); }}>编辑此隧道</button>
            <button className={`danger ${armed === openTunnel.name ? "armed" : ""}`} onClick={() => confirm(openTunnel.name, () => { remove(openTunnel.name); setOpen(null); })}>{armed === openTunnel.name ? "确认删除" : "删除此隧道"}</button>
          </>}
        </div>
      )}

      {dialog && <TunnelDialog editing={dialog === true ? undefined : dialog} onClose={() => { setDialog(null); load(); }} />}
    </div>
  );
}
