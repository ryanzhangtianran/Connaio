import type { Group, Proxy } from "../bindings/github.com/ryanzhangtianran/Connaio/internal/app";

const builtin = new Set(["Direct", "Reject", "RejectDrop", "Compatible", "Pass", "Dns"]);

// Every non-group member across groups, built-ins (DIRECT, REJECT…) left out.
export function nodesOf(groups: Group[]): Proxy[] {
  const groupNames = new Set(groups.map((g) => g.name));
  const nodes: Proxy[] = [];
  const seen = new Set<string>();
  for (const g of groups) for (const p of g.all ?? []) {
    if (!groupNames.has(p.name) && !builtin.has(p.type) && !seen.has(p.name)) { seen.add(p.name); nodes.push(p); }
  }
  return nodes;
}

// Provider-only members have no entry in /proxies (so no type). They can be selected
// inside their group but the core cannot resolve them as standalone rule targets.
export function ruleTargets(groups: Group[]) {
  const valid = (name: string) => name && name === name.trim() && !/[,\r\n]/.test(name) && name !== "src" && name !== "no-resolve";
  return {
    nodes: nodesOf(groups).filter((p) => p.type && valid(p.name)).map((p) => p.name),
    groups: groups.map((g) => g.name).filter((n) => n !== "GLOBAL" && valid(n)),
  };
}

// The rules API returns display types, while overrides use the YAML spelling.
export function appMatch(type: string) {
  switch (type) {
    case "ProcessName": case "PROCESS-NAME": return { path: false, children: false };
    case "ProcessAncestor": case "PROCESS-ANCESTOR": return { path: false, children: true };
    case "ProcessPath": case "PROCESS-PATH": return { path: true, children: false };
    case "ProcessAncestorPath": case "PROCESS-ANCESTOR-PATH": return { path: true, children: true };
    default: return null;
  }
}

export function appType(path: boolean, children: boolean) {
  if (path) return children ? "PROCESS-ANCESTOR-PATH" : "PROCESS-PATH";
  return children ? "PROCESS-ANCESTOR" : "PROCESS-NAME";
}
