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

export const ruleTypes = ["DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "DOMAIN-REGEX", "DOMAIN-WILDCARD", "GEOSITE", "IP-CIDR", "IP-CIDR6", "SRC-IP-CIDR", "GEOIP", "IP-ASN",
  "DST-PORT", "SRC-PORT", "PROCESS-NAME", "PROCESS-PATH", "PROCESS-ANCESTOR", "PROCESS-ANCESTOR-PATH", "IN-NAME", "IN-TYPE", "NETWORK", "RULE-SET"];
export const ipTypes = new Set(["IP-CIDR", "IP-CIDR6", "GEOIP", "IP-ASN"]); // these take no-resolve

// The form must be lossless. Nested conditions, regexes with commas and other
// unsupported options belong in the full-line editor instead.
export function formRule(rule: string) {
  const [type, value, policy, ...opts] = rule.split(",");
  if (!ruleTypes.includes(type) || !value || !policy) return null;
  if (opts.length && !(ipTypes.has(type) && opts.length === 1 && opts[0] === "no-resolve")) return null;
  return { type, value, policy, noResolve: opts.length === 1 };
}

// Accept a single pasted YAML list item, not several rules combined into one.
export function manualRule(text: string) {
  const line = text.trim().replace(/^-\s+/, "");
  if (/[\r\n]/.test(line) || !/^[A-Za-z][\w-]*,/.test(line)) return "";
  const [type, ...parts] = line.split(",");
  if (parts.length < (type.toUpperCase() === "MATCH" ? 1 : 2) || !parts[0].trim() || !parts[parts.length - 1].trim()) return "";
  return line;
}

// Rule actions use original config indices. The core has an extra capture
// filter and can combine several VPN routes into one row with one hit count.
export function configuredRules<T extends { index: number; type: string }>(
  rules: T[], own: string[], vpns: Partial<Record<string, string>> = {}, sizes: number[] = [],
) {
  const offset = rules[0]?.type === "CaptureFilter" ? 1 : 0;
  let extra = 0;
  return rules.map((rule) => {
    const row = rule.index - offset;
    const index = row + extra;
    const size = sizes[row] ?? 1;
    extra += size - 1;
    const source = index >= 0 && index < own.length ? own.slice(index, index + size).join("\n") : undefined;
    const origin = index < 0 ? "部分增强" : source && vpns[own[index]] ? "VPN" : source ? "本地覆写" : "配置文件";
    return { rule, index, size, source, origin };
  });
}

// An app's exit rule, the two shapes 增强's 应用出口 reads and writes: every port, or only some
// (80/443, which leaves SSH and the rest to the other rules). ports is "" for every port.
const appRuleRe = /^(?:PROCESS-ANCESTOR,([^,()]+)|AND,\(\(PROCESS-ANCESTOR,([^,()]+)\),\(DST-PORT,([\d/-]+)\)\)),([^,]+)$/;
export function appRule(rule: string) {
  const m = appRuleRe.exec(rule);
  return m && { app: m[1] ?? m[2], ports: m[3] ?? "", policy: m[4] };
}

// "" for a name the rule can't carry (a comma or bracket in it), as manualRule answers.
export function appRuleLine(app: string, policy: string, ports = "") {
  const line = ports ? `AND,((PROCESS-ANCESTOR,${app}),(DST-PORT,${ports})),${policy}` : `PROCESS-ANCESTOR,${app},${policy}`;
  const back = appRule(line);
  return back?.app === app && back.policy === policy ? manualRule(line) : "";
}
