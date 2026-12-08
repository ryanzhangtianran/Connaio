import { useEffect, useState } from "react";
import { ToolService } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";
import type { IPInfo } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";

export const place = (i: IPInfo) => [i.city || i.region || i.country, i.code].filter(Boolean).join(", ");
// flag is a country's flag emoji from its ISO code.
export const flag = (code: string) => (code.length === 2 ? String.fromCodePoint(...[...code.toUpperCase()].map((c) => 0x1f1a5 + c.charCodeAt(0))) : "");
export const fullPlace = (i: IPInfo) => [...new Set([i.city, i.region, i.country].filter(Boolean))].join(", ");

// exitIPs caches each policy's exit lookup for 10 minutes, a failed one dropped so it is asked again:
// DIRECT's exit changes with the network (home to office), a node's with its address.
const exitIPs: Record<string, { at: number; ip: Promise<IPInfo> }> = {};
export const exitIP = (policy: string) => {
  const hit = exitIPs[policy];
  if (hit && Date.now() - hit.at < 10 * 60_000) return hit.ip;
  const ip = ToolService.ExitIP(policy).catch((e) => { delete exitIPs[policy]; throw e; });
  exitIPs[policy] = { at: Date.now(), ip };
  return ip;
};

export const invalidateExitIP = (policy: string) => { delete exitIPs[policy]; };

// ExitCell is the exit address of one route, looked up once per session.
export function ExitCell({ policy }: { policy: string }) {
  const [text, setText] = useState("查询出口…");
  const [full, setFull] = useState("");
  useEffect(() => {
    let alive = true;
    setFull("");
    if (policy === "REJECT") { setText("拒绝"); return; }
    setText("查询出口…");
    exitIP(policy)
      .then((i) => { if (!alive) return; setText(`${flag(i.code)} ${i.ip} · ${place(i)}`); setFull(`${i.ip} · ${fullPlace(i)} · ${i.isp}`); })
      .catch(() => { if (alive) setText("出口查询失败"); });
    return () => { alive = false; };
  }, [policy]);
  return <span className="selectable" title={full}>{text}</span>;
}
