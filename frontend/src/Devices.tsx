import { useCallback, useEffect, useState } from "react";
import { CoreService, DeviceService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { Device, LanInfo, Status } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import { errText, sizeText } from "./format";
import { Seg, Switch } from "./Settings";
import { Icon } from "./icons";
import { anchorPos, useClickAway, usePoll } from "./hooks";

function PolicyMenu({ device, policies, style, onDone }: { device: Device; policies: string[]; style: React.CSSProperties; onDone: () => void }) {
  const [policy, setPolicy] = useState(device.policy || "DIRECT");
  const [permanent, setPermanent] = useState(!device.temporary && !!device.policy);
  const [error, setError] = useState("");
  // the menu closes once a change took; a failure stays in it, said
  const act = (p: Promise<unknown>) => { setError(""); p.then(onDone, (e) => setError(errText(e, "操作失败"))); };
  return (
    <div className="menu members detail" style={style} onClick={(e) => e.stopPropagation()}>
      <div className="detail-head">{device.ip}{device.mac && ` · ${device.mac}`} · {device.connections} 个连接</div>
      <div className="detail-row"><span>上传 {sizeText(device.upload)}</span><span>下载 {sizeText(device.download)}</span></div>
      <div className="detail-row" style={{ alignItems: "center" }}>
        <span>策略</span>
        <select value={policy} onChange={(e) => setPolicy(e.target.value)}>
          {policy && !policies.includes(policy) && <option value={policy}>{policy}</option>}
          {policies.map((p) => <option key={p}>{p}</option>)}
        </select>
      </div>
      <div className="detail-row" style={{ alignItems: "center" }}>
        <span>有效期</span>
        <Seg options={[[false, "临时"], [true, "永久"]]} value={permanent} onChange={setPermanent} />
      </div>
      {error && <div className="small error detail-head">{error}</div>}
      <button onClick={() => act(DeviceService.SetPolicy(device.ip, policy, permanent))}>应用：此设备全部走 {policy}</button>
      {device.policy && <button className="danger" onClick={() => act(DeviceService.ClearPolicy(device.ip))}>恢复按规则分流</button>}
    </div>
  );
}

export default function Devices({ status }: { status: Status }) {
  const [lan, setLan] = useState<LanInfo | null>(null);
  const [devices, setDevices] = useState<Device[]>([]);
  const [policies, setPolicies] = useState<string[]>([]);
  const [open, setOpen] = useState<{ ip: string; style: React.CSSProperties } | null>(null);

  const load = useCallback(() => Promise.all([
    DeviceService.Lan().then(setLan),
    DeviceService.Devices().then((d) => setDevices(d ?? [])),
  ]), []);

  usePoll(load, 2000, status.running);
  useEffect(() => { if (status.running) CoreService.Policies().then((p) => setPolicies(p ?? [])); }, [status.running]);
  useClickAway(!!open, () => setOpen(null));

  const openDevice = open ? devices.find((d) => d.ip === open.ip) ?? null : null;

  return (
    <div className="fill-page devices-page">
      <section className="card bento-card compact-bento devices-lan">
        <div className="bento-head"><span className="card-title t-sky"><Icon name="devices" className="card-icon" />局域网访问</span></div>
        <div className="bento-rows">
          <div className="setting-row">
            <div>
              <div className="setting-title">允许局域网设备连接</div>
              {lan?.allowLan && (
                <div className="muted small">HTTP / SOCKS5 代理 {(lan.addresses ?? []).join(" / ")} 端口 {lan.port}</div>
              )}
            </div>
            <div className="setting-control">
              <Switch on={!!lan?.allowLan} disabled={!status.running} onChange={(on) => { if (lan) setLan({ ...lan, allowLan: on }); DeviceService.SetAllowLan(on).finally(load); }} />
            </div>
          </div>
        </div>
      </section>

      <section className="card bento-card devices-list">
        <div className="bento-head"><span className="card-title t-teal"><Icon name="layers" className="card-icon" />局域网设备</span></div>
        <div className="bento-body">
          {devices.length === 0 ? (
            <div className="pane-empty muted small">{lan?.allowLan ? "还没有设备连接" : "未开启局域网访问"}</div>
          ) : (
            <div className="tiles">
              {devices.map((d) => (
                <div key={d.ip} className="tile-wrap">
                  <button className={`tile ${open?.ip === d.ip ? "selected" : ""}`}
                    onClick={(e) => { e.stopPropagation(); setOpen(open?.ip === d.ip ? null : { ip: d.ip, style: anchorPos(e.currentTarget, 330) }); }}>
                    <span className="kind">{d.ip}{d.connections > 0 ? ` · ${d.connections} 个连接` : " · 离线"}</span>
                    <span className="name">{d.name || d.mac || "未知设备"}</span>
                    <span className="foot">{d.policy ? `全部走 ${d.policy}${d.temporary ? "（临时）" : ""}` : sizeText(d.upload + d.download)}</span>
                  </button>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>

      {open && openDevice && (
        <PolicyMenu key={openDevice.ip} device={openDevice} policies={policies} style={open.style} onDone={() => { setOpen(null); load(); }} />
      )}
    </div>
  );
}
