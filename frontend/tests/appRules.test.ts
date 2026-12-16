import test from "node:test";
import assert from "node:assert/strict";
import { appRule, appRuleLine, configuredRules, formRule, manualRule, ruleTargets } from "../src/appRules.ts";

test("a fixed exit is a unique standalone node, not the selected group or a provider-only member", () => {
  const node = { name: "🇺🇸 US 01", type: "Shadowsocks" };
  const groups = [
    { name: "自动", all: [node, { name: "动态", type: "" }, { name: "a,b", type: "Vmess" }] },
    { name: "GLOBAL", all: [node, { name: "自动", type: "URLTest" }, { name: "DIRECT", type: "Direct" }] },
  ];
  assert.deepEqual(ruleTargets(groups), { nodes: [node.name], groups: ["自动"] });
});

test("manual rules keep nested conditions, process names and fixed exits intact", () => {
  for (const rule of ["AND,((PROCESS-ANCESTOR,Claude),(DST-PORT,80/443)),HOME", "DOMAIN-REGEX,^a{1,3}$,US 01", "MATCH,DIRECT", "IP-CIDR,10.0.0.0/8,VPN,src,no-resolve"]) {
    assert.equal(formRule(rule), null);
    assert.equal(manualRule(`  - ${rule}\n`), rule);
  }
  assert.equal(manualRule("PROCESS-ANCESTOR,Google Chrome,US 01"), "PROCESS-ANCESTOR,Google Chrome,US 01");
  for (const text of ["", "PROCESS-NAME,Claude", "DOMAIN,,HOME", "DOMAIN,a.com,", "MATCH,DIRECT\nMATCH,REJECT"]) assert.equal(manualRule(text), "");
});

test("ordinary rules still open in the form with the current policy and flags", () => {
  assert.deepEqual(formRule("PROCESS-ANCESTOR,Claude,HOME"), { type: "PROCESS-ANCESTOR", value: "Claude", policy: "HOME", noResolve: false });
  assert.deepEqual(formRule("IP-CIDR,10.0.0.0/8,Ruijie,no-resolve"), { type: "IP-CIDR", value: "10.0.0.0/8", policy: "Ruijie", noResolve: true });
});

test("capture is read-only and does not shift local rule edits, even after filtering", () => {
  const own = ["IP-CIDR,192.0.2.1/32,DIRECT,no-resolve", "DOMAIN,sample.org,DIRECT"];
  const rules = ["CaptureFilter", "RuleSet", "RuleSet", "RuleSet"].map((type, index) => ({ type, index }));
  const rows = configuredRules(rules, own, { [own[0]]: "Campus" });
  assert.deepEqual(rows.map(r => r.origin), ["部分增强", "VPN", "本地覆写", "配置文件"]);
  assert.deepEqual(rows.map(r => r.source), [undefined, ...own, undefined]);
  assert.equal(rows[0].index, -1);
  const filtered = rows.filter(r => r.source?.includes("sample.org"));
  assert.equal(filtered[0].index, 1);
  assert.equal(filtered[0].rule.index, 2);
  assert.equal(configuredRules([{ type: "RuleSet", index: 0 }], own)[0].source, own[0]);
});

test("a VPN group has one source and keeps search and edit indices aligned", () => {
  const own = ["IP-CIDR,192.0.2.1/32,Campus,no-resolve", "DOMAIN,portal.example,Campus", "DOMAIN,other.example,DIRECT"];
  const rules = ["CaptureFilter", "RuleSet", "RuleSet", "Match"].map((type, index) => ({ type, index }));
  const rows = configuredRules(rules, own, { [own[0]]: "Campus", [own[1]]: "Campus" }, [2, 1]);
  assert.deepEqual(rows.map(r => r.origin), ["部分增强", "VPN", "本地覆写", "配置文件"]);
  assert.deepEqual(rows.map(r => r.index), [-1, 0, 2, 3]);
  assert.equal(rows.find(r => r.source?.includes("portal.example"))?.rule.index, 1);
  assert.equal(rows[2].source, own[2]);
  assert.equal(rows[3].source, undefined);
});

test("an app's exit rule round-trips with and without the port limit; other shapes are not its", () => {
  const limited = "AND,((PROCESS-ANCESTOR,Claude),(DST-PORT,80/443)),HOME";
  assert.equal(appRuleLine("Claude", "HOME", "80/443"), limited);
  assert.deepEqual(appRule(limited), { app: "Claude", ports: "80/443", policy: "HOME" });
  assert.equal(appRuleLine("Google Chrome", "GIA-Group"), "PROCESS-ANCESTOR,Google Chrome,GIA-Group");
  assert.deepEqual(appRule("PROCESS-ANCESTOR,Google Chrome,GIA-Group"), { app: "Google Chrome", ports: "", policy: "GIA-Group" });
  for (const rule of ["PROCESS-NAME,Claude,HOME", "AND,((PROCESS-ANCESTOR,Claude),(NETWORK,TCP)),HOME", "AND,((PROCESS-ANCESTOR,Claude),(DST-PORT,443),(NETWORK,TCP)),HOME", "DOMAIN,a.com,HOME"]) assert.equal(appRule(rule), null);
  for (const app of ["", "a,b", "a(b)"]) assert.equal(appRuleLine(app, "HOME", "80/443"), "");
  assert.equal(appRuleLine("Claude", ""), "");
});
