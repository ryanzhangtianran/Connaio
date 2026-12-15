import test from "node:test";
import assert from "node:assert/strict";
import { appMatch, appType, ruleTargets } from "../src/appRules.ts";

test("a fixed exit is a unique standalone node, not the selected group or a provider-only member", () => {
  const node = { name: "🇺🇸 US 01", type: "Shadowsocks" };
  const groups = [
    { name: "自动", all: [node, { name: "动态", type: "" }, { name: "a,b", type: "Vmess" }] },
    { name: "GLOBAL", all: [node, { name: "自动", type: "URLTest" }, { name: "DIRECT", type: "Direct" }] },
  ];
  assert.deepEqual(ruleTargets(groups), { nodes: [node.name], groups: ["自动"] });
});

test("application scope round-trips between the live table and the saved rule without losing paths", () => {
  for (const [live, yaml] of [["ProcessAncestor", "PROCESS-ANCESTOR"], ["ProcessName", "PROCESS-NAME"], ["ProcessPath", "PROCESS-PATH"], ["ProcessAncestorPath", "PROCESS-ANCESTOR-PATH"]]) {
    const match = appMatch(live)!;
    assert.deepEqual(match, appMatch(yaml));
    assert.equal(appType(match.path, match.children), yaml);
  }
  assert.equal(appMatch("DomainSuffix"), null);
  assert.equal(appType(false, true), "PROCESS-ANCESTOR");
});
